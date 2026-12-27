package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"
)

const adminAuditScanLimit = 10_000
const adminAuditExportLimit = 1000

var auditCode = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,99}$`)
var errAdminAuditQuery = errors.New("invalid audit filters")

type adminAuditFilter struct {
	days                      int
	before, actorID           int64
	action, actorName, module string
	export                    bool
}
type adminAuditEntry struct {
	auditEntry
	Module string `json:"module"`
}
type adminAuditResult struct {
	Events      []adminAuditEntry `json:"events"`
	AsOf        time.Time         `json:"asOf"`
	Days        int               `json:"days"`
	Limit       int               `json:"limit"`
	ScanLimit   int               `json:"scanLimit"`
	NextBefore  int64             `json:"nextBefore,omitempty"`
	ScanLimited bool              `json:"scanLimited"`
	Truncated   bool              `json:"truncated"`
}

func auditPositiveID(raw string) (int64, bool) {
	n, err := strconv.ParseInt(raw, 10, 64)
	return n, err == nil && n > 0 && n <= overviewMaxSafeInteger && strconv.FormatInt(n, 10) == raw
}
func parseAdminAuditFilter(raw string) (adminAuditFilter, error) {
	f := adminAuditFilter{days: 90}
	if len(raw) > 2048 {
		return f, errAdminAuditQuery
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return f, errAdminAuditQuery
	}
	for key, v := range values {
		if len(v) != 1 || v[0] == "" {
			return f, errAdminAuditQuery
		}
		value := v[0]
		switch key {
		case "days":
			switch value {
			case "1", "7", "30", "90":
				f.days, _ = strconv.Atoi(value)
			default:
				return f, errAdminAuditQuery
			}
		case "before":
			n, ok := auditPositiveID(value)
			if !ok {
				return f, errAdminAuditQuery
			}
			f.before = n
		case "actorId":
			n, ok := auditPositiveID(value)
			if !ok {
				return f, errAdminAuditQuery
			}
			f.actorID = n
		case "actorName":
			if !utf8.ValidString(value) || utf8.RuneCountInString(value) > 100 {
				return f, errAdminAuditQuery
			}
			for _, r := range value {
				if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
					return f, errAdminAuditQuery
				}
			}
			f.actorName = norm.NFC.String(strings.TrimSpace(value))
			if f.actorName == "" {
				return f, errAdminAuditQuery
			}
		case "action":
			if !auditCode.MatchString(value) {
				return f, errAdminAuditQuery
			}
			f.action = value
		case "module":
			switch value {
			case "security", "integrations", "workspace", "documents", "tasks", "agents", "emoji", "other":
				f.module = value
			default:
				return f, errAdminAuditQuery
			}
		case "export":
			if value != "1" {
				return f, errAdminAuditQuery
			}
			f.export = true
		default:
			return f, errAdminAuditQuery
		}
	}
	if f.actorID != 0 && f.actorName != "" || f.export && f.before != 0 {
		return f, errAdminAuditQuery
	}
	return f, nil
}

// A server-console endpoint, separate from legacy and space-owner audit routes.
// Exact bound account and MFA admin are mandatory, including for exports.
func (s *Service) adminAudit(w http.ResponseWriter, r *http.Request) {
	headers := r.Header.Values("X-Phara-Account")
	if len(headers) != 1 {
		invalidCredentials(w)
		return
	}
	bound, ok := auditPositiveID(headers[0])
	if !ok {
		invalidCredentials(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	account, ok := s.requireAdminAccount(w, r)
	if !ok {
		return
	}
	if account.ID != bound {
		invalidCredentials(w)
		return
	}
	filter, err := parseAdminAuditFilter(r.URL.RawQuery)
	if err != nil {
		respond(w, http.StatusBadRequest, map[string]string{"error": "audit-query"})
		return
	}
	if !s.adminAuditLimiter.allow(account.ID, s.now()) || !s.adminAuditMu.TryLock() {
		w.Header().Set("Retry-After", "1")
		limited(w)
		return
	}
	defer s.adminAuditMu.Unlock()
	result, err := s.readAdminAudit(ctx, filter)
	if err != nil {
		respond(w, http.StatusServiceUnavailable, map[string]string{"error": "audit-unavailable"})
		return
	}
	// Recheck the committed role/session before returning even a successful read.
	current, ok := s.requireAdminAccount(w, r)
	if !ok {
		return
	}
	if current.ID != account.ID {
		invalidCredentials(w)
		return
	}
	respond(w, http.StatusOK, result)
}

// At most 10,000 retained audit rows are projected and filtered per window.
// The candidate extra row indicates a bounded window without inventing totals.
// The query reads only audit metadata and optional current profile/service/space
// labels; no account email, secrets, message/document bodies or messenger DB.
const adminAuditSQL = `WITH candidate AS MATERIALIZED (
 SELECT id,occurred_at,actor_id,space_id,action,origin,outcome,object_kind,object_id,related_id,role
 FROM phara_audit_events WHERE occurred_at>$1 AND occurred_at<=$2 AND ($3::bigint=0 OR id<$3)
 ORDER BY id DESC LIMIT $4::int+1
), bounded AS MATERIALIZED (
 SELECT * FROM candidate ORDER BY id DESC LIMIT $4
), projected AS (
 SELECT e.id,e.occurred_at AS at,e.actor_id AS "actorId",left(COALESCE(service.name,person.display_name),160) AS actor,
 e.space_id AS "spaceId",left(space.name,160) AS space,
 CASE WHEN e.action ~ '^[a-z][a-z0-9._-]{0,99}$' THEN e.action ELSE 'unknown' END AS action,
 CASE WHEN e.origin IN ('web','cli','console','agent') THEN e.origin ELSE 'unknown' END AS origin,
 CASE WHEN e.outcome IN ('success','denied') THEN e.outcome ELSE 'unknown' END AS outcome,
 CASE WHEN e.object_kind ~ '^[a-z][a-z0-9._-]{0,99}$' THEN e.object_kind END AS "objectKind",
 e.object_id AS "objectId",e.related_id AS "relatedId",CASE WHEN e.role IN ('reader','editor','leader','member') THEN e.role END AS role,
 CASE WHEN e.action='login' OR e.action LIKE 'account.%' OR e.action LIKE 'registration.%' OR e.action LIKE 'settings.%' OR e.action='password_changed' OR left(e.action,5)='totp_' THEN 'security'
 WHEN e.action LIKE 'cli.%' OR e.action LIKE 'service.%' THEN 'integrations'
 WHEN e.action LIKE 'team.%' OR e.action LIKE 'space.%' THEN 'workspace'
 WHEN e.action LIKE 'document.%' OR e.action LIKE 'folder.%' THEN 'documents'
 WHEN e.action LIKE 'task.%' THEN 'tasks'
 WHEN e.action LIKE 'agent.%' THEN 'agents'
 WHEN e.action LIKE 'emoji.%' THEN 'emoji' ELSE 'other' END AS module
 FROM bounded e LEFT JOIN phara_account_profiles person ON person.account_id=e.actor_id
 LEFT JOIN phara_service_accounts service ON service.account_id=e.actor_id
 LEFT JOIN phara_spaces space ON space.id=e.space_id
), matches AS MATERIALIZED (
 SELECT * FROM projected p WHERE ($5::bigint=0 OR p."actorId"=$5) AND ($6::text='' OR strpos(lower(COALESCE(p.actor,'')),lower($6))>0)
 AND ($7::text='' OR p.action=$7) AND ($8::text='' OR p.module=$8) ORDER BY id DESC LIMIT $9::int+1
)
SELECT COALESCE(jsonb_agg(jsonb_strip_nulls(to_jsonb(m)) ORDER BY m.id DESC),'[]'::jsonb),
 (SELECT count(*) FROM candidate)>$4,(SELECT min(id) FROM bounded) FROM matches m`

func (s *Service) readAdminAudit(ctx context.Context, f adminAuditFilter) (adminAuditResult, error) {
	result := adminAuditResult{AsOf: s.now().UTC(), Days: f.days, Limit: auditPageSize, ScanLimit: adminAuditScanLimit, Events: []adminAuditEntry{}}
	if f.export {
		result.Limit = adminAuditExportLimit
	}
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '1800ms'; SET LOCAL lock_timeout = '200ms'"); err != nil {
			return err
		}
		var raw []byte
		var moreRaw bool
		var oldest *int64
		if err := tx.QueryRow(ctx, adminAuditSQL, result.AsOf.Add(-time.Duration(f.days)*24*time.Hour), result.AsOf, f.before, adminAuditScanLimit, f.actorID, f.actorName, f.action, f.module, result.Limit).Scan(&raw, &moreRaw, &oldest); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &result.Events); err != nil {
			return err
		}
		moreMatches := len(result.Events) > result.Limit
		if moreMatches {
			result.Events = result.Events[:result.Limit]
		}
		// When there are further matching rows, resume at last returned ID. When a
		// sparse filter exhausts the bounded window, resume at oldest scanned ID,
		// even if this page returned zero events. Neither duplicates nor omissions.
		result.ScanLimited = moreRaw && !moreMatches
		if f.export {
			result.Truncated = moreRaw || moreMatches
		} else if moreMatches {
			result.NextBefore = result.Events[len(result.Events)-1].ID
		} else if moreRaw && oldest != nil {
			result.NextBefore = *oldest
		}
		if result.NextBefore > overviewMaxSafeInteger {
			return errors.New("audit cursor out of safe range")
		}
		return nil
	})
	return result, err
}
