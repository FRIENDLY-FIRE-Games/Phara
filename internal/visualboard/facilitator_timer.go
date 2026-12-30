package visualboard

import "time"

const MinFacilitatorSeconds = 10
const MaxFacilitatorSeconds = 1800

type facilitatorTimer struct {
	owner    uint64
	duration int
	deadline time.Time
}

// Only a bounded, current-room projection. No session/client IDs, user text,
// persistent timer or wall-clock authority supplied by the caller.
type FacilitatorTimerView struct {
	OwnerParticipant uint64 `json:"ownerParticipant"`
	DurationSeconds  int    `json:"durationSeconds"`
	RemainingMS      int64  `json:"remainingMs"`
}

func (c *Collaboration) expireTimer(now time.Time) {
	if c.timer != nil && (c.members[c.timer.owner] == nil || !now.Before(c.timer.deadline)) {
		c.timer = nil
	}
}
func (c *Collaboration) timerView(now time.Time) *FacilitatorTimerView {
	c.expireTimer(now)
	if c.timer == nil {
		return nil
	}
	t := c.timer
	ms := t.deadline.Sub(now).Milliseconds()
	if ms < 1 {
		ms = 1
	}
	return &FacilitatorTimerView{OwnerParticipant: t.owner, DurationSeconds: t.duration, RemainingMS: ms}
}
func (c *Collaboration) StartTimer(a CollaborationAdmission, id, seq uint64, seconds int) (*FacilitatorTimerView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.tick()
	m, e := c.member(a, id, Edit)
	if e != nil {
		return nil, e
	}
	if !validSequence(seq) || seconds < MinFacilitatorSeconds || seconds > MaxFacilitatorSeconds {
		return nil, ErrInvalid
	}
	if seq <= m.timerSeq {
		if seq == m.timerSeq && m.timerAction == "start" && m.timerSeconds == seconds && c.timer != nil && c.timer.owner == id {
			return c.timerView(now), nil
		}
		return nil, ErrConflict
	}
	m.timerSeq = seq
	m.timerAction = ""
	if c.timer != nil {
		return nil, ErrConflict
	}
	m.timerAction = "start"
	m.timerSeconds = seconds
	c.timer = &facilitatorTimer{owner: id, duration: seconds, deadline: now.Add(time.Duration(seconds) * time.Second)}
	return c.timerView(now), nil
}
func (c *Collaboration) StopTimer(a CollaborationAdmission, id, seq uint64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tick()
	m, e := c.member(a, id, Edit)
	if e != nil {
		return e
	}
	if !validSequence(seq) {
		return ErrInvalid
	}
	if seq <= m.timerSeq {
		if seq == m.timerSeq && m.timerAction == "stop" {
			return nil
		}
		return ErrConflict
	}
	m.timerSeq = seq
	m.timerAction = ""
	if c.timer == nil || c.timer.owner != id {
		return ErrConflict
	}
	m.timerAction = "stop"
	m.timerSeconds = 0
	c.timer = nil
	return nil
}
func (c *Collaboration) TimerSnapshot(a CollaborationAdmission, id uint64) (*FacilitatorTimerView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.tick()
	if _, e := c.member(a, id, View); e != nil {
		return nil, e
	}
	return c.timerView(now), nil
}
