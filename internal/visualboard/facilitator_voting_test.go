package visualboard

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestVotingPrivateAccountRoundAndLifecycle(t *testing.T) {
	c, now, auth, objects := collaborationFixture(t)
	host, viewer := auth(1), auth(2)
	viewer.Viewer.Role = Reader
	h, v := mustJoin(t, c, host), mustJoin(t, c, viewer)
	choiceA, choiceB := objects[1].ID, objects[2].ID
	choices := []ID{choiceB, choiceA}
	_, e := c.StartVoting(viewer, v, 1, choices, objects)
	wantErr(t, e, ErrForbidden)
	_, e = c.StartVoting(host, h, 1, []ID{choiceA, choiceA}, objects)
	wantErr(t, e, ErrInvalid)
	_, e = c.StartVoting(host, h, 1, []ID{choiceA, collaborationID(99)}, objects)
	wantErr(t, e, ErrInvalid)
	opened, e := c.StartVoting(host, h, 1, choices, objects)
	wantErr(t, e, nil)
	if !opened.Open || opened.Round != 1 || opened.Results != nil || opened.OwnChoice != "" {
		t.Fatal(opened)
	}
	again, e := c.StartVoting(host, h, 1, choices, objects)
	wantErr(t, e, nil)
	if again.Round != opened.Round {
		t.Fatal("replay")
	}
	_, e = c.CastVote(viewer, h, 1, opened.Round, choiceA, objects)
	wantErr(t, e, ErrForbidden)
	_, e = c.CastVote(viewer, v, 1, opened.Round, choiceA, objects)
	wantErr(t, e, nil)
	_, e = c.CastVote(viewer, v, 1, opened.Round, choiceA, objects)
	wantErr(t, e, nil)
	_, e = c.CastVote(viewer, v, 2, opened.Round, choiceB, objects)
	wantErr(t, e, ErrConflict)
	// A second authenticated tab of the SAME account cannot acquire another ballot.
	second := viewer
	second.ClientID = collaborationID(950)
	second.Connection = collaborationID(951)
	second.Session = collaborationID(952)
	q := mustJoin(t, c, second)
	_, e = c.CastVote(second, q, 1, opened.Round, choiceB, objects)
	wantErr(t, e, ErrConflict)
	private, e := c.VotingSnapshot(second, q, objects)
	wantErr(t, e, nil)
	if private.OwnChoice != choiceA {
		t.Fatal(private)
	}
	observed, e := c.VotingSnapshot(host, h, objects)
	wantErr(t, e, nil)
	encoded, _ := json.Marshal(observed)
	if observed.OwnChoice != "" || observed.Results != nil || strings.Contains(string(encoded), "ownChoice") || strings.Contains(string(encoded), "results") || strings.Contains(string(encoded), "accountId") {
		t.Fatal("ballot leaked", string(encoded))
	}
	_, e = c.StopVoting(viewer, v, 3, opened.Round, objects)
	wantErr(t, e, ErrForbidden)
	foreign := host
	foreign.Board.Generation++
	_, e = c.VotingSnapshot(foreign, h, objects)
	wantErr(t, e, ErrForbidden)
	_, e = c.CastVote(host, h, 2, opened.Round, choiceB, objects)
	wantErr(t, e, nil)
	closed, e := c.StopVoting(host, h, 3, opened.Round, objects)
	wantErr(t, e, nil)
	if closed.Open || len(closed.Results) != 2 || closed.Results[0].Count != 1 || closed.Results[1].Count != 1 {
		t.Fatal(closed)
	}
	closed.Results[0].Count = 99
	fresh, e := c.VotingSnapshot(viewer, v, objects)
	wantErr(t, e, nil)
	if fresh.Results[0].Count != 1 {
		t.Fatal("mutable result")
	}
	_, e = c.CastVote(viewer, v, 4, opened.Round, choiceA, objects)
	wantErr(t, e, ErrConflict)
	next, e := c.StartVoting(host, h, 4, choices, objects)
	wantErr(t, e, nil)
	if next.Round <= opened.Round || next.OwnChoice != "" {
		t.Fatal(next)
	}
	_, e = c.StopVoting(host, h, 5, opened.Round, objects)
	wantErr(t, e, ErrConflict)
	_, e = c.CastVote(viewer, v, 5, next.Round, choiceA, objects)
	wantErr(t, e, nil)
	c.recheckConnection(host.Connection, true, false)
	cleared, e := c.VotingSnapshot(viewer, v, objects)
	wantErr(t, e, nil)
	if cleared != nil {
		t.Fatal("host downgraded")
	}
	next, e = c.StartVoting(host, h, 6, choices, objects)
	wantErr(t, e, nil)
	cleared, e = c.VotingSnapshot(viewer, v, objects[:2])
	wantErr(t, e, nil)
	if cleared != nil {
		t.Fatal("deleted choice survived")
	}
	next, e = c.StartVoting(host, h, 7, choices, objects)
	wantErr(t, e, nil)
	c.RevokeSession(host.Session)
	cleared, e = c.VotingSnapshot(viewer, v, objects)
	wantErr(t, e, nil)
	if cleared != nil {
		t.Fatal("owner revoke survived")
	}
	*now = now.Add(VotingLifetime)
	c.Sweep()
	c.Close()
}

func TestVotingBallotBoundAndLifetime(t *testing.T) {
	c, now, auth, objects := collaborationFixture(t)
	host := auth(1)
	h := mustJoin(t, c, host)
	choices := []ID{objects[1].ID, objects[2].ID}
	opened, e := c.StartVoting(host, h, 1, choices, objects)
	wantErr(t, e, nil)
	for i := 0; i <= MaxVotingBallots; i++ {
		a := auth(10 + i)
		p := mustJoin(t, c, a)
		_, e := c.CastVote(a, p, 1, opened.Round, choices[0], objects)
		if i < MaxVotingBallots {
			wantErr(t, e, nil)
		} else {
			wantErr(t, e, ErrConflict)
		}
		wantErr(t, c.Leave(a, p), nil)
	}
	closed, e := c.StopVoting(host, h, 2, opened.Round, objects)
	wantErr(t, e, nil)
	if closed.Results[0].Count != MaxVotingBallots {
		t.Fatal(closed)
	}
	restarted, e := c.StartVoting(host, h, 3, choices, objects)
	wantErr(t, e, nil)
	if restarted.Round <= opened.Round {
		t.Fatal("round reused")
	}
	start := *now
	for seq := uint64(1); now.Sub(start)+29*time.Second < VotingLifetime; seq++ {
		*now = now.Add(29 * time.Second)
		wantErr(t, c.UpdatePresence(host, h, PresenceUpdate{Seq: seq}, objects), nil)
	}
	*now = start.Add(VotingLifetime)
	v, e := c.VotingSnapshot(host, h, objects)
	wantErr(t, e, nil)
	if v != nil {
		t.Fatal("hard expiry survived")
	}
}
