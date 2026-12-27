package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

// Internal, unregistered admission inspection only. No HTTP proof/grant exists.
// A current successful ACL check is not a durable permission generation or
// independent proof of a previously authorized metadata digest.
const restorationMaxSafeInteger int64 = 9007199254740991

var (
	errRestorationDenied      = errors.New("workspace restoration admission denied")
	errRestorationUnavailable = errors.New("workspace restoration admission unavailable")
)

// First conservative subset: one selected member space and at most one
// currently visible object; no private text, scroll/filter/dock/expanded IDs,
// arbitrary URLs, admin/launcher, renderer digest or caller-supplied identity.
// Unexported fields intentionally cannot become an accidental public JSON DTO.
type workspaceRestorationSelection struct {
	profileID, tabID, view                string
	spaceID, documentID, folderID, taskID int64
}

func restorationID(id int64) bool         { return id > 0 && id <= restorationMaxSafeInteger }
func optionalRestorationID(id int64) bool { return id == 0 || restorationID(id) }
func (v workspaceRestorationSelection) valid() bool {
	if !platform.ValidID(v.profileID) || !platform.ValidID(v.tabID) || !restorationID(v.spaceID) || !optionalRestorationID(v.documentID) || !optionalRestorationID(v.folderID) || !optionalRestorationID(v.taskID) {
		return false
	}
	switch v.view {
	case "overview":
		return v.documentID == 0 && v.folderID == 0 && v.taskID == 0
	case "documents":
		return v.taskID == 0 && (v.documentID == 0 || v.folderID == 0)
	case "tasks":
		return v.documentID == 0 && v.folderID == 0
	default:
		return false
	}
}

// Genuine live evidence at one database snapshot, not an authorized response.
// No raw platform_session_id, cookie/hash, content, permissionGeneration,
// revocationGeneration or metadataDigest present. Session epoch is its real
// per-session meaning; never alias it to an unrelated ACL/revocation counter.
type workspaceRestorationAdmission struct {
	selection                    workspaceRestorationSelection
	serverScope, sessionBinding  string
	accountID, sessionEpoch      int64
	sessionExpiresAt, observedAt time.Time
}

// Domain-separated, non-secret cache correlation identifier derived from the
// existing random immutable platform session UUID, exact origin, instance,
// account/profile and real session epoch. It is not a bearer or auth key;
// no credential hash/key, service ticket or raw session database ID is exposed.
// Require the v4 randomness guaranteed by the existing DB default; no fallback.
func restorationSessionBinding(origin, scope, profile, rawSession string, account, epoch int64) (string, error) {
	if !platform.ValidID(scope) || !platform.ValidID(profile) || !platform.ValidID(rawSession) || rawSession[14] != '4' || !strings.ContainsRune("89ab", rune(rawSession[19])) || !restorationID(account) || !restorationID(epoch) {
		return "", errRestorationUnavailable
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("phara:workspace-restoration-binding:v1\x00%s\x00%s\x00%s\x00%s\x00%d\x00%d", origin, scope, profile, rawSession, account, epoch)))
	sum[6] = (sum[6] & 0x0f) | 0x80 // version 8 derived UUID envelope
	sum[8] = (sum[8] & 0x3f) | 0x80
	b := hex.EncodeToString(sum[:16])
	return b[:8] + "-" + b[8:12] + "-" + b[12:16] + "-" + b[16:20] + "-" + b[20:], nil
}

func (s *Service) restorationRequestIdentity(r *http.Request, v workspaceRestorationSelection) (int64, string, error) {
	if r == nil || !s.secure || !strings.HasPrefix(s.origin, "https://") || r.Method != http.MethodPost || !v.valid() || (v.view == "tasks" && s.tasksDisabled) {
		return 0, "", errRestorationDenied
	}
	// Same exact Origin policy as Service.sameOrigin, with mandatory exact one
	// account binding (not the legacy optional account header). Cookie only.
	if origins := r.Header.Values("Origin"); len(origins) != 1 || origins[0] != s.origin {
		return 0, "", errRestorationDenied
	}
	if len(r.Header.Values("Authorization")) != 0 {
		return 0, "", errRestorationDenied
	}
	bound := r.Header.Values("X-Phara-Account")
	if len(bound) != 1 {
		return 0, "", errRestorationDenied
	}
	account, err := strconv.ParseInt(bound[0], 10, 64)
	if err != nil || !restorationID(account) || strconv.FormatInt(account, 10) != bound[0] {
		return 0, "", errRestorationDenied
	}
	token := s.cookieToken(r, "phara_session") // exact one __Host cookie in secure mode
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(decoded) != 32 || base64.RawURLEncoding.EncodeToString(decoded) != token {
		clear(decoded)
		return 0, "", errRestorationDenied
	}
	clear(decoded)
	return account, token, nil
}

