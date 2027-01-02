package auth

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/presence"
	"phara/internal/schema74"
)

type presenceReviewCapability struct {
	Version int    `json:"version"`
	Scope   string `json:"scope"`
	Self    bool   `json:"self"`
	Direct  bool   `json:"direct"`
	Members bool   `json:"members,omitempty"`
}

var errOrdinaryPresenceStartup = errors.New("presence requires approved owner M070, recovery and exact private table schema")

const proposedPresenceSchema = presence.DirectOwnerReleaseSchema

// Ordinary stage one is a real self/menu/catalogue route, only on the exact
// reviewed additive schema after explicit deployment selection. M069 cannot
// enable; migration proposal is intentionally outside the embedded ledger.
// Durable manual DND uses the existing M074 owner choice; optional delivery remains separately gated.
func (s *Service) ConfigureOrdinaryPresence(parent context.Context, flag string) error {
	return s.ConfigureOrdinaryPresenceWithDND(parent, flag, "0")
}

// The first DND-aware binary is a rollback bridge. It always reads persisted
// DND and permits exiting it. New entry remains OFF until a separately
// deployed successor explicitly enables it; the rollback target must already
// support DND rows. Neither startup nor flag changes erase a saved choice.
func (s *Service) ConfigureOrdinaryPresenceWithDND(parent context.Context, flag, dndFlag string) error {
	s.presenceDNDEntryEnabled = false
	if dndFlag != "" && dndFlag != "0" && dndFlag != "1" {
		return errOrdinaryPresenceStartup
	}
	if dndFlag == "1" && flag != "1" {
		return errOrdinaryPresenceStartup
	}
	if flag == "" || flag == "0" {
		s.presenceReview = nil
		s.presenceIncarnation = ""
		s.presenceDirectPeerUntil.Store(0)
		s.presenceMembersPeerUntil.Store(0)
		return nil
	}
	if flag != "1" || s.db == nil {
		return errOrdinaryPresenceStartup
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	if err := schema74.CheckOwner(ctx, s.db); err != nil {
		return errOrdinaryPresenceStartup
	}
	var min, max, count, distinct int
	if e := s.db.QueryRow(ctx, "SELECT min(version),max(version),count(*),count(DISTINCT version) FROM phara_schema_migrations").Scan(&min, &max, &count, &distinct); e != nil || min != 1 || max != proposedPresenceSchema || count != proposedPresenceSchema || distinct != count {
		return errOrdinaryPresenceStartup
	}
	var scope, inc, phase string
	var catalogue int64
	if e := s.db.QueryRow(ctx, "SELECT p.server_scope::text,e.incarnation::text,e.phase,c.version FROM phara_platform_config p CROSS JOIN phara_presence_review_epoch e CROSS JOIN phara_presence_review_catalog c WHERE p.singleton AND e.singleton AND c.singleton").Scan(&scope, &inc, &phase, &catalogue); e != nil || !platform.ValidID(scope) || !platform.ValidID(inc) || phase != "open" || catalogue < 1 {
		return errOrdinaryPresenceStartup
	}
	// Exact stage-one owned shape; no cross-role reads/writes. Volatile relations
	// must remain unlogged and backup-excluded by approved restore helper.
	for _, r := range []struct{ name, persistence, columns string }{
		{"epoch", "p", "singleton,incarnation,phase"}, {"catalog", "p", "singleton,version"}, {"templates", "p", "id,name,emoji,enabled,version"}, {"choices", "p", "account_id,mode,label_id,version,availability_revision"}, {"activity", "u", "account_id,incarnation,last_activity,last_confirmed"}, {"leases", "u", "id,connection_id,account_id,incarnation,session_id,session_epoch,sequence,confirmed_at,expires_at"}, {"checkpoint", "p", "account_id,incarnation,confirmed_at"}, {"catalog_actions", "p", "challenge_hash,server_scope,incarnation,actor_id,session_hash,session_epoch,authority_revision,purpose,intent_hash,issued_at,expires_at,state"}, {"connection_handles", "u", "handle_hash,lease_id"}, {"direct_requests", "p", "incarnation,request_id,viewer_id,expires_at"}, {"direct_budget", "p", "incarnation,viewer_id,window_start,count"},
	} {
		var ok bool
		e := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=$1 AND c.relkind='r' AND c.relpersistence::text=$2 AND pg_get_userbyid(c.relowner)=current_user AND (SELECT string_agg(a.attname,',' ORDER BY a.attnum) FROM pg_attribute a WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped)=$3 AND NOT EXISTS(SELECT 1 FROM pg_roles r WHERE NOT r.rolsuper AND r.rolname<>current_user AND left(r.rolname,3)<>'pg_' AND (has_table_privilege(r.oid,c.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER') OR has_any_column_privilege(r.oid,c.oid,'SELECT,INSERT,UPDATE,REFERENCES'))) AND NOT EXISTS(SELECT 1 FROM aclexplode(COALESCE(c.relacl,acldefault('r',c.relowner))) acl WHERE acl.grantee=0))`, "phara_presence_review_"+r.name, r.persistence, r.columns).Scan(&ok)
		if e != nil || !ok {
			return errOrdinaryPresenceStartup
		}
	}
	var allowed bool
	if e := s.db.QueryRow(ctx, "SELECT NOT EXISTS(SELECT 1 FROM phara_presence_review_choices WHERE mode NOT IN ('available','away','dnd'))").Scan(&allowed); e != nil || !allowed {
		return errOrdinaryPresenceStartup
	}
	s.presenceIncarnation = inc
	s.presenceDirectPeerUntil.Store(0)
	s.presenceMembersPeerUntil.Store(0)
	s.presenceReview = &presenceReviewCapability{Version: 1, Scope: scope, Self: true, Direct: false}
	s.presenceDNDEntryEnabled = dndFlag == "1"
	return nil
}
func (s *Service) ordinaryPresenceDNDEntryAllowed() bool {
	return s != nil && s.presenceReview != nil && s.presenceDNDEntryEnabled
}
func (s *Service) ordinaryPresenceCurrent(ctx context.Context) bool {
	if s.presenceReview == nil {
		return false
	}
	var current bool
	e := s.db.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM phara_platform_config p CROSS JOIN phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND p.server_scope=$1::uuid AND e.incarnation=$2::uuid AND e.phase='open' AND (SELECT count(*) FROM phara_schema_migrations)=$3 AND (SELECT max(version) FROM phara_schema_migrations)=$3)", s.presenceReview.Scope, s.presenceIncarnation, proposedPresenceSchema).Scan(&current)
	return e == nil && current
}
func (s *Service) registerOrdinaryPresence(mux *http.ServeMux) {
	if s.presenceReview == nil {
		return
	}
	bound := func(handler http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if !s.ordinaryPresenceCurrent(ctx) {
				http.Error(w, "presence unavailable", 503)
				return
			}
			scopes := r.Header.Values("X-Phara-Presence-Scope")
			if len(scopes) != 1 || scopes[0] != s.presenceReview.Scope {
				invalidCredentials(w)
				return
			}
			handler(w, r.WithContext(ctx))
		}
	}
	mux.HandleFunc(ownPresenceReviewRoute, bound(s.ownPresenceMenuReview))
	for _, path := range []string{presenceCatalogueReviewRoute, presenceCatalogueReviewRoute + "/prepare", presenceCatalogueReviewRoute + "/apply", presenceCatalogueReviewRoute + "/cancel"} {
		mux.HandleFunc(path, bound(s.presenceCatalogueReviewHTTP))
	}
	for _, path := range []string{presenceConnectReviewRoute, presenceHeartbeatReviewRoute, presenceCloseReviewRoute} {
		mux.HandleFunc(path, bound(s.presenceConnectionReview))
	}
}
func (s *Service) currentOrdinaryPresenceCapability(r *http.Request, account int64) *presenceReviewCapability {
	if s.presenceReview == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if !s.ordinaryPresenceCurrent(ctx) {
		return nil
	}
	var ok bool
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		f, e := lockPresenceReviewIdentity(ctx, tx, account, hashToken(s.cookieToken(r, "phara_session")))
		if e != nil {
			return e
		}
		ok = f.proof.Binding.Scope == s.presenceReview.Scope
		return nil
	})
	if e != nil || !ok {
		return nil
	}
	cap := *s.presenceReview
	cap.Direct = s.presenceDirectPeerUntil.Load() > time.Now().UnixMilli()
	cap.Members = s.presenceMembersPeerUntil.Load() > time.Now().UnixMilli()
	return &cap
}
