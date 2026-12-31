package auth

// Unregistered self-only settings adapter for the future M072 gated menu.
// This is not a capability: no normal Service.Register caller exists.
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

const ownQuietReviewRoute = "/api/auth/personal/quiet-hours-review"

type personalQuietReviewChange struct {
	ExpectedPolicy   int64              `json:"expectedPolicy"`
	ExpectedPersonal int64              `json:"expectedPersonal"`
	Overridden       bool               `json:"overridden"`
	Schedule         draftQuietSchedule `json:"schedule"`
}

func parsePersonalQuietReviewChange(raw []byte) (personalQuietReviewChange, error) {
	var out personalQuietReviewChange
	fields, e := draftQuietObject(raw, "expectedPolicy", "expectedPersonal", "overridden", "schedule")
	if e != nil {
		return out, e
	}
	check := func(values map[string]json.RawMessage) bool {
		for _, v := range values {
			if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
				return false
			}
		}
		return true
	}
	parts, e := draftQuietObject(fields["schedule"], "enabled", "zone", "startMinute", "endMinute")
	if e != nil || !check(fields) || !check(parts) || json.Unmarshal(raw, &out) != nil || out.ExpectedPolicy < 1 || out.ExpectedPolicy > 9007199254740991 || out.ExpectedPersonal < 0 || out.ExpectedPersonal >= 9007199254740991 || !validPersonalQuietReview(out.Overridden, out.Schedule) {
		return personalQuietReviewChange{}, draftQuietInvalid
	}
	return out, nil
}

func (s *Service) readPersonalQuietReview(ctx context.Context, account int64, sessionHash []byte, scope string) (personalQuietReviewSnapshot, error) {
	var out personalQuietReviewSnapshot
	b := s.effectiveFenceReview
	if b == nil || b.scope != scope || s.db == nil {
		return out, errEffectiveFence
	}
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		f, e := lockPresenceReviewIdentity(ctx, tx, account, sessionHash)
		if e != nil {
			return e
		}
		if f.proof.Binding.Scope != scope || f.proof.Binding.Incarnation != b.incarnation {
			return presence.ErrDenied
		}
		if e = effectiveBindingValid(ctx, tx, *b); e != nil {
			return e
		}
		actual, e := lockEffectiveGlobalActual(ctx, tx)
		if e != nil {
			return e
		}
		current, e := lockEffectiveFenceGlobal(ctx, tx, *b, false)
		if e != nil || !effectiveGlobalSame(actual, current) {
			return errEffectiveFence
		}
		out, e = loadPersonalQuietReview(ctx, tx, account)
		if e != nil {
			return e
		}
		if out.Policy.Version > 9007199254740991 || out.Version > 9007199254740991 {
			return draftQuietInvalid
		}
		return presenceReviewIdentityStillCurrent(ctx, tx, f)
	})
	if e != nil {
		return personalQuietReviewSnapshot{}, e
	}
	return out, nil
}

func (s *Service) ownQuietReviewHTTP(w http.ResponseWriter, r *http.Request) {
	// The ordinary release cannot call this route even if manually mounted.
	if !reviewedPresenceOwnerLifecycle || s.effectiveFenceReview == nil {
		respond(w, http.StatusServiceUnavailable, map[string]string{"error": "quiet-unavailable"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodPut {
		respond(w, http.StatusMethodNotAllowed, map[string]string{"error": "method"})
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		respond(w, http.StatusBadRequest, map[string]string{"error": "request"})
		return
	}
	if r.Method == http.MethodPut {
		if v := r.Header.Values("Origin"); len(v) != 1 || v[0] != s.origin {
			respond(w, http.StatusForbidden, map[string]string{"error": "origin"})
			return
		}
	}
	scope := r.Header.Values("X-Phara-Presence-Scope")
	actor := ownCurrentSessionActor(r.Header.Values("X-Phara-Account"))
	if len(scope) != 1 || !platform.ValidID(scope[0]) || scope[0] != s.effectiveFenceReview.scope || actor == 0 {
		invalidCredentials(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if account.ID != actor {
		invalidCredentials(w)
		return
	}
	session := hashToken(s.cookieToken(r, "phara_session"))
	var value personalQuietReviewSnapshot
	var e error
	if r.Method == http.MethodPut {
		var raw json.RawMessage
		if !readJSON(w, r, &raw, 1024) {
			return
		}
		change, err := parsePersonalQuietReviewChange(raw)
		if err != nil {
			respond(w, http.StatusBadRequest, map[string]string{"error": "request"})
			return
		}
		value, e = s.savePersonalQuietReview(ctx, actor, session, scope[0], change.ExpectedPolicy, change.ExpectedPersonal, change.Overridden, change.Schedule)
	} else {
		value, e = s.readPersonalQuietReview(ctx, actor, session, scope[0])
	}
	if e != nil {
		switch {
		case errors.Is(e, draftQuietLocked):
			respond(w, http.StatusConflict, map[string]string{"error": "quiet-mandatory"})
		case errors.Is(e, presence.ErrConflict):
			respond(w, http.StatusConflict, map[string]string{"error": "quiet-conflict"})
		case presenceReviewDenied(e):
			invalidCredentials(w)
		default:
			respond(w, http.StatusServiceUnavailable, map[string]string{"error": "quiet-unavailable"})
		}
		return
	}
	respond(w, http.StatusOK, map[string]any{"serverScope": scope[0], "accountId": actor, "policy": value.Policy, "version": value.Version, "overridden": value.Overridden, "schedule": value.Schedule})
}
