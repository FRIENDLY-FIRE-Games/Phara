package auth

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	overviewRowLimit       = 50_000
	overviewHistoryLimit   = 10_000
	overviewMaxSafeInteger = 1<<53 - 1
)

// This response intentionally contains only bounded aggregate metadata. The
// independently owned messenger database is never queried by this service.
type overviewMetric struct {
	State string `json:"state"`
	Value *int64 `json:"value,omitempty"`
}
type overviewHistory struct {
	State  string `json:"state"`
	Days7  *int64 `json:"days7,omitempty"`
	Days30 *int64 `json:"days30,omitempty"`
	Days90 *int64 `json:"days90,omitempty"`
}
type adminOverviewSnapshot struct {
	AsOf                              time.Time                 `json:"asOf"`
	RowLimit                          int                       `json:"rowLimit"`
	HistoryLimit                      int                       `json:"historyLimit"`
	Metrics                           map[string]overviewMetric `json:"metrics"`
	RetainedTaskCreations             overviewHistory           `json:"retainedTaskCreations"`
	ActiveAccountActivations          overviewHistory           `json:"activeAccountActivations"`
	RetainedDocumentFirstPublications overviewHistory           `json:"retainedDocumentFirstPublications"`
}

func overviewExact(value int64) overviewMetric {
	if value < 0 || value > overviewMaxSafeInteger {
		return overviewMetric{State: "unavailable"}
	}
	return overviewMetric{State: "exact", Value: &value}
}
func overviewBounded(rows, value int64) overviewMetric {
	if rows > overviewRowLimit {
		return overviewMetric{State: "limit"}
	}
	return overviewExact(value)
}
func overviewHistoryResult(total, known, days7, days30, days90 int64) overviewHistory {
	if total > overviewHistoryLimit {
		return overviewHistory{State: "limit"}
	}
	if total != known || days7 < 0 || days7 > days30 || days30 > days90 || days90 > total {
		return overviewHistory{State: "unavailable"}
	}
	return overviewHistory{State: "exact", Days7: &days7, Days30: &days30, Days90: &days90}
}

func (s *Service) adminOverview(w http.ResponseWriter, r *http.Request) {
	// Unlike legacy endpoints, an exact current-account binding is mandatory.
	// querySession also checks the single cookie and verifies this header.
	headers := r.Header.Values("X-Phara-Account")
	if len(headers) != 1 {
		invalidCredentials(w)
		return
	}
	bound, err := strconv.ParseInt(headers[0], 10, 64)
	if err != nil || bound <= 0 || strconv.FormatInt(bound, 10) != headers[0] {
		invalidCredentials(w)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 3500*time.Millisecond)
	defer cancel()
	r = r.WithContext(ctx)
	account, ok := s.requireAdminAccount(w, r)
	if !ok {
		return
	}
	if r.URL.RawQuery != "" {
		respond(w, http.StatusBadRequest, map[string]string{"error": "overview-query"})
		return
	}
	// Only one snapshot in flight per server process, with a short cooldown.
	// Auth is checked first so unauthorised callers cannot occupy this slot.
	if !s.overviewMu.TryLock() {
		w.Header().Set("Retry-After", "1")
		limited(w)
		return
	}
	defer s.overviewMu.Unlock()
	if time.Now().Before(s.overviewNext) {
		w.Header().Set("Retry-After", "1")
		limited(w)
		return
	}
	s.overviewNext = time.Now().Add(time.Second)

	snapshot, err := s.readAdminOverview(ctx)
	if err != nil {
		respond(w, http.StatusServiceUnavailable, map[string]string{"error": "overview-unavailable"})
		return
	}
	// Do not return old admin data after session/role revocation during a query.
	// A second read outside the repeatable snapshot observes committed revocation.
	current, ok := s.requireAdminAccount(w, r)
	if !ok {
		return
	}
	if current.ID != account.ID {
		invalidCredentials(w)
		return
	}
	respond(w, http.StatusOK, snapshot)
}

