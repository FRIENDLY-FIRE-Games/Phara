package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Compiled in tests ONLY. Distinct content provenance contract, not the existing
// UI metadata receipt. No handler, route, production migration, host proof/grant.
const privateDocumentSnapshotPurpose = privateTaskSnapshotPurpose

type privateDocumentSnapshotKey struct {
	selection workspaceRestorationSelection
	version   int64
}

func (k privateDocumentSnapshotKey) valid() bool {
	return k.selection.valid() && k.selection.view == "documents" && restorationID(k.selection.documentID) && restorationID(k.version)
}

type privateDocumentSnapshotTarget struct {
	Kind       string `json:"kind"`
	SpaceID    int64  `json:"spaceId"`
	DocumentID int64  `json:"documentId"`
	Version    int64  `json:"version"`
}
type privateDocumentSnapshotProjection struct {
	Schema int                           `json:"schema"`
	Target privateDocumentSnapshotTarget `json:"target"`
	Title  string                        `json:"title"`
	Text   string                        `json:"text"`
}
type privateDocumentSnapshotReceipt struct {
	purpose   string
	admission workspaceRestorationAdmission
	epoch     workspaceRestorationEpoch
	version   int64
	digest    [32]byte
	expiresAt time.Time
}

func encodePrivateDocumentSnapshot(k privateDocumentSnapshotKey, title, text string) ([]byte, error) {
	if !k.valid() || !privateTaskSnapshotText(title, 512) || !privateTaskSnapshotText(text, 64*1024) {
		return nil, errRestorationDenied
	}
	// Field order and UTF-8 bytes match the existing native private draft codec.
	// No escaping HTML entities (inert plain text only, not HTML rendering).
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if e := enc.Encode(privateDocumentSnapshotProjection{1, privateDocumentSnapshotTarget{"document", k.selection.spaceID, k.selection.documentID, k.version}, title, text}); e != nil {
		return nil, errRestorationUnavailable
	}
	raw := bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})
	if len(raw) > 96*1024 {
		clear(raw)
		return nil, errRestorationDenied
	}
	return raw, nil
}

// Deliberately narrow reconstructible plain published subset. No lossy rich
// projection, marks, attributes, links, mentions, attachments or collaboration.
// A single plain text node or empty paragraph; separators cannot be embedded.
func privatePublishedDocumentText(body []byte) (string, error) {
	if len(body) == 0 || len(body) > 128*1024 || !utf8.Valid(body) {
		return "", errRestorationDenied
	}
	// Use raw object maps for exact key sets, not documentNode's omitempty
	// projection: a style/mark/unknown field is never silently discarded.
	decode := func(raw []byte, keys ...string) (map[string]json.RawMessage, error) {
		dec := json.NewDecoder(bytes.NewReader(raw))
		token, e := dec.Token()
		if e != nil || token != json.Delim('{') {
			return nil, errRestorationDenied
		}
		m := map[string]json.RawMessage{}
		for dec.More() {
			key, e := dec.Token()
			k, ok := key.(string)
			if e != nil || !ok {
				return nil, errRestorationDenied
			}
			if _, exists := m[k]; exists {
				return nil, errRestorationDenied
			}
			var v json.RawMessage
			if dec.Decode(&v) != nil {
				return nil, errRestorationDenied
			}
			m[k] = v
		}
		token, e = dec.Token()
		if e != nil || token != json.Delim('}') || len(m) != len(keys) {
			return nil, errRestorationDenied
		}
		if _, e = dec.Token(); e != io.EOF {
			return nil, errRestorationDenied
		}
		for _, k := range keys {
			if _, ok := m[k]; !ok {
				return nil, errRestorationDenied
			}
		}
		return m, nil
	}
	exactType := func(raw json.RawMessage, want string) bool {
		var typ string
		return json.Unmarshal(raw, &typ) == nil && typ == want
	}
	root, e := decode(body, "type", "content")
	if e != nil || !exactType(root["type"], "doc") {
		return "", errRestorationDenied
	}
	var paragraphs []json.RawMessage
	if json.Unmarshal(root["content"], &paragraphs) != nil || len(paragraphs) == 0 || len(paragraphs) > 2048 {
		return "", errRestorationDenied
	}
	var text strings.Builder
	for i, p := range paragraphs {
		if i != 0 {
			text.WriteString("\n\n")
		}
		if empty, e := decode(p, "type"); e == nil && exactType(empty["type"], "paragraph") {
			continue
		}
		paragraph, e := decode(p, "type", "content")
		if e != nil || !exactType(paragraph["type"], "paragraph") {
			return "", errRestorationDenied
		}
		var children []json.RawMessage
		if json.Unmarshal(paragraph["content"], &children) != nil || len(children) != 1 {
			return "", errRestorationDenied
		}
		node, e := decode(children[0], "type", "text")
		if e != nil || !exactType(node["type"], "text") {
			return "", errRestorationDenied
		}
		var value string
		if json.Unmarshal(node["text"], &value) != nil || value == "" || strings.ContainsAny(value, "\r\n\uFFFD") || !privateTaskSnapshotText(value, 64*1024) {
			return "", errRestorationDenied
		}
		if text.Len()+len(value) > 64*1024 {
			return "", errRestorationDenied
		}
		text.WriteString(value)
	}
	if text.Len() > 64*1024 {
		return "", errRestorationDenied
	}
	return text.String(), nil
}

