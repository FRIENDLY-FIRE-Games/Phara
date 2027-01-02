package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"
	"phara/internal/calendar"
)

const calendarMaxRangeDays = 62

type calendarRangeItem struct {
	ID         int64  `json:"id"`
	CategoryID int64  `json:"categoryId"`
	Title      string `json:"title"`
	Note       string `json:"note,omitempty"`
	Priority   int    `json:"priority"`
	calendar.Schedule
	Rule       json.RawMessage `json:"rule,omitempty"`
	SeriesID   *int64          `json:"seriesId,omitempty"`
	Occurrence string          `json:"occurrence,omitempty"`
	Completed  bool            `json:"completed"`
	Version    int64           `json:"version"`
	Skips      []string        `json:"skips,omitempty"`
}

type calendarRangeTask struct {
	ID           int64  `json:"id"`
	SpaceID      int64  `json:"spaceId"`
	Code         string `json:"code"`
	Title        string `json:"title"`
	Completed    bool   `json:"completed"`
	Deadline     string `json:"deadline,omitempty"`
	Priority     int    `json:"priority"`
	HasBlock     bool   `json:"hasBlock"`
	HasOpenBlock bool   `json:"hasOpenBlock"`
}

type calendarRangeBlock struct {
	ID     int64 `json:"id"`
	TaskID int64 `json:"taskId"`
	calendar.Schedule
	Completed bool  `json:"completed"`
	Version   int64 `json:"version"`
}

type calendarRangePage struct {
	Items  []calendarRangeItem  `json:"items"`
	Tasks  []calendarRangeTask  `json:"tasks"`
	Blocks []calendarRangeBlock `json:"blocks"`
}

func validCalendarRange(from, to string) bool {
	first, err := calendar.ParseDate(from)
	if err != nil {
		return false
	}
	last, err := calendar.ParseDate(to)
	return err == nil && !last.Before(first) && calendar.DaysBetween(first, last) < calendarMaxRangeDays
}

func (s *Service) listCalendarRange(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if !validCalendarRange(from, to) {
		calendarError(w, calendarInputError("calendar-range"))
		return
	}
	ctx := r.Context()
	page := calendarRangePage{[]calendarRangeItem{}, []calendarRangeTask{}, []calendarRangeBlock{}}
	// One snapshot, so that a concurrent series split is never seen half done.
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		if page.Items, err = loadCalendarRangeItems(ctx, tx, account.ID, from, to); err != nil || s.tasksDisabled {
			return err
		}
		if page.Tasks, err = loadCalendarRangeTasks(ctx, tx, account.ID, from, to); err != nil {
			return err
		}
		page.Blocks, err = loadCalendarRangeBlocks(ctx, tx, account.ID, from, to)
		return err
	})
	if err != nil {
		calendarError(w, err)
		return
	}
	respondCalendar(w, r, account.ID, page)
}

// respondCalendar runs only after the account's current rights have selected the page.
func respondCalendar(w http.ResponseWriter, r *http.Request, accountID int64, page any) {
	raw, err := json.Marshal(page)
	if err != nil {
		internalError(w, err)
		return
	}
	h := sha256.New()
	fmt.Fprintf(h, "phara-calendar-v1\x00%d\x00%s\x00%s\x00", accountID, r.URL.EscapedPath(), r.URL.RawQuery)
	_, _ = h.Write(raw)
	tag := `"phara-calendar-v1-` + hex.EncodeToString(h.Sum(nil)) + `"`
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("ETag", tag)
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(append(raw, '\n'))
}
