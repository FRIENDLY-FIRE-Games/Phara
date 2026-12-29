package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Compiled in tests ONLY. Distinct content provenance contract, not the existing
// UI metadata receipt. No handler, route, production migration, host proof/grant.
const privateTaskSnapshotPurpose = "private-snapshot-draft-v1"

type privateTaskSnapshotKey struct {
	selection workspaceRestorationSelection
	version   int64
}

func (k privateTaskSnapshotKey) valid() bool {
	return k.selection.valid() && k.selection.view == "tasks" && restorationID(k.selection.taskID) && restorationID(k.version)
}

type privateTaskSnapshotTarget struct {
	Kind    string `json:"kind"`
	SpaceID int64  `json:"spaceId"`
	TaskID  int64  `json:"taskId"`
	Version int64  `json:"version"`
}
type privateTaskSnapshotProjection struct {
	Schema int                       `json:"schema"`
	Target privateTaskSnapshotTarget `json:"target"`
	Title  string                    `json:"title"`
	Text   string                    `json:"text"`
}
type privateTaskSnapshotReceipt struct {
	purpose   string
	admission workspaceRestorationAdmission
	epoch     workspaceRestorationEpoch
	version   int64
	digest    [32]byte
	expiresAt time.Time
}

func privateTaskSnapshotText(value string, max int) bool {
	if !utf8.ValidString(value) || len(value) > max {
		return false
	}
	for _, r := range value {
		// Match JS plain-text limits; exclude U+2028/U+2029 in this first
		// cross-language subset because Go JSON escapes them unlike JSON.stringify.
		if (r < 0x20 && r != '\t' && r != '\n') || (r >= 0x7f && r <= 0x9f) || r == 0x2028 || r == 0x2029 {
			return false
		}
	}
	return true
}
func encodePrivateTaskSnapshot(k privateTaskSnapshotKey, title, text string) ([]byte, error) {
	if !k.valid() || !privateTaskSnapshotText(title, 512) || !privateTaskSnapshotText(text, 64*1024) {
		return nil, errRestorationDenied
	}
	// Field order and UTF-8 bytes match the existing native private draft codec.
	// No escaping HTML entities (inert plain text only, not HTML rendering).
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if e := enc.Encode(privateTaskSnapshotProjection{1, privateTaskSnapshotTarget{"task", k.selection.spaceID, k.selection.taskID, k.version}, title, text}); e != nil {
		return nil, errRestorationUnavailable
	}
	raw := bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})
	if len(raw) > 96*1024 {
		clear(raw)
		return nil, errRestorationDenied
	}
	return raw, nil
}
func readPrivateTaskSnapshot(ctx context.Context, tx pgx.Tx, k privateTaskSnapshotKey, lock bool) ([]byte, error) {
	// Same scoped task readability join as loadTaskDetail; no expanded history,
	// attachments, names/mentions, linked objects or other task fields selected.
	// Deliberately reject rich bodies/active anchors instead of inventing a safe
	// projection; existing plain description is the actual task read field.
	query := `SELECT t.title,t.description FROM phara_tasks t
 JOIN phara_task_spaces p ON p.space_id=t.space_id
 JOIN phara_spaces sp ON sp.id=t.space_id
 JOIN phara_task_statuses st ON st.space_id=t.space_id AND st.id=t.status_id
 WHERE t.space_id=$1 AND t.id=$2 AND t.version=$3 AND t.description_body IS NULL
 AND NOT EXISTS(SELECT 1 FROM phara_task_description_mentions dm WHERE dm.task_id=t.id AND dm.active)`
	if lock {
		query += " FOR SHARE OF t"
	}
	var title, text string
	if e := tx.QueryRow(ctx, query, k.selection.spaceID, k.selection.taskID, k.version).Scan(&title, &text); e != nil {
		return nil, e
	}
	return encodePrivateTaskSnapshot(k, title, text)
}
func privateTaskReceiptCurrent(s *Service, r privateTaskSnapshotReceipt) bool {
	now := s.now().UTC()
	return r.purpose == privateTaskSnapshotPurpose && !now.Before(r.admission.observedAt) && r.expiresAt.After(now) && r.admission.sessionExpiresAt.After(now)
}
func samePrivateTaskReceipt(a, b privateTaskSnapshotReceipt) bool {
	return a.purpose == b.purpose && a.admission.selection == b.admission.selection && a.admission.serverScope == b.admission.serverScope && a.admission.accountID == b.admission.accountID && a.admission.sessionBinding == b.admission.sessionBinding && a.admission.sessionEpoch == b.admission.sessionEpoch && a.admission.sessionExpiresAt.Equal(b.admission.sessionExpiresAt) && a.epoch == b.epoch && a.version == b.version && a.digest == b.digest && a.expiresAt.Equal(b.expiresAt)
}