func readPrivateDocumentSnapshot(ctx context.Context, tx pgx.Tx, k privateDocumentSnapshotKey, account int64, lock bool) ([]byte, error) {
	// Same published documentState join and exact content role admission; no
	// draft/retained/linked payload selected. Own active draft is not silently
	// replaced by published content. Generation 1 manual only, no collaborative
	// records, historical revision, indexed person/link/image anchors.
	query := `SELECT p.title,p.body FROM phara_documents d JOIN phara_document_versions p ON p.document_id=d.id AND p.version=d.version
 WHERE d.space_id=$1 AND d.id=$2 AND d.version=$3 AND d.version>0 AND d.mode='manual' AND d.generation=1
 AND octet_length(p.body::text)<=131072
 AND NOT EXISTS(SELECT 1 FROM phara_document_drafts x WHERE x.document_id=d.id AND x.author_id=$4)
 AND NOT EXISTS(SELECT 1 FROM phara_retained_document_drafts x WHERE x.document_id=d.id)
 AND NOT EXISTS(SELECT 1 FROM phara_collaborative_documents x WHERE x.document_id=d.id)
 AND NOT EXISTS(SELECT 1 FROM phara_document_person_mentions x WHERE x.document_id=d.id AND x.version=d.version)
 AND NOT EXISTS(SELECT 1 FROM phara_document_mentions x WHERE x.source_id=d.id AND x.source_version=d.version)
 AND NOT EXISTS(SELECT 1 FROM phara_document_version_images x WHERE x.document_id=d.id AND x.version=d.version)`
	if lock {
		query += " FOR SHARE OF d,p"
	}
	var title string
	var body []byte
	if e := tx.QueryRow(ctx, query, k.selection.spaceID, k.selection.documentID, k.version, account).Scan(&title, &body); e != nil {
		return nil, e
	}
	defer clear(body)
	text, e := privatePublishedDocumentText(body)
	if e != nil {
		return nil, e
	}
	return encodePrivateDocumentSnapshot(k, title, text)
}
func privateDocumentReceiptCurrent(s *Service, r privateDocumentSnapshotReceipt) bool {
	now := s.now().UTC()
	return r.purpose == privateDocumentSnapshotPurpose && !now.Before(r.admission.observedAt) && r.expiresAt.After(now) && r.admission.sessionExpiresAt.After(now)
}
func samePrivateDocumentReceipt(a, b privateDocumentSnapshotReceipt) bool {
	return a.purpose == b.purpose && a.admission.selection == b.admission.selection && a.admission.serverScope == b.admission.serverScope && a.admission.accountID == b.admission.accountID && a.admission.sessionBinding == b.admission.sessionBinding && a.admission.sessionEpoch == b.admission.sessionEpoch && a.admission.sessionExpiresAt.Equal(b.admission.sessionExpiresAt) && a.epoch == b.epoch && a.version == b.version && a.digest == b.digest && a.expiresAt.Equal(b.expiresAt)
}

