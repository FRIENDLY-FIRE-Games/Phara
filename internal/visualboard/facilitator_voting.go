package visualboard

import "time"

const MaxVotingChoices = 16
const MaxVotingBallots = MaxParticipants
const VotingLifetime = 30 * time.Minute

type facilitatorVoting struct {
	owner, round, startSeq uint64
	choices                []ID
	ballots                map[int64]ID
	open                   bool
	deadline               time.Time
}
type VotingTally struct {
	Choice ID  `json:"choice"`
	Count  int `json:"count"`
}

// A private projection for this authenticated account. Ballot identities and
// live totals never leave the coordinator. Only a closed round has tallies.
type VotingView struct {
	OwnerParticipant uint64        `json:"ownerParticipant"`
	Round            uint64        `json:"round"`
	Choices          []ID          `json:"choices"`
	Open             bool          `json:"open"`
	OwnChoice        ID            `json:"ownChoice,omitempty"`
	Results          []VotingTally `json:"results,omitempty"`
}

func (c *Collaboration) expireVoting(now time.Time) {
	if r := c.voting; r != nil && (c.members[r.owner] == nil || !now.Before(r.deadline)) {
		c.voting = nil
	}
}
func votingChoices(board Board, objects []Object, choices []ID) ([]ID, error) {
	if len(choices) < 2 || len(choices) > MaxVotingChoices {
		return nil, ErrInvalid
	}
	graph, e := liveGraph(board, objects)
	if e != nil {
		return nil, e
	}
	return checkedIDs(choices, graph, MaxVotingChoices, false)
}
func (c *Collaboration) currentVoting(a CollaborationAdmission, objects []Object) *facilitatorVoting {
	r := c.voting
	if r == nil {
		return nil
	}
	choices, e := votingChoices(a.Board, objects, r.choices)
	if e != nil || !sameIDs(choices, r.choices) {
		c.voting = nil
		return nil
	}
	return r
}
func (r *facilitatorVoting) view(account int64) *VotingView {
	if r == nil {
		return nil
	}
	v := &VotingView{OwnerParticipant: r.owner, Round: r.round, Choices: append([]ID(nil), r.choices...), Open: r.open, OwnChoice: r.ballots[account]}
	if !r.open {
		counts := make(map[ID]int, len(r.choices))
		for _, choice := range r.ballots {
			counts[choice]++
		}
		for _, choice := range r.choices {
			v.Results = append(v.Results, VotingTally{Choice: choice, Count: counts[choice]})
		}
	}
	return v
}
func (c *Collaboration) StartVoting(a CollaborationAdmission, id, seq uint64, choices []ID, objects []Object) (*VotingView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.tick()
	m, e := c.member(a, id, Edit)
	if e != nil {
		return nil, e
	}
	if !validSequence(seq) {
		return nil, ErrInvalid
	}
	ids, e := votingChoices(a.Board, objects, choices)
	if e != nil {
		return nil, e
	}
	old := c.currentVoting(a, objects)
	if seq <= m.votingSeq {
		if old != nil && old.open && old.owner == id && old.startSeq == seq && seq == m.votingSeq && sameIDs(old.choices, ids) {
			return old.view(m.account), nil
		}
		return nil, ErrConflict
	}
	m.votingSeq = seq
	if old != nil && old.open || c.nextVoting >= maxTransientSequence {
		return nil, ErrConflict
	}
	c.nextVoting++
	c.voting = &facilitatorVoting{owner: id, round: c.nextVoting, startSeq: seq, choices: ids, ballots: make(map[int64]ID), open: true, deadline: now.Add(VotingLifetime)}
	return c.voting.view(m.account), nil
}
func (c *Collaboration) CastVote(a CollaborationAdmission, id, seq, round uint64, choice ID, objects []Object) (*VotingView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tick()
	m, e := c.member(a, id, View)
	if e != nil {
		return nil, e
	}
	if !validSequence(seq) || !validSequence(round) || !choice.Valid() {
		return nil, ErrInvalid
	}
	r := c.currentVoting(a, objects)
	if r == nil || r.round != round || !r.open {
		return nil, ErrConflict
	}
	if old := r.ballots[m.account]; old != "" {
		if old == choice && seq >= m.votingSeq {
			m.votingSeq = seq
			return r.view(m.account), nil
		}
		return nil, ErrConflict
	}
	if seq <= m.votingSeq {
		return nil, ErrConflict
	}
	m.votingSeq = seq
	if len(r.ballots) >= MaxVotingBallots {
		return nil, ErrConflict
	}
	found := false
	for _, id := range r.choices {
		if id == choice {
			found = true
			break
		}
	}
	if !found {
		return nil, ErrInvalid
	}
	r.ballots[m.account] = choice
	return r.view(m.account), nil
}
func (c *Collaboration) StopVoting(a CollaborationAdmission, id, seq, round uint64, objects []Object) (*VotingView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tick()
	m, e := c.member(a, id, Edit)
	if e != nil {
		return nil, e
	}
	if !validSequence(seq) || !validSequence(round) {
		return nil, ErrInvalid
	}
	r := c.currentVoting(a, objects)
	if r == nil || r.owner != id || r.round != round {
		return nil, ErrConflict
	}
	if seq < m.votingSeq || seq == m.votingSeq && r.open {
		return nil, ErrConflict
	}
	m.votingSeq = seq
	r.open = false
	return r.view(m.account), nil
}
func (c *Collaboration) VotingSnapshot(a CollaborationAdmission, id uint64, objects []Object) (*VotingView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tick()
	m, e := c.member(a, id, View)
	if e != nil {
		return nil, e
	}
	return c.currentVoting(a, objects).view(m.account), nil
}
