package auth

// Admin catalogue via the explicitly gated ordinary owner Service.Register.
// No generic reauth token or global user data. Current owner admin+MFA
// checked inside every method.
import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"net/http"
	"phara/internal/platform"
	"phara/internal/presence"
	"time"
)

const presenceCatalogueReviewRoute = "/api/auth/admin/presence-review/catalogue"

type presenceCatalogueRowReview struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Emoji   string `json:"emoji"`
	Enabled bool   `json:"enabled"`
	Version int64  `json:"version"`
}
type presenceCatalogueSnapshotReview struct {
	Scope     string                       `json:"serverScope"`
	Actor     int64                        `json:"accountId"`
	Version   int64                        `json:"version"`
	Templates []presenceCatalogueRowReview `json:"templates"`
}

func (s *Service) readPresenceCatalogueReview(parent context.Context, account int64, hash []byte, scope string) (presenceCatalogueSnapshotReview, error) {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	out := presenceCatalogueSnapshotReview{Scope: scope, Actor: account, Templates: []presenceCatalogueRowReview{}}
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		f, e := s.lockFreshOwnerIdentityForPurpose(ctx, tx, account, hash, false, freshOwnerPresenceCatalogue)
		if e != nil {
			return e
		}
		if f.authority.scope != scope {
			return presence.ErrDenied
		}
		if e = tx.QueryRow(ctx, `SELECT version FROM phara_presence_review_catalog WHERE singleton FOR SHARE`).Scan(&out.Version); e != nil {
			return e
		}
		if out.Version < 1 || out.Version > 9007199254740991 {
			return presence.ErrProjection
		}
		rows, e := tx.Query(ctx, `SELECT id::text,name,emoji,enabled,version FROM phara_presence_review_templates ORDER BY id LIMIT $1`, presence.MaxTemplates+1)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var item presenceCatalogueRowReview
			if e = rows.Scan(&item.ID, &item.Name, &item.Emoji, &item.Enabled, &item.Version); e != nil {
				return e
			}
			if !platform.ValidID(item.ID) || !presence.ValidTemplateText(item.Name, item.Emoji) || item.Version < 1 || item.Version > 9007199254740991 {
				return presence.ErrProjection
			}
			out.Templates = append(out.Templates, item)
		}
		if len(out.Templates) > presence.MaxTemplates {
			return presence.ErrProjection
		}
		return rows.Err()
	})
	if e != nil {
		return presenceCatalogueSnapshotReview{}, e
	}
	return out, nil
}
func exactPresenceReviewFields(raw []byte, keys ...string) bool {
	var fields map[string]json.RawMessage
	if !platform.DecodeStrictJSON(raw, &fields) || len(fields) != len(keys) {
		return false
	}
	for _, key := range keys {
		v, ok := fields[key]
		if !ok || string(v) == "null" {
			return false
		}
	}
	return true
}
func parsePresenceCatalogueIntentReview(raw []byte) (presenceCatalogueIntent, bool) {
	var intent presenceCatalogueIntent
	ok := exactPresenceReviewFields(raw, "id", "expectedCatalogue", "expectedTemplate", "name", "emoji", "enabled") && platform.DecodeStrictJSON(raw, &intent) && intent.ExpectedCatalogue <= 9007199254740991 && intent.ExpectedTemplate <= 9007199254740991
	return intent, ok
}
func catalogueReviewError(w http.ResponseWriter, e error) {
	switch {
	case errors.Is(e, errFreshOwnerAdmin):
		respond(w, http.StatusForbidden, map[string]string{"error": "admin"})
	case errors.Is(e, presence.ErrCapacity):
		respond(w, http.StatusTooManyRequests, map[string]string{"error": "capacity"})
	default:
		presenceMenuReviewError(w, e)
	}
}
func (s *Service) presenceCatalogueReviewHTTP(w http.ResponseWriter, r *http.Request) {
	if s.presenceReview == nil {
		http.NotFound(w, r)
		return
	}
	scope := s.presenceReview.Scope
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		respond(w, 400, map[string]string{"error": "request"})
		return
	}
	if r.Method != http.MethodGet {
		if origins := r.Header.Values("Origin"); len(origins) != 1 || origins[0] != s.origin {
			respond(w, 403, map[string]string{"error": "origin"})
			return
		}
	}
	actor := ownCurrentSessionActor(r.Header.Values("X-Phara-Account"))
	if actor == 0 {
		invalidCredentials(w)
		return
	}
	a, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if a.ID != actor {
		invalidCredentials(w)
		return
	}
	hash := hashToken(s.cookieToken(r, "phara_session"))
	if r.Method == http.MethodGet && r.URL.Path == presenceCatalogueReviewRoute {
		out, e := s.readPresenceCatalogueReview(r.Context(), actor, hash, scope)
		if e != nil {
			catalogueReviewError(w, e)
			return
		}
		respond(w, 200, out)
		return
	}
	if r.Method != http.MethodPost {
		respond(w, 405, map[string]string{"error": "method"})
		return
	}
	var raw json.RawMessage
	if !readJSON(w, r, &raw, 4096) {
		return
	}
	switch r.URL.Path {
	case presenceCatalogueReviewRoute + "/prepare":
		in, ok := parsePresenceCatalogueIntentReview(raw)
		if !ok {
			respond(w, 400, map[string]string{"error": "request"})
			return
		}
		out, e := s.preparePresenceCatalogueReviewBound(r.Context(), actor, hash, scope, in)
		if e != nil {
			catalogueReviewError(w, e)
			return
		}
		respond(w, 200, struct {
			Handle    string                  `json:"handle"`
			ExpiresAt time.Time               `json:"expiresAt"`
			Intent    presenceCatalogueIntent `json:"intent"`
		}{out.Handle, out.ExpiresAt, out.Intent})
	case presenceCatalogueReviewRoute + "/apply":
		var req struct {
			Handle   string          `json:"handle"`
			Password string          `json:"password"`
			Code     string          `json:"code"`
			Intent   json.RawMessage `json:"intent"`
		}
		if !exactPresenceReviewFields(raw, "handle", "password", "code", "intent") || !platform.DecodeStrictJSON(raw, &req) {
			respond(w, 400, map[string]string{"error": "request"})
			return
		}
		in, ok := parsePresenceCatalogueIntentReview(req.Intent)
		if !ok {
			respond(w, 400, map[string]string{"error": "request"})
			return
		}
		result, e := s.applyPresenceCatalogueReviewBound(r.Context(), actor, hash, scope, req.Handle, req.Password, req.Code, in)
		if e != nil {
			catalogueReviewError(w, e)
			return
		}
		switch result {
		case freshOwnerCommitted:
			respond(w, 200, map[string]bool{"committed": true})
		case freshOwnerDenied:
			respond(w, 403, map[string]string{"error": "proof"})
		case freshOwnerRateLimited:
			respond(w, 429, map[string]string{"error": "capacity"})
		default:
			respond(w, 409, map[string]string{"error": "obsolete"})
		}
	case presenceCatalogueReviewRoute + "/cancel":
		var req struct {
			Handle string `json:"handle"`
		}
		if !exactPresenceReviewFields(raw, "handle") || !platform.DecodeStrictJSON(raw, &req) {
			respond(w, 400, map[string]string{"error": "request"})
			return
		}
		if e := s.cancelPresenceCatalogueReviewBound(r.Context(), actor, hash, scope, req.Handle); e != nil {
			catalogueReviewError(w, e)
			return
		}
		respond(w, 200, map[string]bool{"cancelled": true})
	default:
		http.NotFound(w, r)
	}
}
