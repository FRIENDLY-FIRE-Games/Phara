package auth

// Prospective, unregistered private receiver owner proof. This source is
// deliberately unreachable from current M072 ordinary startup. A new measured
// M073 catalogue/ACL admission, dedicated mTLS peer and independent signing
// material must be installed before a future private route may use it.
import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/quietdelivery"
)

const prospectiveRingReceiverOwnerPath = "/internal/quiet-review/v2/ring-receiver"
const prospectiveRingReceiverOwnerSchema = 73

type prospectiveRingReceiverOwnerConfig struct {
	Host, Scope, Incarnation, DeliveryEpoch string
	PeerSPKI                                [32]byte
	Tickets                                 platform.Verifier
	SigningKey                              ed25519.PrivateKey
}

// This gate is independent of the actual owner lease. The caller cannot
// provide a boolean saying the peer is authentic. The certificate check uses
// the existing exact TLS1.3 verified-chain and SPKI boundary.
func readProspectiveRingReceiverOwnerRequest(r *http.Request, c prospectiveRingReceiverOwnerConfig, now time.Time) (quietdelivery.RingReceiverV2Request, string, error) {
	var q quietdelivery.RingReceiverV2Request
	host, port, splitErr := net.SplitHostPort(c.Host)
	portNumber, portErr := strconv.Atoi(port)
	deny := func() (quietdelivery.RingReceiverV2Request, string, error) {
		return quietdelivery.RingReceiverV2Request{}, "", quietdelivery.ErrRingReceiverProof
	}
	if splitErr != nil || portErr != nil || host != "app" || portNumber < 1 || portNumber > 65535 || port != strconv.Itoa(portNumber) ||
		r == nil || r.URL == nil || r.Body == nil || r.Host != c.Host || r.Method != http.MethodPost ||
		r.URL.Path != prospectiveRingReceiverOwnerPath || r.URL.RawPath != "" || r.URL.RawQuery != "" ||
		r.URL.ForceQuery || r.URL.Fragment != "" || r.ContentLength <= 0 || r.ContentLength > 2048 ||
		len(r.TransferEncoding) != 0 || len(r.Header.Values("Content-Type")) != 1 || r.Header.Get("Content-Type") != "application/json" ||
		c.PeerSPKI == ([32]byte{}) || !ordinaryDirectPeer(r, c.PeerSPKI) {
		return deny()
	}
	for _, name := range []string{"Cookie", "Origin", "Authorization", "Content-Encoding", "X-Phara-Account", "X-Forwarded-Client-Cert", "X-Client-Cert"} {
		if len(r.Header.Values(name)) != 0 {
			return deny()
		}
	}
	tickets := r.Header.Values("X-Phara-Capability")
	if len(tickets) != 1 || len(tickets[0]) == 0 || len(tickets[0]) > 2048 {
		return deny()
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 2049))
	if err != nil || len(raw) != int(r.ContentLength) || !platform.DecodeStrictJSON(raw, &q) || !q.ValidAt(now) ||
		q.Scope != c.Scope || q.Incarnation != c.Incarnation || q.DeliveryEpoch != c.DeliveryEpoch {
		return deny()
	}
	canonical, err := json.Marshal(q)
	if err != nil || !bytes.Equal(raw, canonical) || !validToken(q.Handle) {
		return deny()
	}
	return q, tickets[0], nil
}

