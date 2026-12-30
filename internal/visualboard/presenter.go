package visualboard

// Camera contains only bounded board coordinates, never viewport pixels,
// object IDs, content, identity or browser/device information.
type PresenterCamera struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Scale float64 `json:"scale"`
}

func (p PresenterCamera) valid() bool {
	return bounded(p.X, -MaxCoordinate, MaxCoordinate) && bounded(p.Y, -MaxCoordinate, MaxCoordinate) && bounded(p.Scale, 0.02, 8)
}

type PresenterUpdate struct {
	Session uint64          `json:"session"`
	Camera  PresenterCamera `json:"camera"`
}
type PresenterView struct {
	OwnerParticipant uint64          `json:"ownerParticipant"`
	Session          uint64          `json:"session"`
	Camera           PresenterCamera `json:"camera"`
}

func (c *Collaboration) expirePresenter() {
	if c.presenter != nil && c.members[c.presenter.OwnerParticipant] == nil {
		c.presenter = nil
	}
}
func (c *Collaboration) presenterView() *PresenterView {
	c.expirePresenter()
	if c.presenter == nil {
		return nil
	}
	copy := *c.presenter
	return &copy
}
func (c *Collaboration) StartPresenter(a CollaborationAdmission, id, seq uint64, camera PresenterCamera) (*PresenterView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tick()
	m, e := c.member(a, id, Edit)
	if e != nil {
		return nil, e
	}
	if !validSequence(seq) || !camera.valid() {
		return nil, ErrInvalid
	}
	if seq <= m.presenterSeq {
		if seq == m.presenterSeq && m.presenterAction == "start" && m.presenterCamera == camera && c.presenter != nil && c.presenter.OwnerParticipant == id {
			return c.presenterView(), nil
		}
		return nil, ErrConflict
	}
	m.presenterSeq = seq
	m.presenterAction = ""
	if c.presenter != nil || c.nextPresenter >= maxTransientSequence {
		return nil, ErrConflict
	}
	c.nextPresenter++
	m.presenterAction = "start"
	m.presenterCamera = camera
	c.presenter = &PresenterView{OwnerParticipant: id, Session: c.nextPresenter, Camera: camera}
	return c.presenterView(), nil
}
func (c *Collaboration) StopPresenter(a CollaborationAdmission, id, seq, session uint64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tick()
	m, e := c.member(a, id, Edit)
	if e != nil {
		return e
	}
	if !validSequence(seq) || !validSequence(session) {
		return ErrInvalid
	}
	if seq <= m.presenterSeq {
		if seq == m.presenterSeq && m.presenterAction == "stop" && m.presenterStopped == session {
			return nil
		}
		return ErrConflict
	}
	m.presenterSeq = seq
	m.presenterAction = ""
	if c.presenter == nil || c.presenter.OwnerParticipant != id || c.presenter.Session != session {
		return ErrConflict
	}
	m.presenterAction = "stop"
	m.presenterStopped = session
	c.presenter = nil
	return nil
}
func (c *Collaboration) PresenterSnapshot(a CollaborationAdmission, id uint64) (*PresenterView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tick()
	if _, e := c.member(a, id, View); e != nil {
		return nil, e
	}
	return c.presenterView(), nil
}
func clonePresenterUpdate(p *PresenterUpdate) *PresenterUpdate {
	if p == nil {
		return nil
	}
	copy := *p
	return &copy
}
func samePresenterUpdate(a, b *PresenterUpdate) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}
