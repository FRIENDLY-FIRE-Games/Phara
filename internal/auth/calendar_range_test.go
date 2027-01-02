package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCalendarRange(t *testing.T) {
	for _, test := range []struct {
		from, to string
		valid    bool
	}{
		{"2027-01-01", "2027-01-01", true},
		{"2027-01-01", "2027-03-03", true},
		{"2027-01-01", "2027-03-04", false},
		{"2027-01-02", "2027-01-01", false},
		{"", "2027-01-01", false},
	} {
		if got := validCalendarRange(test.from, test.to); got != test.valid {
			t.Error(test.from, test.to, got)
		}
	}
}

func TestCalendarConditionalResponse(t *testing.T) {
	get := func(accountID int64, tag, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/calendar/range?from=2027-01-01&to=2027-01-07", nil)
		if tag != "" {
			r.Header.Set("If-None-Match", tag)
		}
		w := httptest.NewRecorder()
		respondCalendar(w, r, accountID, body)
		return w
	}
	first := get(1, "", "a")
	tag := first.Header().Get("ETag")
	if first.Code != http.StatusOK || tag == "" || first.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(first.Code, first.Header())
	}
	if again := get(1, tag, "a"); again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Fatal(again.Code, again.Body.String())
	}
	if get(1, tag, "b").Code != http.StatusOK || get(2, tag, "a").Code != http.StatusOK {
		t.Fatal("stale or foreign tag accepted")
	}
}
