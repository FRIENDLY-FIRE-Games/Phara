package auth

// Review-only self menu API. Private handlers are NOT registered in ordinary
// Service.Register or any production composition. No general presence reads,
// no lease/activity claim, no admin catalogue write or preference activation.
import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/presence"
)

const ownPresenceReviewRoute = "/api/auth/personal/presence-review"

type presenceMenuReviewSnapshot struct {
	Scope            string              `json:"serverScope"`
	Account          int64               `json:"accountId"`
	Version          int64               `json:"version"`
	CatalogueVersion int64               `json:"catalogueVersion"`
	Mode             presence.Mode       `json:"mode"`
	Status           presence.BaseStatus `json:"status"`
	SelectedLabelID  string              `json:"selectedLabelId"`
	Catalogue        []presence.Label    `json:"catalogue"`
}

// Current self-only read. An absent status choice yields the existing model's
// default Available choice for UI, without persisting it and without granting
// notification policy or pretending Online. Actual status needs genuine lease.
func (s *Service) readPresenceMenuReview(parent context.Context, account int64, sessionHash []byte, scope string) (presenceMenuReviewSnapshot, error) {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	var out presenceMenuReviewSnapshot
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		f, e := lockPresenceReviewIdentity(ctx, tx, account, sessionHash)
		if e != nil {
			return e
		}
		if f.proof.Binding.Scope != scope {
			return presence.ErrDenied
		}
		var choice presence.Settings
		e = tx.QueryRow(ctx, `SELECT mode,COALESCE(label_id::text,''),version,availability_revision FROM phara_presence_review_choices WHERE account_id=$1 FOR SHARE`, account).Scan(&choice.Mode, &choice.LabelID, &choice.Version, &choice.AvailabilityRevision)
		if errors.Is(e, pgx.ErrNoRows) {
			choice = presence.DefaultSettings()
		} else if e != nil {
			return e
		}
		if _, e = presence.New(f.proof.Binding, choice, time.Time{}); e != nil {
			return e
		}
		var catalogue int64
		if e = tx.QueryRow(ctx, `SELECT version FROM phara_presence_review_catalog WHERE singleton FOR SHARE`).Scan(&catalogue); e != nil {
			return e
		}
		if catalogue < 1 || catalogue > 9007199254740991 || choice.Version > 9007199254740991 || account > 9007199254740991 {
			return presence.ErrProjection
		}
		rows, e := tx.Query(ctx, `SELECT id::text,name,emoji FROM phara_presence_review_templates WHERE enabled ORDER BY id LIMIT $1`, presence.MaxTemplates+1)
		if e != nil {
			return e
		}
		list := make([]presence.Label, 0)
		for rows.Next() {
			var l presence.Label
			if e = rows.Scan(&l.ID, &l.Name, &l.Emoji); e != nil {
				rows.Close()
				return e
			}
			list = append(list, l)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return e
		}
		if len(list) > presence.MaxTemplates {
			return presence.ErrProjection
		}
		// Catalog projection includes only currently valid enabled choices.
		// A retired selection remains retained privately; don't display its old
		// name/emoji or arbitrary remote asset path. No user list/telemetry.
		current := make([]presence.Label, 0, len(list))
		for _, l := range list {
			if !platform.ValidID(l.ID) || !presence.ValidTemplateText(l.Name, l.Emoji) {
				return presence.ErrProjection
			}
			if e = validateEmojiValue(ctx, tx, l.Emoji, false); e != nil {
				if errors.Is(e, errEmojiInvalid) {
					continue
				}
				return e
			}
			current = append(current, l)
		}
		var now time.Time
		if e = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); e != nil {
			return e
		}
		var live, active bool
		e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM phara_presence_review_leases l JOIN phara_web_sessions w ON w.account_id=l.account_id AND w.platform_session_id=l.session_id AND w.platform_session_epoch=l.session_epoch WHERE l.account_id=$1 AND l.incarnation=$2::uuid AND l.expires_at>$3 AND w.expires_at>$3),EXISTS(SELECT 1 FROM phara_presence_review_activity a WHERE a.account_id=$1 AND a.incarnation=$2::uuid AND a.last_activity<=$3 AND a.last_activity>$3::timestamptz-interval '5 minutes')`, account, f.proof.Binding.Incarnation, now).Scan(&live, &active)
		if e != nil {
			return e
		}
		if e = presenceReviewIdentityStillCurrent(ctx, tx, f); e != nil {
			return e
		}
		out = presenceMenuReviewSnapshot{Scope: f.proof.Binding.Scope, Account: account, Version: choice.Version, CatalogueVersion: catalogue, Mode: choice.Mode, Status: presenceReviewStatus(choice.Mode, live, active), SelectedLabelID: choice.LabelID, Catalogue: current}
		return nil
	})
	if e != nil {
		return presenceMenuReviewSnapshot{}, e
	}
	return out, nil
}

type presenceMenuReviewChange struct {
	Kind                              string
	ExpectedVersion, CatalogueVersion int64
	Mode                              presence.Mode
	LabelID                           string
}

// Exact required fields, no duplicate/unknown/null, client cannot send
// account/target/status/online/lease/clock or make Offline a selection.
func parsePresenceMenuReviewChange(raw []byte) (presenceMenuReviewChange, error) {
	var result presenceMenuReviewChange
	var fields map[string]json.RawMessage
	if !platform.DecodeStrictJSON(raw, &fields) || fields == nil {
		return result, presence.ErrInvalid
	}
	decode := func(key string, out any) bool {
		v, ok := fields[key]
		return ok && !bytes.Equal(bytes.TrimSpace(v), []byte("null")) && json.Unmarshal(v, out) == nil
	}
	if !decode("kind", &result.Kind) || !decode("expectedVersion", &result.ExpectedVersion) || result.ExpectedVersion < 1 {
		return result, presence.ErrInvalid
	}
	switch result.Kind {
	case "mode":
		if len(fields) != 3 || !decode("mode", &result.Mode) || (result.Mode != presence.Available && result.Mode != presence.ManualAway && result.Mode != presence.DoNotDisturb) {
			return result, presence.ErrInvalid
		}
	case "label":
		if len(fields) != 4 || !decode("expectedCatalogue", &result.CatalogueVersion) || result.CatalogueVersion < 1 || !decode("labelId", &result.LabelID) || result.LabelID != "" && !platform.ValidID(result.LabelID) {
			return result, presence.ErrInvalid
		}
	default:
		return result, presence.ErrInvalid
	}
	return result, nil
}
func (s *Service) ownPresenceMenuReview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	// Strict same-origin mutation; GET exact own cookie + canonical actor only.
	if r.Method != http.MethodGet && r.Method != http.MethodPut {
		respond(w, http.StatusMethodNotAllowed, map[string]string{"error": "method"})
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		respond(w, http.StatusBadRequest, map[string]string{"error": "request"})
		return
	}
	if r.Method == http.MethodPut {
		if origins := r.Header.Values("Origin"); len(origins) != 1 || origins[0] != s.origin {
			respond(w, http.StatusForbidden, map[string]string{"error": "origin"})
			return
		}
	}
	scopes := r.Header.Values("X-Phara-Presence-Scope")
	if len(scopes) != 1 || !platform.ValidID(scopes[0]) {
		invalidCredentials(w)
		return
	}
	scope := scopes[0]
	bound := ownCurrentSessionActor(r.Header.Values("X-Phara-Account"))
	if bound == 0 {
		invalidCredentials(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	a, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if a.ID != bound {
		invalidCredentials(w)
		return
	}
	digest := hashToken(s.cookieToken(r, "phara_session"))
	var e error
	if r.Method == http.MethodPut {
		var raw json.RawMessage
		if !readJSON(w, r, &raw, 1024) {
			return
		}
		change, invalid := parsePresenceMenuReviewChange(raw)
		if invalid != nil {
			respond(w, http.StatusBadRequest, map[string]string{"error": "request"})
			return
		}
		if change.Kind == "mode" {
			_, e = s.selectPresenceReviewModeBound(ctx, a.ID, digest, scope, change.ExpectedVersion, change.Mode)
		} else {
			_, e = s.selectPresenceReviewLabelBound(ctx, a.ID, digest, scope, change.ExpectedVersion, change.CatalogueVersion, change.LabelID)
		}
		if e != nil {
			presenceMenuReviewError(w, e)
			return
		}
	}
	v, e := s.readPresenceMenuReview(ctx, a.ID, digest, scope)
	if e != nil {
		presenceMenuReviewError(w, e)
		return
	}
	if s.ordinaryPresenceDNDEntryAllowed() {
		w.Header().Set("X-Phara-Presence-DND", "1")
	}
	respond(w, http.StatusOK, v)
}
func presenceMenuReviewError(w http.ResponseWriter, e error) {
	switch {
	case errors.Is(e, presence.ErrConflict):
		respond(w, http.StatusConflict, map[string]string{"error": "presence-conflict"})
	case errors.Is(e, presence.ErrInvalid), errors.Is(e, errEmojiInvalid):
		respond(w, http.StatusBadRequest, map[string]string{"error": "request"})
	case presenceReviewDenied(e):
		invalidCredentials(w)
	default:
		respond(w, http.StatusServiceUnavailable, map[string]string{"error": "presence-unavailable"})
	}
}