func (s *Service) prospectiveRingReceiverOwnerReview(parent context.Context, c prospectiveRingReceiverOwnerConfig, r *http.Request) (quietdelivery.RingReceiverV2OwnerProof, []byte, error) {
	deny := func() (quietdelivery.RingReceiverV2OwnerProof, []byte, error) {
		return quietdelivery.RingReceiverV2OwnerProof{}, nil, quietdelivery.ErrRingReceiverProof
	}
	if s == nil || s.db == nil || c.Tickets.Scope != c.Scope || c.Tickets.Audience != "messenger" ||
		len(c.Tickets.Keys) == 0 || len(c.Tickets.Keys) > 8 || len(c.SigningKey) != ed25519.PrivateKeySize ||
		bytes.Equal(c.SigningKey, make([]byte, ed25519.PrivateKeySize)) || !bytes.Equal(c.SigningKey, ed25519.NewKeyFromSeed(c.SigningKey.Seed())) {
		return deny()
	}
	pub := c.SigningKey.Public().(ed25519.PublicKey)
	for _, key := range c.Tickets.Keys {
		if len(key) != ed25519.PublicKeySize || bytes.Equal(key, pub) {
			return deny() // purpose-separate signing key
		}
	}
	q, ticket, err := readProspectiveRingReceiverOwnerRequest(r, c, time.Now())
	if err != nil {
		return deny()
	}
	ctx, cancel := context.WithTimeout(parent, quietdelivery.RingReceiverV2ProofTTL)
	defer cancel()
	var proof quietdelivery.RingReceiverV2OwnerProof
	var signature []byte
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// In the existing M072 database this fails closed before touching the
		// unregistered M073 tables. Exact catalogue admission is a separate
		// future prerequisite, not inferred from this numerical guard.
		var ledgerOK bool
		if e := tx.QueryRow(ctx, "SELECT current_database()='phara' AND current_user='phara' AND current_user=session_user AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND oid<>10 AND rolcanlogin AND NOT (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls)) AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member=current_user::regrole OR roleid=current_user::regrole) AND (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)=ARRAY(SELECT generate_series(1,$1::integer))", prospectiveRingReceiverOwnerSchema).Scan(&ledgerOK); e != nil || !ledgerOK {
			return quietdelivery.ErrRingReceiverProof
		}
		var scope, inc string
		var now time.Time
		if e := tx.QueryRow(ctx, "SELECT p.server_scope::text,e.incarnation::text,clock_timestamp() FROM phara_platform_config p CROSS JOIN phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND e.phase='open' FOR SHARE OF p,e").Scan(&scope, &inc, &now); e != nil || scope != q.Scope || inc != q.Incarnation {
			return quietdelivery.ErrRingReceiverProof
		}
		// Actual current committed epoch. An old generation, absent receipt,
		// or retired/unknown interval never permits a new proof.
		var epoch string
		if e := tx.QueryRow(ctx, "SELECT delivery_epoch::text FROM public.phara_quiet_prospective_epochs WHERE server_scope=$1::uuid AND presence_incarnation=$2::uuid AND delivery_epoch=$3::uuid AND committed_at IS NOT NULL AND writer_receipt_sha256 IS NOT NULL AND retired_at IS NULL FOR SHARE", scope, inc, q.DeliveryEpoch).Scan(&epoch); e != nil || epoch != q.DeliveryEpoch {
			return quietdelivery.ErrRingReceiverProof
		}
		cap, e := c.Tickets.Verify(ticket, now)
		if e != nil || cap.ServerScope != scope || !cap.Has("messenger:access") {
			return quietdelivery.ErrRingReceiverProof
		}
		var firstAdmin, mfa bool
		if e := tx.QueryRow(ctx, "SELECT a.is_first_admin FROM phara_accounts a WHERE a.id=$1 AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) FOR SHARE OF a", cap.Subject).Scan(&firstAdmin); e != nil {
			return quietdelivery.ErrRingReceiverProof
		}
		var sessionUntil, leaseUntil time.Time
		if e := tx.QueryRow(ctx, "SELECT expires_at,mfa_verified FROM phara_web_sessions WHERE account_id=$1 AND platform_session_id=$2::uuid AND platform_session_epoch=$3 AND expires_at>clock_timestamp() FOR SHARE", cap.Subject, cap.SessionID, cap.SessionEpoch).Scan(&sessionUntil, &mfa); e != nil || (firstAdmin && mfa) != cap.Has("platform:admin") || sessionUntil.Unix() < cap.ExpiresAt {
			return quietdelivery.ErrRingReceiverProof
		}
		// Owner-generated handle -> lease, checked against actual scope,
		// account and current platform session epoch. Never trust a clientId
		// or a browser-provided ready boolean as a device identity.
		var lease string
		if e := tx.QueryRow(ctx, "SELECT l.id::text,l.expires_at FROM phara_presence_review_connection_handles h JOIN phara_presence_review_leases l ON l.id=h.lease_id WHERE h.handle_hash=$1 AND l.account_id=$2 AND l.session_id=$3::uuid AND l.session_epoch=$4 AND l.incarnation=$5::uuid AND l.expires_at>clock_timestamp() FOR SHARE OF h,l", hashToken(q.Handle), cap.Subject, cap.SessionID, cap.SessionEpoch, inc).Scan(&lease, &leaseUntil); e != nil {
			return quietdelivery.ErrRingReceiverProof
		}
		if e := tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); e != nil {
			return quietdelivery.ErrRingReceiverProof
		}
		if _, e := c.Tickets.Verify(ticket, now); e != nil {
			return quietdelivery.ErrRingReceiverProof
		}
		proof, e = quietdelivery.BuildRingReceiverV2OwnerProof(now, q, cap, ticket, lease, leaseUntil, sessionUntil)
		if e != nil {
			return e
		}
		body, e := quietdelivery.RingReceiverV2SigningBytes(proof)
		if e != nil {
			return e
		}
		signature = ed25519.Sign(c.SigningKey, body)
		return nil
	})
	if err != nil || ctx.Err() != nil || proof.ExpiresAt <= time.Now().UnixMilli() {
		return deny()
	}
	return proof, signature, nil
}