// Enrollment reads actual currently authorized plaintext at one consistent
// transaction, computes digest itself, stores only bounded provenance. A shared
// document+published row locks precedes shared ACL epoch lock (same document publication -> epoch order);
// if either changes after snapshot, serialization failure returns no receipt.
// Result payload is transient trusted test boundary only, not public response.
func (s *Service) enrollPrivateDocumentSnapshotFixture(r *http.Request, k privateDocumentSnapshotKey) (privateDocumentSnapshotReceipt, []byte, error) {
	if !k.valid() {
		return privateDocumentSnapshotReceipt{}, nil, errRestorationDenied
	}
	account, token, e := s.restorationRequestIdentity(r, k.selection)
	if e != nil {
		return privateDocumentSnapshotReceipt{}, nil, e
	}
	if s.db == nil || s.now == nil {
		return privateDocumentSnapshotReceipt{}, nil, errRestorationUnavailable
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	now := s.now().UTC().Truncate(time.Microsecond)
	if !restorationID(now.UnixMilli()) {
		return privateDocumentSnapshotReceipt{}, nil, errRestorationUnavailable
	}
	result := privateDocumentSnapshotReceipt{purpose: privateDocumentSnapshotPurpose, version: k.version}
	var raw []byte
	e = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadWrite}, func(tx pgx.Tx) error {
		var x error
		result.admission, x = s.readRestorationSession(ctx, tx, k.selection.profileID, account, token, now)
		if x != nil {
			return x
		}
		if x = admitRestorationSelection(ctx, tx, k.selection, &result.admission); x != nil {
			return x
		}
		raw, x = readPrivateDocumentSnapshot(ctx, tx, k, account, true)
		if x != nil {
			return x
		}
		result.epoch, x = restorationEpoch(ctx, tx, true)
		if x != nil {
			return x
		}
		result.digest = sha256.Sum256(raw)
		result.expiresAt = now.Add(24 * time.Hour)
		if result.admission.sessionExpiresAt.Before(result.expiresAt) {
			result.expiresAt = result.admission.sessionExpiresAt
		}
		if !privateDocumentReceiptCurrent(s, result) {
			return errRestorationDenied
		}
		_, x = tx.Exec(ctx, `INSERT INTO public.phara_private_document_snapshot_receipt_fixture(account_id,server_scope,profile_id,tab_id,session_binding,session_epoch,session_expires_at,authority_lineage,authority_epoch,space_id,document_id,document_version,payload_digest,enrolled_at,expires_at)
 VALUES($1,$2::uuid,$3::uuid,$4::uuid,$5::uuid,$6,$7,$8::uuid,$9,$10,$11,$12,$13,$14,$15)
 ON CONFLICT(account_id) DO UPDATE SET server_scope=excluded.server_scope,profile_id=excluded.profile_id,tab_id=excluded.tab_id,session_binding=excluded.session_binding,session_epoch=excluded.session_epoch,session_expires_at=excluded.session_expires_at,authority_lineage=excluded.authority_lineage,authority_epoch=excluded.authority_epoch,space_id=excluded.space_id,document_id=excluded.document_id,document_version=excluded.document_version,payload_digest=excluded.payload_digest,enrolled_at=excluded.enrolled_at,expires_at=excluded.expires_at`, account, result.admission.serverScope, k.selection.profileID, k.selection.tabID, result.admission.sessionBinding, result.admission.sessionEpoch, result.admission.sessionExpiresAt, result.epoch.lineage, result.epoch.value, k.selection.spaceID, k.selection.documentID, k.version, result.digest[:], now, result.expiresAt)
		return x
	})
	token = ""
	if e != nil {
		clear(raw)
		return privateDocumentSnapshotReceipt{}, nil, receiptFailure(e)
	}
	if !privateDocumentReceiptCurrent(s, result) {
		clear(raw)
		return privateDocumentSnapshotReceipt{}, nil, errRestorationDenied
	}
	// Independent fresh transaction after enrollment commit: a concurrent
	// session/receipt replacement or content/ACL change must not release bytes.
	fresh, x := s.inspectPrivateDocumentSnapshotFixture(r, k)
	if x != nil || !samePrivateDocumentReceipt(result, fresh) {
		clear(raw)
		if x != nil {
			return privateDocumentSnapshotReceipt{}, nil, x
		}
		return privateDocumentSnapshotReceipt{}, nil, errRestorationDenied
	}
	return fresh, raw, nil
}