// Enrollment reads actual currently authorized plaintext at one consistent
// transaction, computes digest itself, stores only bounded provenance. A shared
// task-row lock precedes shared ACL epoch lock (same task update -> epoch order);
// if either changes after snapshot, serialization failure returns no receipt.
// Result payload is transient trusted test boundary only, not public response.
func (s *Service) enrollPrivateTaskSnapshotFixture(r *http.Request, k privateTaskSnapshotKey) (privateTaskSnapshotReceipt, []byte, error) {
	if !k.valid() {
		return privateTaskSnapshotReceipt{}, nil, errRestorationDenied
	}
	account, token, e := s.restorationRequestIdentity(r, k.selection)
	if e != nil {
		return privateTaskSnapshotReceipt{}, nil, e
	}
	if s.db == nil || s.now == nil {
		return privateTaskSnapshotReceipt{}, nil, errRestorationUnavailable
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	now := s.now().UTC().Truncate(time.Microsecond)
	if !restorationID(now.UnixMilli()) {
		return privateTaskSnapshotReceipt{}, nil, errRestorationUnavailable
	}
	result := privateTaskSnapshotReceipt{purpose: privateTaskSnapshotPurpose, version: k.version}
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
		raw, x = readPrivateTaskSnapshot(ctx, tx, k, true)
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
		if !privateTaskReceiptCurrent(s, result) {
			return errRestorationDenied
		}
		_, x = tx.Exec(ctx, `INSERT INTO public.phara_private_task_snapshot_receipt_fixture(account_id,server_scope,profile_id,tab_id,session_binding,session_epoch,session_expires_at,authority_lineage,authority_epoch,space_id,task_id,task_version,payload_digest,enrolled_at,expires_at)
 VALUES($1,$2::uuid,$3::uuid,$4::uuid,$5::uuid,$6,$7,$8::uuid,$9,$10,$11,$12,$13,$14,$15)
 ON CONFLICT(account_id) DO UPDATE SET server_scope=excluded.server_scope,profile_id=excluded.profile_id,tab_id=excluded.tab_id,session_binding=excluded.session_binding,session_epoch=excluded.session_epoch,session_expires_at=excluded.session_expires_at,authority_lineage=excluded.authority_lineage,authority_epoch=excluded.authority_epoch,space_id=excluded.space_id,task_id=excluded.task_id,task_version=excluded.task_version,payload_digest=excluded.payload_digest,enrolled_at=excluded.enrolled_at,expires_at=excluded.expires_at`, account, result.admission.serverScope, k.selection.profileID, k.selection.tabID, result.admission.sessionBinding, result.admission.sessionEpoch, result.admission.sessionExpiresAt, result.epoch.lineage, result.epoch.value, k.selection.spaceID, k.selection.taskID, k.version, result.digest[:], now, result.expiresAt)
		return x
	})
	token = ""
	if e != nil {
		clear(raw)
		return privateTaskSnapshotReceipt{}, nil, receiptFailure(e)
	}
	if !privateTaskReceiptCurrent(s, result) {
		clear(raw)
		return privateTaskSnapshotReceipt{}, nil, errRestorationDenied
	}
	// Independent fresh transaction after enrollment commit: a concurrent
	// session/receipt replacement or content/ACL change must not release bytes.
	fresh, x := s.inspectPrivateTaskSnapshotFixture(r, k)
	if x != nil || !samePrivateTaskReceipt(result, fresh) {
		clear(raw)
		if x != nil {
			return privateTaskSnapshotReceipt{}, nil, x
		}
		return privateTaskSnapshotReceipt{}, nil, errRestorationDenied
	}
	return fresh, raw, nil
}

// Inspect current live server receipt: caller supplies only exact object key,
// never digest/body. Re-admit current actor, scope, task version and ACL, compare
// stored receipt against recomputed canonical server bytes, wipe bytes, return
// internal digest only. Read-only snapshot, not an offline lease; any eventual
// host must independently recheck after crypto before releasing private data.
func (s *Service) inspectPrivateTaskSnapshotFixture(r *http.Request, k privateTaskSnapshotKey) (privateTaskSnapshotReceipt, error) {
	if !k.valid() {
		return privateTaskSnapshotReceipt{}, errRestorationDenied
	}
	account, token, e := s.restorationRequestIdentity(r, k.selection)
	if e != nil {
		return privateTaskSnapshotReceipt{}, e
	}
	if s.db == nil || s.now == nil {
		return privateTaskSnapshotReceipt{}, errRestorationUnavailable
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	now := s.now().UTC().Truncate(time.Microsecond)
	if !restorationID(now.UnixMilli()) {
		return privateTaskSnapshotReceipt{}, errRestorationUnavailable
	}
	result := privateTaskSnapshotReceipt{purpose: privateTaskSnapshotPurpose, version: k.version}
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
		x = tx.QueryRow(ctx, `SELECT payload_digest,enrolled_at,expires_at FROM public.phara_private_task_snapshot_receipt_fixture
 WHERE account_id=$1 AND server_scope=$2::uuid AND profile_id=$3::uuid AND tab_id=$4::uuid AND session_binding=$5::uuid AND session_epoch=$6 AND session_expires_at=$7 AND authority_lineage=$8::uuid AND authority_epoch=$9 AND space_id=$10 AND task_id=$11 AND task_version=$12 AND expires_at>$13`, account, result.admission.serverScope, k.selection.profileID, k.selection.tabID, result.admission.sessionBinding, result.admission.sessionEpoch, result.admission.sessionExpiresAt, result.epoch.lineage, result.epoch.value, k.selection.spaceID, k.selection.taskID, k.version, now).Scan(&stored, &enrolled, &result.expiresAt)
		if x != nil {
			return x
		}
		if now.Before(enrolled) || !result.expiresAt.After(now) || result.expiresAt.After(result.admission.sessionExpiresAt) || result.expiresAt.After(enrolled.Add(24*time.Hour)) {
			return errRestorationDenied
		}
		if x = admitRestorationSelection(ctx, tx, k.selection, &result.admission); x != nil {
			return x
		}
		raw, x := readPrivateTaskSnapshot(ctx, tx, k, false)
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
		return privateTaskSnapshotReceipt{}, receiptFailure(e)
	}
	if !privateTaskReceiptCurrent(s, result) {
		return privateTaskSnapshotReceipt{}, errRestorationDenied
	}
	return result, nil
}