func (s *Service) readAdminOverview(ctx context.Context) (adminOverviewSnapshot, error) {
	result := adminOverviewSnapshot{AsOf: s.now().UTC(), RowLimit: overviewRowLimit, HistoryLimit: overviewHistoryLimit, Metrics: make(map[string]overviewMetric, 5), RetainedTaskCreations: overviewHistory{State: "unavailable"}, ActiveAccountActivations: overviewHistory{State: "unavailable"}, RetainedDocumentFirstPublications: overviewHistory{State: "unavailable"}}
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '1200ms'"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '200ms'"); err != nil {
			return err
		}
		const scanLimit = overviewRowLimit + 1
		var accountRows, accounts, active, tasks, documents, attachments int64
		var accountKnown, account7, account30, account90 int64
		var attachmentBytes string
		asOf, since7, since30, since90 := result.AsOf, result.AsOf.Add(-7*24*time.Hour), result.AsOf.Add(-30*24*time.Hour), result.AsOf.Add(-90*24*time.Hour)
		// These are currently activated human accounts, not users online or a
		// historical activation event log. Deactivated accounts are excluded.
		if err := tx.QueryRow(ctx, `WITH sampled AS MATERIALIZED (
            SELECT id, activated_at FROM phara_accounts LIMIT $1
        )
        SELECT count(*),count(*) FILTER(WHERE sa.present IS NULL),
            count(*) FILTER(WHERE sa.present IS NULL AND sampled.activated_at IS NOT NULL),
            count(*) FILTER(WHERE sa.present IS NULL AND sampled.activated_at <= $2),
            count(*) FILTER(WHERE sa.present IS NULL AND sampled.activated_at BETWEEN $3 AND $2),
            count(*) FILTER(WHERE sa.present IS NULL AND sampled.activated_at BETWEEN $4 AND $2),
            count(*) FILTER(WHERE sa.present IS NULL AND sampled.activated_at BETWEEN $5 AND $2)
        FROM sampled LEFT JOIN LATERAL (
            SELECT true AS present FROM phara_service_accounts WHERE account_id=sampled.id LIMIT 1
        ) sa ON true`, scanLimit, asOf, since7, since30, since90).Scan(&accountRows, &accounts, &active, &accountKnown, &account7, &account30, &account90); err != nil {
			return err
		}
		result.Metrics["accounts"] = overviewBounded(accountRows, accounts)
		result.Metrics["activeAccounts"] = overviewBounded(accountRows, active)
		if accountRows > overviewHistoryLimit {
			result.ActiveAccountActivations = overviewHistory{State: "limit"}
		} else {
			result.ActiveAccountActivations = overviewHistoryResult(active, accountKnown, account7, account30, account90)
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM (SELECT 1 FROM phara_tasks LIMIT $1) AS bounded`, scanLimit).Scan(&tasks); err != nil {
			return err
		}
		result.Metrics["tasks"] = overviewBounded(tasks, tasks)
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM (SELECT 1 FROM phara_documents LIMIT $1) AS bounded`, scanLimit).Scan(&documents); err != nil {
			return err
		}
		result.Metrics["documents"] = overviewBounded(documents, documents)
		// Mirror the existing backup inventory semantics with a cap before checking references. It includes referenced task files once and document
		// images. This is logical metadata bytes, not real filesystem/DB disk usage.
		if err := tx.QueryRow(ctx, `WITH sampled AS MATERIALIZED (
            SELECT size,id,true AS image FROM phara_document_images
            UNION ALL
            SELECT size,id,false AS image FROM phara_task_attachment_files
            LIMIT $1
        )
        SELECT count(*),COALESCE(sum(size) FILTER(WHERE sampled.image OR linked.present),0)::text
        FROM sampled LEFT JOIN LATERAL (
            SELECT true AS present FROM phara_task_attachments
            WHERE NOT sampled.image AND file_id=sampled.id LIMIT 1
        ) linked ON true`, scanLimit).Scan(&attachments, &attachmentBytes); err != nil {
			return err
		}
		if attachments > overviewRowLimit {
			result.Metrics["attachmentBytes"] = overviewMetric{State: "limit"}
		} else if size, err := strconv.ParseInt(attachmentBytes, 10, 64); err == nil {
			result.Metrics["attachmentBytes"] = overviewExact(size)
		} else {
			result.Metrics["attachmentBytes"] = overviewMetric{State: "unavailable"}
		}

		// Indexed version-1 timestamps are retained metadata. A document has
		// no creation timestamp: count its first publication only, exclude
		// unpublished drafts, and reject incomplete/future timestamp sets.
		// Each history query is independently bounded and uses a savepoint.
		if tasks > overviewHistoryLimit {
			result.RetainedTaskCreations = overviewHistory{State: "limit"}
		} else {
			history, err := readOverviewHistory(ctx, tx, `SELECT count(*),count(v.created_at) FILTER(WHERE v.created_at <= $1),
    count(*) FILTER(WHERE v.created_at BETWEEN $2 AND $1),
    count(*) FILTER(WHERE v.created_at BETWEEN $3 AND $1),
    count(*) FILTER(WHERE v.created_at BETWEEN $4 AND $1)
    FROM (SELECT id FROM phara_tasks LIMIT $5) t
    LEFT JOIN LATERAL (SELECT created_at FROM phara_task_versions WHERE task_id=t.id AND version=1 LIMIT 1) v ON true`,
				asOf, since7, since30, since90, overviewHistoryLimit+1)
			if err != nil {
				return err
			}
			result.RetainedTaskCreations = history
		}
		if documents > overviewHistoryLimit {
			result.RetainedDocumentFirstPublications = overviewHistory{State: "limit"}
		} else {
			history, err := readOverviewHistory(ctx, tx, `SELECT count(*),count(v.published_at) FILTER(WHERE v.published_at <= $1),
    count(*) FILTER(WHERE v.published_at BETWEEN $2 AND $1),
    count(*) FILTER(WHERE v.published_at BETWEEN $3 AND $1),
    count(*) FILTER(WHERE v.published_at BETWEEN $4 AND $1)
    FROM (SELECT id FROM phara_documents WHERE version>0 LIMIT $5) d
    LEFT JOIN LATERAL (SELECT published_at FROM phara_document_versions WHERE document_id=d.id AND version=1 LIMIT 1) v ON true`,
				asOf, since7, since30, since90, overviewHistoryLimit+1)
			if err != nil {
				return err
			}
			result.RetainedDocumentFirstPublications = history
		}
		return nil
	})
	return result, err
}

// A history timeout isn't a fabricated zero or a reason to discard the
// already proven counters if the savepoint can be safely rolled back.
func readOverviewHistory(ctx context.Context, tx pgx.Tx, query string, args ...any) (overviewHistory, error) {
	nested, err := tx.Begin(ctx)
	if err != nil {
		return overviewHistory{}, err
	}
	var total, known, days7, days30, days90 int64
	if err = nested.QueryRow(ctx, query, args...).Scan(&total, &known, &days7, &days30, &days90); err != nil {
		if rollbackErr := nested.Rollback(ctx); rollbackErr != nil {
			return overviewHistory{}, rollbackErr
		}
		return overviewHistory{State: "unavailable"}, nil
	}
	if err = nested.Commit(ctx); err != nil {
		return overviewHistory{}, err
	}
	return overviewHistoryResult(total, known, days7, days30, days90), nil
}