// Read-only consistent snapshot of current live session and exact member/object
// admission. Never calls detail APIs (which would select private bodies/titles
// or audit writes). No route registration, no mutation or credential disclosure.
func (s *Service) inspectWorkspaceRestoration(r *http.Request, v workspaceRestorationSelection) (workspaceRestorationAdmission, error) {
	account, token, err := s.restorationRequestIdentity(r, v)
	if err != nil {
		return workspaceRestorationAdmission{}, err
	}
	if s.db == nil || s.now == nil {
		return workspaceRestorationAdmission{}, errRestorationUnavailable
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	observed := s.now().UTC()
	if !restorationID(observed.UnixMilli()) {
		return workspaceRestorationAdmission{}, errRestorationUnavailable
	}
	var result workspaceRestorationAdmission
	err = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var e error
		result, e = s.readRestorationSession(ctx, tx, v.profileID, account, token, observed)
		if e != nil {
			return e
		}
		return admitRestorationSelection(ctx, tx, v, &result)
	})
	token = "" // ephemeral request-only string, never part of the result or logs
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, errRestorationDenied) {
			return workspaceRestorationAdmission{}, errRestorationDenied
		}
		return workspaceRestorationAdmission{}, errRestorationUnavailable
	}
	// This is only an observation, never a lease. Reject a session expired during
	// query or a local clock rollback; fresh independent check still required.
	current := s.now().UTC()
	if current.Before(observed) || !result.sessionExpiresAt.After(current) {
		return workspaceRestorationAdmission{}, errRestorationDenied
	}
	return result, nil
}

// Reusable only inside one explicitly bounded database transaction. Neither
// result nor raw database identity is sent outside the internal authority layer.
func (s *Service) readRestorationSession(ctx context.Context, tx pgx.Tx, profile string, account int64, token string, observed time.Time) (workspaceRestorationAdmission, error) {
	result := workspaceRestorationAdmission{observedAt: observed}
	var rawSession string
	if e := tx.QueryRow(ctx, `SELECT c.server_scope::text,a.id,w.platform_session_id::text,w.platform_session_epoch,w.expires_at
        FROM phara_web_sessions w JOIN phara_accounts a ON a.id=w.account_id
        CROSS JOIN phara_platform_config c WHERE c.singleton AND w.token_hash=$1 AND w.expires_at>$2
        AND a.id=$3 AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id)`, hashToken(token), observed, account).Scan(&result.serverScope, &result.accountID, &rawSession, &result.sessionEpoch, &result.sessionExpiresAt); e != nil {
		return workspaceRestorationAdmission{}, e
	}
	if result.accountID != account || !restorationID(result.sessionEpoch) || !result.sessionExpiresAt.After(observed) || result.sessionExpiresAt.UnixMilli() > restorationMaxSafeInteger {
		return workspaceRestorationAdmission{}, errRestorationDenied
	}
	binding, e := restorationSessionBinding(s.origin, result.serverScope, profile, rawSession, result.accountID, result.sessionEpoch)
	rawSession = ""
	if e != nil {
		return workspaceRestorationAdmission{}, e
	}
	result.sessionBinding = binding
	return result, nil
}
func admitRestorationSelection(ctx context.Context, tx pgx.Tx, v workspaceRestorationSelection, result *workspaceRestorationAdmission) error {
	// Actual existing library/task membership policy: owners/admin without
	// content role do not implicitly gain content-route restoration access.
	if !v.valid() || result == nil {
		return errRestorationDenied
	}
	role, e := libraryRole(ctx, tx, result.accountID, v.spaceID)
	if e != nil {
		return e
	}
	if role != "reader" && role != "editor" {
		return errRestorationDenied
	}
	if e = restorationObjectAdmission(ctx, tx, v, result.accountID, role); e != nil {
		return e
	}
	result.selection = v
	return nil
}
func restorationObjectAdmission(ctx context.Context, tx pgx.Tx, v workspaceRestorationSelection, account int64, role string) error {
	var visible bool
	switch v.view {
	case "overview":
		return nil
	case "documents":
		if v.documentID != 0 {
			// Exact documentState visibility, without SELECT title, body,
			// hidden parent IDs or draft contents. Own draft only for editor.
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM phara_documents d WHERE d.space_id=$1 AND d.id=$2 AND
                (EXISTS(SELECT 1 FROM phara_document_versions p WHERE p.document_id=d.id AND p.version=d.version)
                 OR ($4 AND d.mode='manual' AND EXISTS(SELECT 1 FROM phara_document_drafts own WHERE own.document_id=d.id AND own.author_id=$3))))`, v.spaceID, v.documentID, account, role == "editor").Scan(&visible); err != nil {
				return err
			}
		} else if v.folderID != 0 {
			// Same folder existence in exact authorized space as folderInSpace;
			// no parent ID/content returned (hidden draft parents promoted in tree).
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM phara_folders f WHERE f.space_id=$1 AND f.id=$2)`, v.spaceID, v.folderID).Scan(&visible); err != nil {
				return err
			}
		} else {
			return nil
		}
	case "tasks":
		if v.taskID == 0 {
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM phara_task_spaces p WHERE p.space_id=$1)`, v.spaceID).Scan(&visible); err != nil {
				return err
			}
		} else {
			// Same exact card-space/status join as loadTaskDetail; only boolean.
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM phara_tasks t JOIN phara_task_spaces p ON p.space_id=t.space_id
                JOIN phara_task_statuses st ON st.space_id=t.space_id AND st.id=t.status_id WHERE t.space_id=$1 AND t.id=$2)`, v.spaceID, v.taskID).Scan(&visible); err != nil {
				return err
			}
		}
	default:
		return errRestorationDenied
	}
	if !visible {
		return errRestorationDenied
	}
	return nil
}
