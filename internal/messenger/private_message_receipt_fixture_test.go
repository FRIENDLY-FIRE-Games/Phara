package messenger

// Test-only, non-persistent receipt. No handler registration, server schema or
// native authority is implied by this narrow live observation.
import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

const messageFixturePurpose = "private-message-snapshot-fixture-v1"

var errMessageSnapshot = errors.New("private message snapshot unavailable")

type messageFixtureTarget struct {
	Kind      string `json:"kind"`
	ChannelID string `json:"channelId"`
	MessageID string `json:"messageId"`
	Version   int64  `json:"version"`
}
type messageFixtureSnapshot struct {
	Schema     int                  `json:"schema"`
	Target     messageFixtureTarget `json:"target"`
	MessageSeq int64                `json:"messageSeq"`
	Text       string               `json:"text"`
}

// Only one inert, unformatted paragraph. Never flatten rich/linked content,
// references, attachments, thread replies or special rendered custom emoji tokens.
func canonicalMessageFixture(m Message) ([]byte, error) {
	if !platform.ValidID(m.ID) || !platform.ValidID(m.ChannelID) || m.Version < 1 || m.Version > maxSafeSequence || m.Seq < 1 || m.Seq > maxSafeSequence || m.SchemaVersion != 1 || m.ThreadRootID != "" || len(m.Attachments) != 0 || len(m.Body) > MaxMessageJSON || !utf8.Valid(m.Body) {
		return nil, errMessageSnapshot
	}
	var root map[string]json.RawMessage
	var paras []map[string]json.RawMessage
	var leaves []map[string]json.RawMessage
	var raw string
	if json.Unmarshal(m.Body, &root) != nil || len(root) != 2 || string(root["type"]) != "\"doc\"" || json.Unmarshal(root["content"], &paras) != nil || len(paras) != 1 || len(paras[0]) != 2 || string(paras[0]["type"]) != "\"paragraph\"" || json.Unmarshal(paras[0]["content"], &leaves) != nil || len(leaves) != 1 || len(leaves[0]) != 2 || string(leaves[0]["type"]) != "\"text\"" || json.Unmarshal(leaves[0]["text"], &raw) != nil {
		return nil, errMessageSnapshot
	}
	if raw == "" || strings.TrimSpace(raw) != raw || raw != m.PlainText || utf8.RuneCountInString(raw) > MaxMessageRunes || customEmojiToken.MatchString(raw) || strings.IndexFunc(raw, func(r rune) bool { return unicode.IsControl(r) || r == '\uFFFD' || r == '\u2028' || r == '\u2029' }) >= 0 {
		return nil, errMessageSnapshot
	}
	content := messageFixtureSnapshot{1, messageFixtureTarget{"message", m.ChannelID, m.ID, m.Version}, m.Seq, raw}
	var out bytes.Buffer
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false)
	if e.Encode(content) != nil {
		return nil, errMessageSnapshot
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}

type messageFixtureReceipt struct {
	Purpose, Scope, Origin, Lineage, SessionBinding    string
	Account, SessionEpoch, Membership, ContextRevision int64
	JoinedAt                                           time.Time
	Target                                             messageFixtureTarget
	Digest                                             string
	ExpiresAt                                          int64
}
type messageReceiptFixture struct {
	server Server
	// This randomly generated lineage lives only for one fixture instance.
	// No production recovery/rollback incarnation exists in messenger today.
	lineage string
	receipt *messageFixtureReceipt
}

func (f *messageReceiptFixture) authorize(r *http.Request) (platform.Capability, error) {
	// Reuse actual write-origin/account/capability/revocation/live identity gate.
	// The request is synthesized by tests; there is no externally callable route.
	if r.Method != http.MethodPost || r.URL.Path != "/fixture/private-message-receipt" || f.server.PublicOrigin == "" || len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != f.server.PublicOrigin {
		return platform.Capability{}, errMessageSnapshot
	}
	c, ok := f.server.channelRequest(httptest.NewRecorder(), r)
	if !ok {
		return platform.Capability{}, errMessageSnapshot
	}
	return c, nil
}

