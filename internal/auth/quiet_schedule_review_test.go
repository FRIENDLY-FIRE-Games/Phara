package auth

import (
	"testing"
	"time"
)

func TestNotificationQuietReviewExactDSTAndOvernight(t *testing.T) {
	q := draftQuietSchedule{Enabled: true, Zone: "America/New_York", Start: 60, End: 120}
	for _, v := range []string{"2026-11-01T05:30:00Z", "2026-11-01T06:30:00Z"} {
		n, e := time.Parse(time.RFC3339, v)
		if e != nil {
			t.Fatal(e)
		}
		quiet, e := q.quietAt(n)
		if e != nil || !quiet {
			t.Fatal("repeated DST minute not quiet", e)
		}
	}
	q = draftQuietSchedule{Enabled: true, Zone: "UTC", Start: 23 * 60, End: 7 * 60}
	n := time.Date(2026, 1, 1, 2, 0, 0, 0, time.UTC)
	quiet, e := q.quietAt(n)
	if e != nil || !quiet {
		t.Fatal("overnight quiet", e)
	}
	quiet, e = q.quietAt(n.Add(5 * time.Hour))
	if e != nil || quiet {
		t.Fatal("exclusive boundary", e)
	}
	q.Zone = "invalid/zone"
	if _, e = q.quietAt(n); e == nil {
		t.Fatal("invalid timezone allowed")
	}
}
