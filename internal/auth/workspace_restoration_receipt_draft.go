package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

// Draft only: the backing SQL lives in testdata, not migrations. No route,
// public proof/grant, host wiring or production schema is registered. Receipt
// fields are private to the server authority module, not a JSON response.
type workspaceRestorationEpoch struct {
	lineage string
	value   int64
}
type workspaceRestorationReceipt struct {
	admission      workspaceRestorationAdmission
	epoch          workspaceRestorationEpoch
	metadataDigest [32]byte
	expiresAt      time.Time
}

type workspaceReceiptTaskProjection struct {
	Layout string `json:"layout"`
	CardID int64  `json:"cardId,omitempty"`
}
type workspaceReceiptProjection struct {
	Schema     int                             `json:"schema"`
	Type       string                          `json:"type"`
	View       string                          `json:"view"`
	SpaceID    int64                           `json:"spaceId"`
	DocumentID int64                           `json:"documentId,omitempty"`
	FolderID   int64                           `json:"folderId,omitempty"`
	Tasks      *workspaceReceiptTaskProjection `json:"tasks,omitempty"`
}

// Exact server-owned canonical subset of encodeUIRestoration. Only enumerated
// ASCII fields and safe machine IDs, no caller digest, text, URL, filter, scroll,
// pane, expanded ID list, historical version, dock or arbitrary JSON. Field
// order intentionally matches the shared TS normalized JSON.stringify projection.
func restorationReceiptDigest(v workspaceRestorationSelection, layout string) ([32]byte, error) {
	if !v.valid() {
		return [32]byte{}, errRestorationDenied
	}
	p := workspaceReceiptProjection{Schema: 1, Type: "workspace", View: v.view, SpaceID: v.spaceID, DocumentID: v.documentID, FolderID: v.folderID}
	if v.view == "tasks" {
		switch layout {
		case "table", "board", "timeline", "links":
		default:
			return [32]byte{}, errRestorationDenied
		}
		p.Tasks = &workspaceReceiptTaskProjection{Layout: layout, CardID: v.taskID}
	} else if layout != "" {
		return [32]byte{}, errRestorationDenied
	}
	raw, e := json.Marshal(p)
	if e != nil || len(raw) > 512 {
		return [32]byte{}, errRestorationUnavailable
	}
	return sha256.Sum256(raw), nil
}

func restorationEpoch(ctx context.Context, tx pgx.Tx, lock bool) (workspaceRestorationEpoch, error) {
	var e workspaceRestorationEpoch
	query := `SELECT lineage::text,epoch FROM public.phara_workspace_acl_epoch_draft WHERE singleton`
	if lock {
		query += " FOR SHARE"
	}
	if err := tx.QueryRow(ctx, query).Scan(&e.lineage, &e.value); err != nil {
		return e, errRestorationUnavailable
	}
	if !platform.ValidID(e.lineage) || !restorationID(e.value) {
		return workspaceRestorationEpoch{}, errRestorationUnavailable
	}
	return e, nil
}
func receiptFailure(err error) error {
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, errRestorationDenied) {
		return errRestorationDenied
	}
	return errRestorationUnavailable
}
func receiptCurrent(s *Service, r workspaceRestorationReceipt) bool {
	current := s.now().UTC()
	return !current.Before(r.admission.observedAt) && r.expiresAt.After(current) && r.admission.sessionExpiresAt.After(current)
}

// Enrollment is a server-side write of one bounded UI-only digest receipt, not
// permission to release cached content. Actual live session and all selected
// object ACL checks share a repeatable-read transaction with the epoch snapshot.
// FOR SHARE of the epoch serializes against the epoch-changing ACL transaction.
// No raw session ID, cookie/hash, token, caller digest, or content stored.
func (s *Service) enrollWorkspaceRestorationReceipt(r *http.Request, v workspaceRestorationSelection, layout string) (workspaceRestorationReceipt, error) {
	digest, err := restorationReceiptDigest(v, layout)
	if err != nil {
		return workspaceRestorationReceipt{}, err
	}
	account, token, err := s.restorationRequestIdentity(r, v)
	if err != nil {
		return workspaceRestorationReceipt{}, err
	}
	if s.db == nil || s.now == nil {
		return workspaceRestorationReceipt{}, errRestorationUnavailable
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	observed := s.now().UTC().Truncate(time.Microsecond)
	if !restorationID(observed.UnixMilli()) {
		return workspaceRestorationReceipt{}, errRestorationUnavailable
	}
	var result workspaceRestorationReceipt
	err = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadWrite}, func(tx pgx.Tx) error {
		var e error
		// Authenticate before taking the shared ACL epoch lock. If the epoch
		// changes after this repeatable-read snapshot, the lock/read fails
		// serialization rather than enrolling against an ambiguous snapshot.
		result.admission, e = s.readRestorationSession(ctx, tx, v.profileID, account, token, observed)
		if e != nil {
			return e
		}
		result.epoch, e = restorationEpoch(ctx, tx, true)
		if e != nil {
			return e
		}
		if e = admitRestorationSelection(ctx, tx, v, &result.admission); e != nil {
			return e
		}
		result.metadataDigest = digest
		result.expiresAt = observed.Add(24 * time.Hour)
		if result.admission.sessionExpiresAt.Before(result.expiresAt) {
			result.expiresAt = result.admission.sessionExpiresAt
		}
		if !receiptCurrent(s, result) {
			return errRestorationDenied
		}
		// One latest receipt per account, deliberate bounded first slice. An
		// authenticated account cannot allocate unbounded rows by random tabs.
		_, e = tx.Exec(ctx, `INSERT INTO public.phara_workspace_restoration_receipt_draft(account_id,server_scope,profile_id,tab_id,session_binding,session_epoch,session_expires_at,epoch_lineage,permission_epoch,space_id,view_kind,document_id,folder_id,task_id,task_layout,metadata_digest,enrolled_at,expires_at)
            VALUES($1,$2::uuid,$3::uuid,$4::uuid,$5::uuid,$6,$7,$8::uuid,$9,$10,$11,NULLIF($12::bigint,0),NULLIF($13::bigint,0),NULLIF($14::bigint,0),NULLIF($15,''),$16,$17,$18)
            ON CONFLICT(account_id) DO UPDATE SET server_scope=excluded.server_scope,profile_id=excluded.profile_id,tab_id=excluded.tab_id,session_binding=excluded.session_binding,session_epoch=excluded.session_epoch,session_expires_at=excluded.session_expires_at,epoch_lineage=excluded.epoch_lineage,permission_epoch=excluded.permission_epoch,space_id=excluded.space_id,view_kind=excluded.view_kind,document_id=excluded.document_id,folder_id=excluded.folder_id,task_id=excluded.task_id,task_layout=excluded.task_layout,metadata_digest=excluded.metadata_digest,enrolled_at=excluded.enrolled_at,expires_at=excluded.expires_at`, account, result.admission.serverScope, v.profileID, v.tabID, result.admission.sessionBinding, result.admission.sessionEpoch, result.admission.sessionExpiresAt, result.epoch.lineage, result.epoch.value, v.spaceID, v.view, v.documentID, v.folderID, v.taskID, layout, digest[:], observed, result.expiresAt)
		return e
	})
	token = ""
	if err != nil {
		return workspaceRestorationReceipt{}, receiptFailure(err)
	}
	if !receiptCurrent(s, result) {
		return workspaceRestorationReceipt{}, errRestorationDenied
	}
	return result, nil
}