func (f *messageReceiptFixture) observe(ctx context.Context, c platform.Capability, target messageFixtureTarget, expires int64) (messageFixtureReceipt, error) {
	var proof messageFixtureReceipt
	if target.Kind != "message" || !platform.ValidID(target.ChannelID) || !platform.ValidID(target.MessageID) || target.Version < 1 || target.Version > maxSafeSequence || expires <= f.server.now().Unix() || expires > c.ExpiresAt || !platform.ValidID(f.lineage) {
		return proof, errMessageSnapshot
	}
	err := pgx.BeginFunc(ctx, f.server.Store.DB, func(tx pgx.Tx) error {
		access, e := messageChannelAccess(ctx, tx, c.Subject, target.ChannelID, false)
		if e != nil {
			return e
		}
		if e = f.server.Store.checkActionSession(ctx, tx, c); e != nil {
			return e
		}
		m, e := actionVisible(ctx, tx, c.Subject, target.ChannelID, target.MessageID, access, false)
		if e != nil {
			return e
		}
		if m.Version != target.Version {
			return errMessageSnapshot
		}
		var excluded bool
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM messenger_message_refs WHERE message_id=$1::uuid)`, m.ID).Scan(&excluded); e != nil {
			return e
		}
		if excluded {
			return errMessageSnapshot
		}
		// A single channel lock serializes normal membership, send, hide, delete,
		// archive and reply mutations. Revision additionally invalidates on other
		// account context changes. Do not query tombstone/hidden body directly.
		var revision int64
		if e = tx.QueryRow(ctx, `SELECT revision FROM messenger_context_revisions WHERE account_id=$1`, c.Subject).Scan(&revision); e != nil {
			return e
		}
		if revision < 1 || revision > maxSafeSequence || access.MembershipID < 1 || access.MembershipID > maxSafeSequence {
			return errMessageSnapshot
		}
		plain, e := canonicalMessageFixture(m)
		if e != nil {
			return e
		}
		defer clear(plain)
		digest := sha256.Sum256(plain)
		session := sha256.Sum256([]byte("messenger-fixture-session-v1\x00" + c.ServerScope + "\x00" + c.SessionID))
		proof = messageFixtureReceipt{messageFixturePurpose, c.ServerScope, f.server.PublicOrigin, f.lineage, hex.EncodeToString(session[:]), c.Subject, c.SessionEpoch, access.MembershipID, revision, access.JoinedAt.UTC(), target, hex.EncodeToString(digest[:]), expires}
		return nil
	})
	if err != nil {
		return messageFixtureReceipt{}, errMessageSnapshot
	}
	return proof, nil
}

func (f *messageReceiptFixture) current(r *http.Request, target messageFixtureTarget, expires int64) (messageFixtureReceipt, error) {
	c, e := f.authorize(r)
	if e != nil {
		return messageFixtureReceipt{}, e
	}
	first, e := f.observe(r.Context(), c, target, expires)
	if e != nil {
		return messageFixtureReceipt{}, e
	}
	c, e = f.authorize(r)
	if e != nil {
		return messageFixtureReceipt{}, e
	}
	last, e := f.observe(r.Context(), c, target, expires)
	if e != nil || first != last || expires <= f.server.now().Unix() {
		return messageFixtureReceipt{}, errMessageSnapshot
	}
	return last, nil
}
func (f *messageReceiptFixture) enroll(r *http.Request, target messageFixtureTarget) (messageFixtureReceipt, error) {
	f.receipt = nil
	// Max lifetime 10 seconds, bounded by the signed live capability.
	p, e := f.current(r, target, f.server.now().Add(10*time.Second).Unix())
	if e == nil {
		f.receipt = &p
	}
	return p, e
}
func (f *messageReceiptFixture) inspect(r *http.Request, target messageFixtureTarget) (messageFixtureReceipt, error) {
	if f.receipt == nil {
		return messageFixtureReceipt{}, errMessageSnapshot
	}
	previous := *f.receipt
	p, e := f.current(r, target, previous.ExpiresAt)
	if e != nil || p != previous {
		f.receipt = nil
		return messageFixtureReceipt{}, errMessageSnapshot
	}
	return p, nil
}
