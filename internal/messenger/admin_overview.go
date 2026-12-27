package messenger

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const adminOverviewLimit = 50000

// The aggregate contract contains no channel, member, or message identity or
// content. Counts are exact only if the entire relevant table was sampled.
type adminOverviewMetric struct {
	State string `json:"state"`
	Value *int64 `json:"value,omitempty"`
}
type adminOverviewMessages struct {
	State  string `json:"state"`
	Total  *int64 `json:"total,omitempty"`
	Days7  *int64 `json:"days7,omitempty"`
	Days30 *int64 `json:"days30,omitempty"`
	Days90 *int64 `json:"days90,omitempty"`
}
type adminOverviewSnapshot struct {
	AsOf             time.Time             `json:"asOf"`
	RowLimit         int                   `json:"rowLimit"`
	ActiveChannels   adminOverviewMetric   `json:"activeChannels"`
	RetainedMessages adminOverviewMessages `json:"retainedMessages"`
}

func adminOverviewCounts(asOf time.Time, channelRows, active, messageRows, total, d7, d30, d90 int64) adminOverviewSnapshot {
	snapshot := adminOverviewSnapshot{AsOf: asOf, RowLimit: adminOverviewLimit}
	snapshot.ActiveChannels.State = "unavailable"
	snapshot.RetainedMessages.State = "unavailable"
	if channelRows > adminOverviewLimit {
		snapshot.ActiveChannels.State = "limit"
	} else if active >= 0 && active <= channelRows {
		snapshot.ActiveChannels = adminOverviewMetric{State: "exact", Value: &active}
	}
	if messageRows > adminOverviewLimit {
		snapshot.RetainedMessages.State = "limit"
	} else if d7 >= 0 && d7 <= d30 && d30 <= d90 && d90 <= total && total <= messageRows {
		snapshot.RetainedMessages = adminOverviewMessages{State: "exact", Total: &total, Days7: &d7, Days30: &d30, Days90: &d90}
	}
	return snapshot
}

func (s Store) readAdminOverview(ctx context.Context, asOf time.Time) (adminOverviewSnapshot, error) {
	var channelRows, active, messageRows, total, d7, d30, d90 int64
	err := pgx.BeginTxFunc(ctx, s.DB, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '1200ms'; SET LOCAL lock_timeout = '200ms'"); err != nil {
			return err
		}
		if err := s.ready(ctx, tx); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER(WHERE archived_at IS NULL)
            FROM (SELECT archived_at FROM messenger_channels LIMIT $1) AS bounded`, adminOverviewLimit+1).Scan(&channelRows, &active); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER(WHERE kept),
            count(*) FILTER(WHERE kept AND created_at BETWEEN $2 AND $5),
            count(*) FILTER(WHERE kept AND created_at BETWEEN $3 AND $5),
            count(*) FILTER(WHERE kept AND created_at BETWEEN $4 AND $5)
            FROM (SELECT deleted_at IS NULL AS kept,created_at FROM messenger_messages LIMIT $1) AS bounded`,
			adminOverviewLimit+1, asOf.Add(-7*24*time.Hour), asOf.Add(-30*24*time.Hour), asOf.Add(-90*24*time.Hour), asOf).Scan(&messageRows, &total, &d7, &d30, &d90)
	})
	if err != nil {
		return adminOverviewSnapshot{}, err
	}
	return adminOverviewCounts(asOf, channelRows, active, messageRows, total, d7, d30, d90), nil
}

func (s Server) registerAdminOverview(mux *http.ServeMux) {
	// Limit expensive aggregate work to one admitted request per process.
	var mu sync.Mutex
	var next time.Time
	mux.HandleFunc("GET /api/messenger/v1/admin/overview", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 4500*time.Millisecond)
		defer cancel()
		r = r.WithContext(ctx)
		if len(r.Header.Values("X-Phara-Account")) != 1 {
			denied(w)
			return
		}
		cap, ok := s.authorize(w, r)
		if !ok {
			return
		}
		if !cap.Has("platform:admin") {
			response(w, http.StatusForbidden, map[string]string{"error": "admin"})
			return
		}
		if r.URL.RawQuery != "" {
			response(w, http.StatusBadRequest, map[string]string{"error": "overview-query"})
			return
		}
		busy := func() {
			w.Header().Set("Retry-After", "1")
			response(w, http.StatusTooManyRequests, map[string]string{"error": "overview-busy"})
		}
		if !mu.TryLock() {
			busy()
			return
		}
		defer mu.Unlock()
		if time.Now().Before(next) {
			busy()
			return
		}
		next = time.Now().Add(time.Second)
		snapshot, err := s.Store.readAdminOverview(ctx, s.now().UTC())
		if err != nil {
			unavailable(w)
			return
		}
		// Fresh introspection after the read: a previously admitted admin may
		// have lost the exact MFA/session/role while the database was busy.
		current, ok := s.authorize(w, r)
		if !ok {
			return
		}
		if current.Subject != cap.Subject || !current.Has("platform:admin") {
			denied(w)
			return
		}
		response(w, http.StatusOK, snapshot)
	})
}