// Restore lookup does NOT accept prior object IDs or expected digest from guest.
// After current real account/session check, recover the exact receipt only for
// the requested profile/tab/member-space/view and current epoch lineage/value.
// Re-admit all stored selected IDs and recompute canonical digest before returning
// internal evidence. Revokes/rejoin, expired, wrong scope, corrupt or missing
// receipt deny. Not an offline read, no lease refresh; no content read/write.
func (s *Service) inspectWorkspaceRestorationReceipt(r *http.Request, v workspaceRestorationSelection) (workspaceRestorationReceipt, error) {
	if v.documentID != 0 || v.folderID != 0 || v.taskID != 0 {
		return workspaceRestorationReceipt{}, errRestorationDenied
	}
	account, token, err := s.restorationRequestIdentity(r, v)
	if err != nil {
		return workspaceRestorationReceipt{}, err
	}
	if s.db == nil || s.now == nil {
		return workspaceRestorationReceipt{}, errRestorationUnavailable
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	observed := s.now().UTC().Truncate(time.Microsecond)
	if !restorationID(observed.UnixMilli()) {
		return workspaceRestorationReceipt{}, errRestorationUnavailable
	}
	var result workspaceRestorationReceipt
	err = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var e error
		result.admission, e = s.readRestorationSession(ctx, tx, v.profileID, account, token, observed)
		if e != nil {
			return e
		}
		result.epoch, e = restorationEpoch(ctx, tx, false)
		if e != nil {
			return e
		}
		selected := v
		var layout string
		var stored []byte
		var enrolled time.Time
		if e = tx.QueryRow(ctx, `SELECT COALESCE(document_id,0),COALESCE(folder_id,0),COALESCE(task_id,0),COALESCE(task_layout,''),metadata_digest,enrolled_at,expires_at
            FROM public.phara_workspace_restoration_receipt_draft WHERE account_id=$1 AND server_scope=$2::uuid AND profile_id=$3::uuid AND tab_id=$4::uuid
            AND session_binding=$5::uuid AND session_epoch=$6 AND session_expires_at=$7 AND epoch_lineage=$8::uuid AND permission_epoch=$9
            AND space_id=$10 AND view_kind=$11 AND expires_at>$12`, account, result.admission.serverScope, v.profileID, v.tabID, result.admission.sessionBinding, result.admission.sessionEpoch, result.admission.sessionExpiresAt, result.epoch.lineage, result.epoch.value, v.spaceID, v.view, observed).Scan(&selected.documentID, &selected.folderID, &selected.taskID, &layout, &stored, &enrolled, &result.expiresAt); e != nil {
			return e
		}
		if observed.Before(enrolled) || !result.expiresAt.After(observed) || result.expiresAt.After(result.admission.sessionExpiresAt) || result.expiresAt.After(enrolled.Add(24*time.Hour)) {
			return errRestorationDenied
		}
		digest, e := restorationReceiptDigest(selected, layout)
		if e != nil || subtle.ConstantTimeCompare(digest[:], stored) != 1 {
			return errRestorationDenied
		}
		if e = admitRestorationSelection(ctx, tx, selected, &result.admission); e != nil {
			return e
		}
		result.metadataDigest = digest
		return nil
	})
	token = ""
	if err != nil {
		return workspaceRestorationReceipt{}, receiptFailure(err)
	}
	if !receiptCurrent(s, result) {
		return workspaceRestorationReceipt{}, errRestorationDenied
	}
	return result, nil
}
