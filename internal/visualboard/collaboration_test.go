package visualboard

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"
)

func collaborationID(n int) ID { return ID(fmt.Sprintf("10000000-0000-4000-8000-%012x", n)) }
func collaborationFixture(t *testing.T) (*Collaboration, *time.Time, func(int) CollaborationAdmission, []Object) {
	t.Helper()
	board := Board{ID: collaborationID(1), SpaceID: 9, Schema: 1, Generation: 1, Revision: 3}
	now := time.Unix(1000, 0)
	c, e := NewCollaboration(board, func() time.Time { return now })
	if e != nil {
		t.Fatal(e)
	}
	admission := func(n int) CollaborationAdmission {
		return CollaborationAdmission{Board: board, Viewer: Viewer{AccountID: int64(n), SpaceID: 9, Active: true, Human: true, Role: Editor}, Policy: Policy{Enabled: true, Allowed: View | Comment | Edit}, Session: collaborationID(n + 100), Connection: collaborationID(n + 200), ClientID: collaborationID(n + 300)}
	}
	objects := []Object{{ID: collaborationID(2), BoardID: board.ID, Kind: Frame, Revision: 1, Geometry: Geometry{Width: 100, Height: 100}}, {ID: collaborationID(3), ParentID: collaborationID(2), BoardID: board.ID, Kind: Sticky, Revision: 2, Geometry: Geometry{Width: 20, Height: 20}}, {ID: collaborationID(4), ParentID: collaborationID(2), BoardID: board.ID, Kind: Shape, Revision: 3, Geometry: Geometry{X: 40, Width: 20, Height: 20}}}
	return c, &now, admission, objects
}
func mustJoin(t *testing.T, c *Collaboration, a CollaborationAdmission) uint64 {
	t.Helper()
	id, e := c.Join(a)
	if e != nil {
		t.Fatal(e)
	}
	return id
}
func mustAcquire(t *testing.T, c *Collaboration, a CollaborationAdmission, id, seq uint64, targets []ID, objects []Object) TransformGrant {
	t.Helper()
	g, e := c.Acquire(a, id, seq, targets, objects)
	if e != nil {
		t.Fatal(e)
	}
	return g
}
func TestCollaborationContentionExpiryFence(t *testing.T) {
	c, now, auth, objects := collaborationFixture(t)
	a, b := auth(1), auth(2)
	p, q := mustJoin(t, c, a), mustJoin(t, c, b)
	parent, child, sibling := objects[0].ID, objects[1].ID, objects[2].ID
	g := mustAcquire(t, c, a, p, 1, []ID{child}, objects)
	replay := mustAcquire(t, c, a, p, 1, []ID{child}, objects)
	if replay.Fence != g.Fence || replay.ExpiresAt != g.ExpiresAt {
		t.Fatal("replay extended lease")
	}
	if _, e := c.Acquire(a, p, 2, []ID{child}, objects); !errors.Is(e, ErrConflict) {
		t.Fatal("second acquire accepted")
	}
	if _, e := c.Acquire(a, p, 2, []ID{child}, objects); !errors.Is(e, ErrConflict) {
		t.Fatal("failed acquire replay accepted")
	}
	if _, e := c.Acquire(b, q, 1, []ID{parent}, objects); !errors.Is(e, ErrConflict) {
		t.Fatal("ancestor lease must conflict")
	}
	h := mustAcquire(t, c, b, q, 2, []ID{sibling}, objects)
	if h.Fence <= g.Fence {
		t.Fatal("non-monotonic fence")
	}
	op := OperationIdentity{Protocol: 1, BoardID: a.Board.ID, Generation: 1, BaseSeq: 3, ClientID: a.ClientID, OpID: collaborationID(80)}
	versions := []TargetVersion{{child, 2}}
	if e := c.CheckTransform(a, p, g.Fence, op, versions, objects); e != nil {
		t.Fatal(e)
	}
	wrong := op
	wrong.ClientID = b.ClientID
	if e := c.CheckTransform(a, p, g.Fence, wrong, versions, objects); !errors.Is(e, ErrInvalid) {
		t.Fatal("client identity mismatch")
	}
	if e := c.CheckTransform(a, p, g.Fence, op, []TargetVersion{{child, 1}}, objects); !errors.Is(e, ErrConflict) {
		t.Fatal("stale object version")
	}
	*now = now.Add(time.Second)
	renewed, e := c.Renew(a, p, 3, g.Fence, objects)
	if e != nil || !renewed.ExpiresAt.After(g.ExpiresAt) {
		t.Fatal("renew", e)
	}
	*now = now.Add(time.Second)
	duplicate, e := c.Renew(a, p, 3, g.Fence, objects)
	if e != nil || duplicate.ExpiresAt != renewed.ExpiresAt {
		t.Fatal("renew replay extended lease")
	}
	*now = renewed.ExpiresAt
	if e := c.CheckTransform(a, p, g.Fence, op, versions, objects); !errors.Is(e, ErrConflict) {
		t.Fatal("expired fence accepted")
	}
	if _, e := c.Acquire(b, q, 1, []ID{parent}, objects); !errors.Is(e, ErrConflict) {
		t.Fatal("replay of failed acquire became live")
	}
	newer := mustAcquire(t, c, b, q, 3, []ID{parent}, objects)
	if newer.Fence <= h.Fence {
		t.Fatal("fence reuse")
	}
	if e := c.Release(b, q, 4, newer.Fence); e != nil {
		t.Fatal(e)
	}
	if e := c.Release(b, q, 4, newer.Fence); e != nil {
		t.Fatal("release retry", e)
	}
	if _, e := c.Acquire(b, q, 3, []ID{parent}, objects); !errors.Is(e, ErrConflict) {
		t.Fatal("released claim resurrected")
	}
}
func TestCollaborationScopePresenceAndRevocation(t *testing.T) {
	c, now, auth, objects := collaborationFixture(t)
	a, b := auth(1), auth(2)
	p, q := mustJoin(t, c, a), mustJoin(t, c, b)
	if mustJoin(t, c, a) != p {
		t.Fatal("duplicate active join allocated participant")
	}
	other := a
	other.Connection = collaborationID(999)
	if _, e := c.Snapshot(other, p, objects); !errors.Is(e, ErrForbidden) {
		t.Fatal("same-session tab impersonation")
	}
	other = a
	other.Board.Generation++
	if _, e := c.Snapshot(other, p, objects); !errors.Is(e, ErrForbidden) {
		t.Fatal("cross generation")
	}
	other = a
	other.Board.SpaceID++
	if _, e := c.Snapshot(other, p, objects); !errors.Is(e, ErrForbidden) {
		t.Fatal("cross space")
	}
	pos := Point{X: 5, Y: 8}
	u := PresenceUpdate{Seq: 1, Cursor: &pos, Selected: []ID{objects[1].ID}}
	if e := c.UpdatePresence(a, p, u, objects); e != nil {
		t.Fatal(e)
	}
	data, e := c.Snapshot(b, q, objects)
	if e != nil || len(data) != 2 || data[0].Cursor.X != 5 {
		t.Fatal(data, e)
	}
	data[0].Cursor.X = 777
	data[0].Selected[0] = collaborationID(999)
	body, _ := json.Marshal(data)
	if strings.Contains(string(body), string(a.Session)) || strings.Contains(string(body), string(a.Connection)) || strings.Contains(string(body), string(a.ClientID)) {
		t.Fatal("private admission disclosed")
	}
	data, e = c.Snapshot(b, q, objects)
	if e != nil || data[0].Cursor.X != 5 || data[0].Selected[0] != objects[1].ID {
		t.Fatal("mutable snapshot")
	}
	invalid := u
	invalid.Seq = 2
	invalid.Cursor = &Point{X: math.Inf(1)}
	if e := c.UpdatePresence(a, p, invalid, objects); !errors.Is(e, ErrInvalid) {
		t.Fatal("nonfinite cursor")
	}
	if e := c.UpdatePresence(b, p, u, objects); !errors.Is(e, ErrForbidden) {
		t.Fatal("foreign participant")
	}
	g := mustAcquire(t, c, a, p, 1, []ID{objects[1].ID}, objects)
	reader := a
	reader.Viewer.Role = Reader
	if _, e := c.Renew(reader, p, 2, g.Fence, objects); !errors.Is(e, ErrForbidden) {
		t.Fatal("reader renewed")
	}
	h := mustAcquire(t, c, b, q, 1, []ID{objects[0].ID}, objects)
	c.RevokeSession(b.Session)
	if e := c.Release(b, q, 2, h.Fence); !errors.Is(e, ErrForbidden) {
		t.Fatal("revoked session")
	}
	_ = mustAcquire(t, c, a, p, 2, []ID{objects[0].ID}, objects)
	c.RevokeAccount(a.Viewer.AccountID)
	if _, e := c.Snapshot(a, p, objects); !errors.Is(e, ErrForbidden) {
		t.Fatal("revoked account")
	}
	fresh := auth(3)
	r := mustJoin(t, c, fresh)
	*now = now.Add(time.Second)
	if e := c.UpdatePresence(fresh, r, u, objects); e != nil {
		t.Fatal(e)
	}
	*now = now.Add(time.Second)
	if e := c.UpdatePresence(fresh, r, u, objects); e != nil {
		t.Fatal(e)
	}
	*now = now.Add(PresenceTTL - time.Second)
	if _, e := c.Snapshot(fresh, r, objects); !errors.Is(e, ErrForbidden) {
		t.Fatal("duplicate presence extended expiry")
	}
	service := auth(4)
	service.Viewer.Human = false
	service.Viewer.ServiceScope = View | Edit
	if _, e := c.Join(service); !errors.Is(e, ErrForbidden) {
		t.Fatal("service presence allowed")
	}
}
func TestCollaborationThirtyConcurrentParticipants(t *testing.T) {
	c, _, auth, objects := collaborationFixture(t)
	// Same 10k live-entity bound used by the board model; synthetic domain
	// exercise, not a realtime transport or production latency benchmark.
	for i := len(objects); i < MaxObjects; i++ {
		objects = append(objects, Object{ID: collaborationID(1000 + i), BoardID: objects[0].BoardID, Kind: Shape, Revision: 1, Geometry: Geometry{X: float64(i), Width: 20, Height: 20}})
	}
	var wg sync.WaitGroup
	ids := make([]uint64, MaxParticipants)
	errs := make([]error, MaxParticipants)
	grants := make([]TransformGrant, MaxParticipants)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			a := auth(i + 1)
			ids[i], errs[i] = c.Join(a)
			if errs[i] == nil {
				errs[i] = c.UpdatePresence(a, ids[i], PresenceUpdate{Seq: 1, Cursor: &Point{X: float64(i), Y: 0}}, objects)
			}
		}(i)
	}
	wg.Wait()
	for _, e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	if _, e := c.Join(auth(99)); !errors.Is(e, ErrConflict) {
		t.Fatal("participant cap")
	}
	snap, e := c.Snapshot(auth(1), ids[0], objects)
	if e != nil || len(snap) != MaxParticipants {
		t.Fatal(len(snap), e)
	}
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			grants[i], errs[i] = c.Acquire(auth(i+1), ids[i], 1, []ID{objects[0].ID}, objects)
		}(i)
	}
	wg.Wait()
	count := 0
	for i, e := range errs {
		if e == nil {
			count++
			if grants[i].Fence == 0 {
				t.Fatal("missing fence")
			}
		} else if !errors.Is(e, ErrConflict) {
			t.Fatal(e)
		}
	}
	if count != 1 {
		t.Fatal("contention winners", count)
	}
}

func TestCollaborationDisconnectAndClose(t *testing.T) {
	c, now, auth, objects := collaborationFixture(t)
	a := auth(1)
	p := mustJoin(t, c, a)
	_ = mustAcquire(t, c, a, p, 1, []ID{objects[0].ID}, objects)
	c.Disconnect(a.Connection)
	if _, e := c.Snapshot(a, p, objects); !errors.Is(e, ErrForbidden) {
		t.Fatal("closed connection retained")
	}
	b := auth(2)
	q := mustJoin(t, c, b)
	_ = mustAcquire(t, c, b, q, 1, []ID{objects[1].ID}, objects)
	*now = now.Add(PresenceTTL)
	c.Sweep()
	if len(c.members) != 0 {
		t.Fatal("sweep failed")
	}
	c.Close()
	if _, e := c.Join(auth(3)); !errors.Is(e, ErrForbidden) {
		t.Fatal("closed generation reusable")
	}
}