// Inspect current live server receipt: caller supplies only exact object key,
// never digest/body. Re-admit current actor, scope, published version and ACL, compare
// stored receipt against recomputed canonical server bytes, wipe bytes, return
// internal digest only. Read-only snapshot, not an offline lease; any eventual
// host must independently recheck after crypto before releasing private data.
func (s *Service) inspectPrivateDocumentSnapshotFixture(r *http.Request, k privateDocumentSnapshotKey) (privateDocumentSnapshotReceipt, error) {
	if !k.valid() {
		return privateDocumentSnapshotReceipt{}, errRestorationDenied
	}
	account, token, e := s.restorationRequestIdentity(r, k.selection)
	if e != nil {
		return privateDocumentSnapshotReceipt{}, e
	}
	if s.db == nil || s.now == nil {
		return privateDocumentSnapshotReceipt{}, errRestorationUnavailable
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	now := s.now().UTC().Truncate(time.Microsecond)
	if !restorationID(now.UnixMilli()) {
		return privateDocumentSnapshotReceipt{}, errRestorationUnavailable
	}
	result := privateDocumentSnapshotReceipt{purpose: privateDocumentSnapshotPurpose, version: k.version}
	e = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var x error
		result.admission, x = s.readRestorationSession(ctx, tx, k.selection.profileID, account, token, now)
		if x != nil {
			return x
		}
		result.epoch, x = restorationEpoch(ctx, tx, false)
		if x != nil {
			return x
		}
		var stored []byte
		var enrolled time.Time
		x = tx.QueryRow(ctx, `SELECT payload_digest,enrolled_at,expires_at FROM public.phara_private_document_snapshot_receipt_fixture
 WHERE account_id=$1 AND server_scope=$2::uuid AND profile_id=$3::uuid AND tab_id=$4::uuid AND session_binding=$5::uuid AND session_epoch=$6 AND session_expires_at=$7 AND authority_lineage=$8::uuid AND authority_epoch=$9 AND space_id=$10 AND document_id=$11 AND document_version=$12 AND expires_at>$13`, account, result.admission.serverScope, k.selection.profileID, k.selection.tabID, result.admission.sessionBinding, result.admission.sessionEpoch, result.admission.sessionExpiresAt, result.epoch.lineage, result.epoch.value, k.selection.spaceID, k.selection.documentID, k.version, now).Scan(&stored, &enrolled, &result.expiresAt)
		if x != nil {
			return x
		}
		if now.Before(enrolled) || !result.expiresAt.After(now) || result.expiresAt.After(result.admission.sessionExpiresAt) || result.expiresAt.After(enrolled.Add(24*time.Hour)) {
			return errRestorationDenied
		}
		if x = admitRestorationSelection(ctx, tx, k.selection, &result.admission); x != nil {
			return x
		}
		raw, x := readPrivateDocumentSnapshot(ctx, tx, k, account, false)
		if x != nil {
			return x
		}
		defer clear(raw)
		digest := sha256.Sum256(raw)
		if subtle.ConstantTimeCompare(digest[:], stored) != 1 {
			return errRestorationDenied
		}
		result.digest = digest
		return nil
	})
	token = ""
	if e != nil {
		return privateDocumentSnapshotReceipt{}, receiptFailure(e)
	}
	if !privateDocumentReceiptCurrent(s, result) {
		return privateDocumentSnapshotReceipt{}, errRestorationDenied
	}
	return result, nil
}
