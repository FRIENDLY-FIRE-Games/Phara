package visualboard

import (
	"math"
	"testing"
	"time"
)

func TestPresenterScopedCameraSessionReplayExpiry(t *testing.T) {
	c, now, auth, objects := collaborationFixture(t)
	a, b, r := auth(1), auth(2), auth(3)
	r.Viewer.Role = Reader
	p, q, reader := mustJoin(t, c, a), mustJoin(t, c, b), mustJoin(t, c, r)
	initial := PresenterCamera{X: 1, Y: 2, Scale: 1}
	moved := PresenterCamera{X: -20, Y: 40, Scale: .5}
	_, e := c.StartPresenter(r, reader, 1, initial)
	wantErr(t, e, ErrForbidden)
	_, e = c.StartPresenter(a, p, 1, PresenterCamera{Scale: math.NaN()})
	wantErr(t, e, ErrInvalid)
	v, e := c.StartPresenter(a, p, 1, initial)
	wantErr(t, e, nil)
	if v.Camera != initial || v.OwnerParticipant != p {
		t.Fatal(v)
	}
	session := v.Session
	_, e = c.StartPresenter(b, q, 1, initial)
	wantErr(t, e, ErrConflict)
	wantErr(t, c.StopPresenter(b, q, 2, session), ErrConflict)
	wantErr(t, c.UpdatePresence(b, q, PresenceUpdate{Seq: 1, Presenter: &PresenterUpdate{session, moved}}, objects), nil)
	v, e = c.PresenterSnapshot(r, reader)
	wantErr(t, e, nil)
	if v.Camera != initial {
		t.Fatal("foreign camera changed presenter")
	}
	wantErr(t, c.UpdatePresence(a, p, PresenceUpdate{Seq: 1, Presenter: &PresenterUpdate{session, moved}}, objects), nil)
	v, e = c.PresenterSnapshot(r, reader)
	wantErr(t, e, nil)
	if v.Camera != moved {
		t.Fatal("owner camera missing")
	}
	v, e = c.StartPresenter(a, p, 1, initial)
	wantErr(t, e, nil)
	if v.Camera != moved {
		t.Fatal("start replay reset camera")
	}
	wantErr(t, c.UpdatePresence(a, p, PresenceUpdate{Seq: 1, Presenter: &PresenterUpdate{session, initial}}, objects), ErrConflict)
	wantErr(t, c.StopPresenter(a, p, 2, session), nil)
	v, e = c.StartPresenter(a, p, 3, initial)
	wantErr(t, e, nil)
	if v.Session <= session {
		t.Fatal("session reused")
	}
	wantErr(t, c.UpdatePresence(a, p, PresenceUpdate{Seq: 2, Presenter: &PresenterUpdate{session, moved}}, objects), nil)
	v, e = c.PresenterSnapshot(r, reader)
	wantErr(t, e, nil)
	if v.Camera != initial {
		t.Fatal("old presentation update revived")
	}
	wantErr(t, c.StopPresenter(a, p, 2, session), ErrConflict)
	foreign := b
	foreign.Board.Generation++
	_, e = c.PresenterSnapshot(foreign, q)
	wantErr(t, e, ErrForbidden)
	c.recheckConnection(a.Connection, true, false)
	v, e = c.PresenterSnapshot(r, reader)
	wantErr(t, e, nil)
	if v != nil {
		t.Fatal("downgrade retained presenter")
	}
	_, e = c.StartPresenter(b, q, 1, initial)
	wantErr(t, e, ErrConflict)
	_, e = c.StartPresenter(b, q, 3, initial)
	wantErr(t, e, nil)
	c.RevokeSession(b.Session)
	v, e = c.PresenterSnapshot(r, reader)
	wantErr(t, e, nil)
	if v != nil {
		t.Fatal("revoked presenter retained")
	}
	d := auth(4)
	owner := mustJoin(t, c, d)
	_, e = c.StartPresenter(d, owner, 1, initial)
	wantErr(t, e, nil)
	*now = now.Add(20 * time.Second)
	wantErr(t, c.UpdatePresence(r, reader, PresenceUpdate{Seq: 1}, objects), nil)
	*now = now.Add(11 * time.Second)
	v, e = c.PresenterSnapshot(r, reader)
	wantErr(t, e, nil)
	if v != nil {
		t.Fatal("expired presenter retained")
	}
}
