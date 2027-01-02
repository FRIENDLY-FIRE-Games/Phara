package auth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	activationLifetime = 24 * time.Hour
	challengeLifetime  = 5 * time.Minute
	sessionLifetime    = 12 * time.Hour
)

var errFirstAdmin = errors.New("first administrator already assigned to another address or activated")

type Service struct {
	db                  *pgxpool.Pool
	origin              string
	serverName          string
	secure              bool
	secrets             cipher.AEAD
	passwordSlots       chan struct{}
	dummyPassword       []byte
	now                 func() time.Time
	taskAttachmentLimit int64
	uploadDiskReserve   uint64
	tasksDisabled       bool
	mentionLimiter      peopleRateLimiter
	overviewMu          sync.Mutex
	overviewNext        time.Time
	adminAuditMu        sync.Mutex
	adminAuditLimiter   peopleRateLimiter
	adminUsersMu        sync.Mutex
	adminUsersLimiter   peopleRateLimiter
	startedAt           time.Time
	diagnosticsReady    func(context.Context) error
	diagnosticsMu       sync.Mutex
	diagnosticsLimiter  peopleRateLimiter

	profileDetailsEnabled      bool
	visualBoardReadEnabled     bool
	visualBoardCommentsEnabled bool
	visualBoardLiveHandler     http.Handler
	presenceReview        *presenceReviewCapability
	presenceIncarnation     string
	presenceDNDEntryEnabled bool
	presenceDirectPeerUntil atomic.Int64
	presenceMembersPeerUntil atomic.Int64
	// Review-only optional broker, nil in all ordinary constructors/startup.
	workspaceAlertReviewBroker *workspaceAlertBrokerReview
	workspaceAlertReviewConfig *prospectiveWorkspaceAlertConfig
	workspaceAlertReviewHandler http.Handler
	quietFenceRuntimeActive atomic.Bool
	workspaceQuietControlEnabled bool
	virginEpochOperator *ordinaryVirginEpochOperator
}

// DisableTasks closes task entry points. Call before registering HTTP handlers.
func (s *Service) DisableTasks() { s.tasksDisabled = true }

// EnableProfileDetails enables the reviewed, separately gated profile route. Call before Register.
func (s *Service) EnableProfileDetails() { s.profileDetailsEnabled = true }

func New(db *pgxpool.Pool, baseURL, encodedKey string) (*Service, error) {
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" ||
		parsed.RawQuery != "" || parsed.ForceQuery || (parsed.Path != "" && parsed.Path != "/") {
		return nil, errors.New("PHARA_BASE_URL must be an origin such as https://phara.example.org")
	}
	if parsed.Scheme != "https" && (parsed.Scheme != "http" || !loopbackHost(parsed.Hostname())) {
		return nil, errors.New("PHARA_BASE_URL requires HTTPS outside loopback")
	}
	key, err := decodeKey(encodedKey)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	secrets, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	dummyPassword, err := newPassword(rand.Text())
	if err != nil {
		return nil, err
	}
	return &Service{
		db: db, origin: normalizeOrigin(parsed), secure: parsed.Scheme == "https",
		secrets: secrets, passwordSlots: make(chan struct{}, 2), dummyPassword: dummyPassword, now: time.Now, startedAt: time.Now(),
	}, nil
}

func normalizeOrigin(parsed *url.URL) string {
	host := strings.ToLower(parsed.Hostname())
	port := parsed.Port()
	standard := (parsed.Scheme == "https" && port == "443") || (parsed.Scheme == "http" && port == "80")
	if port != "" && !standard {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return parsed.Scheme + "://" + host
}

func loopbackHost(host string) bool { return host == "localhost" || net.ParseIP(host).IsLoopback() }

// IssueFirstAdmin creates or reissues the activation of the pending first administrator.
func (s *Service) IssueFirstAdmin(ctx context.Context, email string) (recipient, link string, err error) {
	email, err = address(email)
	if err != nil {
		return "", "", err
	}
	token, digest := newToken()
	secret := make([]byte, 20)
	_, _ = rand.Read(secret)
	sealed := s.secrets.Seal(nil, nil, secret, []byte(email))
	until := s.now().Add(activationLifetime)
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(719780326240144)`); err != nil {
			return err
		}
		var existing string
		var active bool
		err := tx.QueryRow(ctx, `SELECT email, activated_at IS NOT NULL FROM phara_accounts
			WHERE is_first_admin FOR UPDATE`).Scan(&existing, &active)
		if errors.Is(err, pgx.ErrNoRows) {
			_, err := tx.Exec(ctx, `INSERT INTO phara_accounts
				(email, is_first_admin, totp_secret, activation_hash, activation_expires_at)
				VALUES ($1, true, $2, $3, $4)`, email, sealed, digest, until)
			return err
		}
		if err != nil {
			return err
		}
		if active || existing != email {
			return errFirstAdmin
		}
		_, err = tx.Exec(ctx, `UPDATE phara_accounts SET totp_secret = $2, activation_hash = $3,
			activation_expires_at = $4 WHERE email = $1`, email, sealed, digest, until)
		return err
	})
	if err != nil {
		return "", "", err
	}
	return email, s.origin + "/#activate=" + token, nil
}

func recordFailedAttempt(ctx context.Context, tx pgx.Tx, account int64, now time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE phara_accounts SET
		failed_attempts = CASE WHEN attempts_reset_at > $2 THEN failed_attempts + 1 ELSE 1 END,
		attempts_reset_at = CASE WHEN attempts_reset_at > $2 THEN attempts_reset_at ELSE $3 END
		WHERE id = $1`, account, now, now.Add(10*time.Minute))
	return err
}
