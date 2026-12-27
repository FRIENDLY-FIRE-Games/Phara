package visualboard

import (
	"testing"
	"time"
)

func TestFacilitatorTimerScopedOwnerExpiryReplay(t *testing.T) {
	c, now, auth, _ := collaborationFixture(t)
	a, b, reader := auth(1), auth(2), auth(3)
	reader.Viewer.Role = Reader
	p, q, r := mustJoin(t, c, a), mustJoin(t, c, b), mustJoin(t, c, reader)
	_, e := c.StartTimer(reader, r, 1, 60)
	wantErr(t, e, ErrForbidden)
	_, e = c.StartTimer(a, p, 1, 9)
	wantErr(t, e, ErrInvalid)
	_, e = c.StartTimer(a, p, 1, 1801)
	wantErr(t, e, ErrInvalid)
	first, e := c.StartTimer(a, p, 1, 10)
	wantErr(t, e, nil)
	if first.RemainingMS != 10000 || first.OwnerParticipant != p {
		t.Fatal(first)
	}
	*now = now.Add(time.Second)
	repeat, e := c.StartTimer(a, p, 1, 10)
	wantErr(t, e, nil)
	if repeat.RemainingMS != 9000 {
		t.Fatal("replay extended", repeat)
	}
	_, e = c.StartTimer(b, q, 1, 60)
	wantErr(t, e, ErrConflict)
	wantErr(t, c.StopTimer(b, q, 2), ErrConflict)
	view, e := c.TimerSnapshot(reader, r)
	wantErr(t, e, nil)
	if view == nil || view.OwnerParticipant != p {
		t.Fatal("reader timer missing")
	}
	foreign := b
	foreign.Board.Generation++
	_, e = c.TimerSnapshot(foreign, q)
	wantErr(t, e, ErrForbidden)
	_, e = c.StartTimer(b, p, 3, 60)
	wantErr(t, e, ErrForbidden)
	*now = now.Add(10 * time.Second)
	view, e = c.TimerSnapshot(reader, r)
	wantErr(t, e, nil)
	if view != nil {
		t.Fatal("expired")
	}
	_, e = c.StartTimer(a, p, 1, 10)
	wantErr(t, e, ErrConflict)
	_, e = c.StartTimer(b, q, 1, 60)
	wantErr(t, e, ErrConflict)
	_, e = c.StartTimer(b, q, 3, 60)
	wantErr(t, e, nil)
	wantErr(t, c.StopTimer(b, q, 4), nil)
	wantErr(t, c.StopTimer(b, q, 4), nil)
	_, e = c.StartTimer(a, p, 2, 60)
	wantErr(t, e, nil)
	wantErr(t, c.StopTimer(b, q, 4), nil)
	view, e = c.TimerSnapshot(reader, r)
	wantErr(t, e, nil)
	if view == nil || view.OwnerParticipant != p {
		t.Fatal("old stop removed new timer")
	}
	c.recheckConnection(a.Connection, true, false)
	view, e = c.TimerSnapshot(reader, r)
	wantErr(t, e, nil)
	if view != nil {
		t.Fatal("downgraded owner timer lingered")
	}
	_, e = c.StartTimer(b, q, 5, 60)
	wantErr(t, e, nil)
	c.RevokeSession(b.Session)
	view, e = c.TimerSnapshot(reader, r)
	wantErr(t, e, nil)
	if view != nil {
		t.Fatal("revoked owner timer lingered")
	}
}
