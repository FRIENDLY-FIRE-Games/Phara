package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"phara/internal/calendar"
)

func TestCalendarBlockSchedule(t *testing.T) {
	start := time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC)
	end := start.Add(30 * time.Minute)
	for _, test := range []struct {
		name     string
		schedule calendar.Schedule
		valid    bool
	}{
		{"one day", calendar.Schedule{StartDate: "2027-01-02", EndDate: "2027-01-02", TimeZone: "UTC"}, true},
		{"several days", calendar.Schedule{StartDate: "2027-01-02", EndDate: "2027-01-03", TimeZone: "UTC"}, false},
		{"time range", calendar.Schedule{StartsAt: &start, EndsAt: &end, TimeZone: "UTC"}, true},
		{"empty", calendar.Schedule{}, false},
	} {
		if got := validCalendarBlock(test.schedule); got != test.valid {
			t.Errorf("%s: %v", test.name, got)
		}
	}
}

func TestCalendarTaskErrors(t *testing.T) {
	for _, test := range []struct {
		err    error
		status int
		code   string
	}{
		{taskInputError("task-title"), http.StatusBadRequest, "task-title"},
		{errTaskNotConfigured, http.StatusConflict, "task-space-not-configured"},
		{errTaskAssignee, http.StatusBadRequest, "task-assignee"},
	} {
		w := httptest.NewRecorder()
		calendarError(w, test.err)
		if w.Code != test.status || !strings.Contains(w.Body.String(), test.code) {
			t.Error(test.code, w.Code, w.Body.String())
		}
	}
}
