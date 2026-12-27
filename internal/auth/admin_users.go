package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"
)

const adminUsersPageSize = 50
const adminUsersScanLimit = 10000

var errAdminUsersQuery = errors.New("invalid user directory filters")

type adminUsersFilter struct {
	before, id          int64
	query, status, role string
}
type adminUserEntry struct {
	ID          int64      `json:"id"`
	Email       *string    `json:"email,omitempty"`
	DisplayName *string    `json:"displayName,omitempty"`
	Handle      *string    `json:"handle,omitempty"`
	Role        string     `json:"role"`
	Status      string     `json:"status"`
	ActivatedAt *time.Time `json:"activatedAt,omitempty"`
}
type adminUsersPage struct {
	Users       []adminUserEntry `json:"users"`
	AsOf        time.Time        `json:"asOf"`
	Limit       int              `json:"limit"`
	ScanLimit   int              `json:"scanLimit"`
	NextBefore  int64            `json:"nextBefore,omitempty"`
	ScanLimited bool             `json:"scanLimited"`
}

func parseAdminUsersFilter(raw string) (adminUsersFilter, error) {
	var f adminUsersFilter
	if len(raw) > 2048 {
		return f, errAdminUsersQuery
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return f, errAdminUsersQuery
	}
	for key, v := range values {
		if len(v) != 1 || v[0] == "" {
			return f, errAdminUsersQuery
		}
		value := v[0]
		switch key {
		case "before":
			n, ok := auditPositiveID(value)
			if !ok {
				return f, errAdminUsersQuery
			}
			f.before = n
		case "id":
			n, ok := auditPositiveID(value)
			if !ok {
				return f, errAdminUsersQuery
			}
			f.id = n
		case "q":
			if !utf8.ValidString(value) || utf8.RuneCountInString(value) > 254 {
				return f, errAdminUsersQuery
			}
			for _, r := range value {
				if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
					return f, errAdminUsersQuery
				}
			}
			f.query = norm.NFC.String(strings.TrimSpace(value))
			if f.query == "" {
				return f, errAdminUsersQuery
			}
		case "status":
			switch value {
			case "active", "invited", "inactive":
				f.status = value
			default:
				return f, errAdminUsersQuery
			}
		case "role":
			switch value {
			case "admin", "member":
				f.role = value
			default:
				return f, errAdminUsersQuery
			}
		default:
			return f, errAdminUsersQuery
		}
	}
	if f.id != 0 && f.query != "" {
		return f, errAdminUsersQuery
	}
	return f, nil
}

// Read-only human account directory. It does not expose credentials, MFA data,
// recovery tokens, session metadata or mutation routes. Existing server-admin
// session authorization is reused with mandatory exact account binding.
func (s *Service) adminUsers(w http.ResponseWriter, r *http.Request) {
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
	filters, err := parseAdminUsersFilter(r.URL.RawQuery)
	if err != nil {
		respond(w, http.StatusBadRequest, map[string]string{"error": "users-query"})
		return
	}
	if !s.adminUsersLimiter.allow(account.ID, s.now()) || !s.adminUsersMu.TryLock() {
		w.Header().Set("Retry-After", "1")
		limited(w)
		return
	}
	defer s.adminUsersMu.Unlock()
	page, err := s.readAdminUsers(ctx, filters)
	if err != nil {
		respond(w, http.StatusServiceUnavailable, map[string]string{"error": "users-unavailable"})
		return
	}
	current, ok := s.requireAdminAccount(w, r)
	if !ok {
		return
	}
	if current.ID != account.ID {
		invalidCredentials(w)
		return
	}
	respond(w, http.StatusOK, page)
}

// Current valid activation-link state is metadata only; no hash is selected.
// A missing/expired link and null activated_at cannot distinguish a pending
// old invitation from a deactivated account. Report both as inactive, not as
// a guessed lifecycle state. Separate human/service account directories.
const adminUsersSQL = `WITH eligible AS (
 SELECT a.id,CASE WHEN char_length(a.email) BETWEEN 1 AND 254 THEN a.email END AS email,a.activated_at,
 CASE WHEN a.is_first_admin THEN 'admin' ELSE 'member' END AS role,
 CASE WHEN a.activated_at IS NOT NULL THEN 'active'
      WHEN a.activation_hash IS NOT NULL AND COALESCE(a.activation_expires_at>$1,false) THEN 'invited' ELSE 'inactive' END AS status
 FROM phara_accounts a WHERE ($2::bigint=0 OR a.id<$2) AND ($4::bigint=0 OR a.id=$4) AND NOT EXISTS (SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id)
), candidate AS MATERIALIZED (
 SELECT * FROM eligible WHERE ($6::text='' OR status=$6) AND ($7::text='' OR role=$7) ORDER BY id DESC LIMIT $3::int+1
), bounded AS MATERIALIZED (SELECT * FROM candidate ORDER BY id DESC LIMIT $3), projected AS (
 SELECT a.id,a.email,left(p.display_name,80) AS "displayName",left(p.handle,32) AS handle,a.role,a.status,a.activated_at AS "activatedAt"
 FROM bounded a LEFT JOIN phara_account_profiles p ON p.account_id=a.id
), matches AS MATERIALIZED (
 SELECT * FROM projected p WHERE ($5::text='' OR strpos(lower(COALESCE(p.email,'')),lower($5))>0
 OR strpos(lower(COALESCE(p."displayName",'')),lower($5))>0 OR strpos(lower(COALESCE(p.handle,'')),lower(CASE WHEN left($5,1)='@' AND char_length($5)>1 THEN substring($5 from 2) ELSE $5 END))>0)
 ORDER BY id DESC LIMIT $8::int+1
)
SELECT COALESCE(jsonb_agg(jsonb_strip_nulls(to_jsonb(m)) ORDER BY m.id DESC),'[]'::jsonb),
 (SELECT count(*) FROM candidate)>$3,(SELECT min(id) FROM bounded) FROM matches m`

func (s *Service) readAdminUsers(ctx context.Context, f adminUsersFilter) (adminUsersPage, error) {
	page := adminUsersPage{Users: []adminUserEntry{}, AsOf: s.now().UTC(), Limit: adminUsersPageSize, ScanLimit: adminUsersScanLimit}
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '1800ms'; SET LOCAL lock_timeout = '200ms'"); err != nil {
			return err
		}
		var raw []byte
		var moreRaw bool
		var oldest *int64
		if err := tx.QueryRow(ctx, adminUsersSQL, page.AsOf, f.before, adminUsersScanLimit, f.id, f.query, f.status, f.role, adminUsersPageSize).Scan(&raw, &moreRaw, &oldest); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &page.Users); err != nil {
			return err
		}
		moreMatches := len(page.Users) > page.Limit
		if moreMatches {
			page.Users = page.Users[:page.Limit]
		}
		page.ScanLimited = moreRaw && !moreMatches
		if moreMatches {
			page.NextBefore = page.Users[len(page.Users)-1].ID
		} else if moreRaw && oldest != nil {
			page.NextBefore = *oldest
		}
		if page.NextBefore > overviewMaxSafeInteger {
			return errors.New("user directory cursor out of safe range")
		}
		return nil
	})
	return page, err
}
