package visualboard

import (
	"sort"
	"sync"
	"time"
)

const (
	MaxParticipants      = 30
	MaxPresenceSelection = 32
	PresenceTTL          = 30 * time.Second
	TransformTTL         = 5 * time.Second
	// All transient sequence/fence numbers fit an exact JavaScript integer.
	maxTransientSequence = 1<<53 - 1
)

// CollaborationAdmission is internal, freshly derived by the authenticated
// workspace adapter on EVERY action (including snapshots). Session is a
// server-only opaque identity, never an input or a presence projection. Do not
// construct this from a client message. This pure model does not authenticate.
type CollaborationAdmission struct {
	Board      Board
	Viewer     Viewer
	Policy     Policy
	Session    ID
	Connection ID // unique server-created transport identity
	ClientID   ID // exact operation identity bound at transport admission
}

type PresenceUpdate struct {
	Seq       uint64           `json:"seq"`
	Cursor    *Point           `json:"cursor,omitempty"`
	Selected  []ID             `json:"selected,omitempty"`
	Presenter *PresenterUpdate `json:"presenter,omitempty"`
}
type PresenceView struct {
	Participant uint64 `json:"participant"`
	AccountID   int64  `json:"accountId"`
	Seq         uint64 `json:"seq"`
	Cursor      *Point `json:"cursor,omitempty"`
	Selected    []ID   `json:"selected,omitempty"`
}
type TransformGrant struct {
	Participant uint64    `json:"participant"`
	Fence       uint64    `json:"fence"`
	Targets     []ID      `json:"targets"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

type collaborator struct {
	account            int64
	session            ID
	connection, client ID
	expires            time.Time
	presence           PresenceUpdate
	lease              *TransformGrant
	lastCommand        uint64
	commandKind        string
	commandFence       uint64
	votingSeq          uint64
	timerSeq           uint64
	timerAction        string
	timerSeconds       int
	presenterSeq       uint64
	presenterAction    string
	presenterCamera    PresenterCamera
	presenterStopped   uint64
}

// One transient coordinator for one board/generation on one authoritative
// server process. Participant/fence numbers are monotonic within that epoch;
// restart/board reset invalidates the entire coordinator/transient protocol.
// A future transport must bind its connection to this exact instance and never
// replay a transient packet across reconnect/restart. No durable state here.
type Collaboration struct {
	mu                         sync.Mutex
	board                      Board
	now                        func() time.Time
	lastNow                    time.Time
	nextParticipant, nextFence uint64
	members                    map[uint64]*collaborator
	closed                     bool
	timer                      *facilitatorTimer
	presenter                  *PresenterView
	nextPresenter              uint64
	voting                     *facilitatorVoting
	nextVoting                 uint64
}

func NewCollaboration(board Board, now func() time.Time) (*Collaboration, error) {
	if board.Validate() != nil || now == nil {
		return nil, ErrInvalid
	}
	return &Collaboration{board: board, now: now, members: make(map[uint64]*collaborator)}, nil
}
func (c *Collaboration) tick() time.Time {
	now := c.now()
	if now.Before(c.lastNow) {
		now = c.lastNow
	}
	c.lastNow = now
	for id, m := range c.members {
		if !now.Before(m.expires) {
			delete(c.members, id)
		} else if m.lease != nil && !now.Before(m.lease.ExpiresAt) {
			m.lease = nil
		}
	}
	c.expireTimer(now)
	c.expirePresenter()
	c.expireVoting(now)
	return now
}
func (c *Collaboration) scopeMatches(a CollaborationAdmission) bool {
	return a.Board.ID == c.board.ID && a.Board.Generation == c.board.Generation && a.Board.SpaceID == c.board.SpaceID
}
func (c *Collaboration) permissions(a CollaborationAdmission) Permission {
	if c.closed || !c.scopeMatches(a) || !a.Session.Valid() || !a.Connection.Valid() || !a.ClientID.Valid() || !a.Viewer.Human {
		return 0
	}
	return Permissions(a.Board, a.Viewer, a.Policy)
}
func (c *Collaboration) member(a CollaborationAdmission, id uint64, need Permission) (*collaborator, error) {
	m := c.members[id]
	if !c.scopeMatches(a) || m == nil || m.account != a.Viewer.AccountID || m.session != a.Session || m.connection != a.Connection || m.client != a.ClientID {
		return nil, ErrForbidden
	}
	p := c.permissions(a)
	if p&View == 0 {
		delete(c.members, id)
		return nil, ErrForbidden
	}
	if p&Edit == 0 {
		if c.presenter != nil && c.presenter.OwnerParticipant == id {
			c.presenter = nil
		}
		if c.voting != nil && c.voting.owner == id {
			c.voting = nil
		}
		if c.timer != nil && c.timer.owner == id {
			c.timer = nil
		}
		m.lease = nil
	}
	if p&need == 0 {
		return nil, ErrForbidden
	}
	return m, nil
}

// Join returns a fresh server-created participant; no client-supplied identity.
// The authenticated transport must call RevokeSession/Account on actual revoke.
func (c *Collaboration) Join(a CollaborationAdmission) (uint64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.tick()
	for id, m := range c.members {
		if m.connection == a.Connection {
			if _, err := c.member(a, id, View); err != nil {
				return 0, err
			}
			return id, nil
		}
	}
	if c.permissions(a)&View == 0 {
		return 0, ErrForbidden
	}
	if len(c.members) >= MaxParticipants || c.nextParticipant >= maxTransientSequence {
		return 0, ErrConflict
	}
	c.nextParticipant++
	c.members[c.nextParticipant] = &collaborator{account: a.Viewer.AccountID, session: a.Session, connection: a.Connection, client: a.ClientID, expires: now.Add(PresenceTTL)}
	return c.nextParticipant, nil
}
func validSequence(n uint64) bool { return n > 0 && n <= maxTransientSequence }
func clonePoint(p *Point) *Point {
	if p == nil {
		return nil
	}
	copy := *p
	return &copy
}
func validCursor(p *Point) bool {
	return p == nil || bounded(p.X, -MaxCoordinate, MaxCoordinate) && bounded(p.Y, -MaxCoordinate, MaxCoordinate)
}
func sameIDs(a, b []ID) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
func samePoint(a, b *Point) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
func copyIDs(ids []ID) []ID      { return append([]ID(nil), ids...) }

// Object graph must be the authoritative current live graph of a.Board, not
// client-supplied geometry. Validate it before interpreting IDs/ancestry.
func liveGraph(board Board, objects []Object) (map[ID]Object, error) {
	if ValidateObjects(board, objects) != nil {
		return nil, ErrInvalid
	}
	m := make(map[ID]Object, len(objects))
	for _, o := range objects {
		m[o.ID] = o
	}
	return m, nil
}
func checkedIDs(ids []ID, graph map[ID]Object, limit int, allowEmpty bool) ([]ID, error) {
	if len(ids) > limit || (!allowEmpty && len(ids) == 0) {
		return nil, ErrInvalid
	}
	out := copyIDs(ids)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	for i, id := range out {
		if _, ok := graph[id]; !ok || (i > 0 && out[i-1] == id) {
			return nil, ErrInvalid
		}
	}
	return out, nil
}

// Replayed identical presence is idempotent and CANNOT renew expiry. A fresh
// strictly increasing sequence is required for a heartbeat even without motion.
func (c *Collaboration) UpdatePresence(a CollaborationAdmission, id uint64, u PresenceUpdate, objects []Object) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.tick()
	m, e := c.member(a, id, View)
	if e != nil {
		return e
	}
	if !validSequence(u.Seq) || !validCursor(u.Cursor) || len(u.Selected) > MaxPresenceSelection || u.Presenter != nil && (!validSequence(u.Presenter.Session) || !u.Presenter.Camera.valid()) {
		return ErrInvalid
	}
	graph, e := liveGraph(a.Board, objects)
	if e != nil {
		return e
	}
	ids, e := checkedIDs(u.Selected, graph, MaxPresenceSelection, true)
	if e != nil {
		return e
	}
	if u.Seq <= m.presence.Seq {
		if u.Seq == m.presence.Seq && samePoint(u.Cursor, m.presence.Cursor) && sameIDs(ids, m.presence.Selected) && samePresenterUpdate(u.Presenter, m.presence.Presenter) {
			return nil
		}
		return ErrConflict
	}
	m.presence = PresenceUpdate{Seq: u.Seq, Cursor: clonePoint(u.Cursor), Selected: ids, Presenter: clonePresenterUpdate(u.Presenter)}
	if u.Presenter != nil && c.presenter != nil && c.presenter.OwnerParticipant == id && c.presenter.Session == u.Presenter.Session && c.permissions(a)&Edit != 0 {
		c.presenter.Camera = u.Presenter.Camera
	}
	m.expires = now.Add(PresenceTTL)
	return nil
}

// Snapshot returns current scoped participants, never auth/session/lease keys.
// Caller receives only currently live selections, filtering deleted objects.
func (c *Collaboration) Snapshot(a CollaborationAdmission, id uint64, objects []Object) ([]PresenceView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tick()
	if _, e := c.member(a, id, View); e != nil {
		return nil, e
	}
	graph, e := liveGraph(a.Board, objects)
	if e != nil {
		return nil, e
	}
	out := make([]PresenceView, 0, len(c.members))
	for n, m := range c.members {
		p := m.presence
		v := PresenceView{Participant: n, AccountID: m.account, Seq: p.Seq, Cursor: clonePoint(p.Cursor)}
		for _, id := range p.Selected {
			if _, ok := graph[id]; ok {
				v.Selected = append(v.Selected, id)
			}
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Participant < out[j].Participant })
	return out, nil
}
func transformable(o Object) bool {
	switch o.Kind {
	case Frame, Group, Sticky, Text, Shape:
		return true
	}
	return false
}
func (c *Collaboration) targets(objects []Object, board Board, ids []ID) (map[ID]Object, []ID, error) {
	graph, e := liveGraph(board, objects)
	if e != nil {
		return nil, nil, e
	}
	ids, e = checkedIDs(ids, graph, MaxOperationTargets, false)
	if e != nil {
		return nil, nil, e
	}
	selected := make(map[ID]bool, len(ids))
	for _, id := range ids {
		selected[id] = true
	}
	for _, id := range ids {
		if !transformable(graph[id]) {
			return nil, nil, ErrInvalid
		}
		for x := graph[id].ParentID; x != ""; x = graph[x].ParentID {
			if selected[x] {
				return nil, nil, ErrInvalid
			}
		}
	}
	return graph, ids, nil
}
func (c *Collaboration) available(id uint64, ids []ID, graph map[ID]Object) bool {
	selected := make(map[ID]bool, len(ids))
	ancestors := make(map[ID]bool, len(ids))
	for _, target := range ids {
		selected[target] = true
		for x := target; x != ""; x = graph[x].ParentID {
			ancestors[x] = true
		}
	}
	for n, m := range c.members {
		if m.lease == nil {
			continue
		}
		for _, target := range m.lease.Targets {
			if _, ok := graph[target]; !ok {
				m.lease = nil
				break
			}
		}
		if n == id || m.lease == nil {
			continue
		}
		for _, target := range m.lease.Targets {
			if ancestors[target] {
				return false
			}
			for x := graph[target].ParentID; x != ""; x = graph[x].ParentID {
				if selected[x] {
					return false
				}
			}
		}
	}
	return true
}
func cloneGrant(g *TransformGrant) TransformGrant { v := *g; v.Targets = copyIDs(g.Targets); return v }

// Acquire claims exact live targets atomically; ancestor/descendant overlap
// conflicts, disjoint sibling transforms do not lock the entire board.
func (c *Collaboration) Acquire(a CollaborationAdmission, id, seq uint64, targets []ID, objects []Object) (TransformGrant, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.tick()
	m, e := c.member(a, id, Edit)
	if e != nil {
		return TransformGrant{}, e
	}
	if !validSequence(seq) {
		return TransformGrant{}, ErrInvalid
	}
	graph, ids, e := c.targets(objects, a.Board, targets)
	if e != nil {
		return TransformGrant{}, e
	}
	if seq <= m.lastCommand {
		if seq == m.lastCommand && m.commandKind == "acquire" && m.lease != nil && m.commandFence == m.lease.Fence && sameIDs(ids, m.lease.Targets) && c.available(id, ids, graph) && m.lease != nil {
			return cloneGrant(m.lease), nil
		}
		return TransformGrant{}, ErrConflict
	}
	// Consume the attempt even on contention, so delayed duplicate cannot acquire
	// later after another user's release. Retry with a new sequence.
	m.lastCommand = seq
	m.commandKind = "acquire"
	m.commandFence = 0
	if m.lease != nil || !c.available(id, ids, graph) || c.nextFence >= maxTransientSequence {
		return TransformGrant{}, ErrConflict
	}
	c.nextFence++
	m.commandFence = c.nextFence
	m.lease = &TransformGrant{Participant: id, Fence: c.nextFence, Targets: ids, ExpiresAt: now.Add(TransformTTL)}
	return cloneGrant(m.lease), nil
}
func (c *Collaboration) Renew(a CollaborationAdmission, id, seq, fence uint64, objects []Object) (TransformGrant, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.tick()
	m, e := c.member(a, id, Edit)
	if e != nil {
		return TransformGrant{}, e
	}
	if !validSequence(seq) || !validSequence(fence) {
		return TransformGrant{}, ErrInvalid
	}
	if m.lease == nil || m.lease.Fence != fence {
		return TransformGrant{}, ErrConflict
	}
	graph, ids, e := c.targets(objects, a.Board, m.lease.Targets)
	if e != nil || !c.available(id, ids, graph) || m.lease == nil {
		return TransformGrant{}, ErrConflict
	}
	if seq <= m.lastCommand {
		if seq == m.lastCommand && m.commandKind == "renew" && m.commandFence == fence {
			return cloneGrant(m.lease), nil
		}
		return TransformGrant{}, ErrConflict
	}
	m.lastCommand = seq
	m.commandKind = "renew"
	m.commandFence = fence
	m.lease.ExpiresAt = now.Add(TransformTTL)
	return cloneGrant(m.lease), nil
}
func (c *Collaboration) Release(a CollaborationAdmission, id, seq, fence uint64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tick()
	m, e := c.member(a, id, Edit)
	if e != nil {
		return e
	}
	if !validSequence(seq) || !validSequence(fence) {
		return ErrInvalid
	}
	if seq == m.lastCommand && m.commandKind == "release" && m.commandFence == fence {
		return nil
	}
	if seq <= m.lastCommand || m.lease == nil || m.lease.Fence != fence {
		return ErrConflict
	}
	m.lastCommand = seq
	m.commandKind = "release"
	m.commandFence = fence
	m.lease = nil
	return nil
}

// CheckTransform is a pure precondition only, NOT an atomic database write.
// Durable receipt lookup (current ACL, exact digest) precedes this check for
// retries. First-time writes must check the lease AND current versions inside
// the same serialized authority/transaction as the commit; see draft design.
func (c *Collaboration) CheckTransform(a CollaborationAdmission, id, fence uint64, op OperationIdentity, versions []TargetVersion, objects []Object) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.checkTransformLocked(a, id, fence, op, versions, objects)
}

// Only the repository may hold this reservation through its exact transaction
// result. Caller MUST already hold workspace/policy and board row locks; no
// competing hub operation may take database locks while holding the hub mutex.
// A committed receipt may be replayed by a currently authenticated, joined
// editor without a live transform lease; still fence the actual connection.
func (c *Collaboration) holdReceiptParticipant(a CollaborationAdmission, id uint64) (func(), error) {
	c.mu.Lock()
	c.tick()
	if _, err := c.member(a, id, Edit); err != nil {
		c.mu.Unlock()
		return nil, err
	}
	return c.mu.Unlock, nil
}

// Creating one fresh root cannot conflict with an existing object subtree.
// Nevertheless fence the exact live editor and require no outstanding transform
// from that participant until durable outcome; no generic hierarchy bypass.
func (c *Collaboration) holdRootCreateParticipant(a CollaborationAdmission, id uint64) (func(), error) {
	c.mu.Lock()
	c.tick()
	m, e := c.member(a, id, Edit)
	if e != nil || m.lease != nil {
		c.mu.Unlock()
		if e != nil {
			return nil, e
		}
		return nil, ErrConflict
	}
	return c.mu.Unlock, nil
}
func (c *Collaboration) holdRootDelete(a CollaborationAdmission, id, fence uint64, op OperationIdentity, target TargetVersion, objects []Object) (func(), error) {
	c.mu.Lock()
	if e := c.checkTransformLocked(a, id, fence, op, []TargetVersion{target}, objects); e != nil {
		c.mu.Unlock()
		return nil, e
	}
	if c.voting != nil {
		for _, choice := range c.voting.choices {
			if choice == target.ID {
				c.mu.Unlock()
				return nil, ErrConflict
			}
		}
	}
	return c.mu.Unlock, nil
}
// Parent lease covers the current group, its children and destination siblings.
// Keep voting choice guard under the same authoritative collaboration lock.
func (c *Collaboration) holdUngroup(a CollaborationAdmission,id,fence uint64,op OperationIdentity,target TargetVersion,group ID,objects []Object)(func(),error){
 c.mu.Lock();if e:=c.checkTransformLocked(a,id,fence,op,[]TargetVersion{target},objects);e!=nil{c.mu.Unlock();return nil,e}
 if c.voting!=nil{for _,choice:=range c.voting.choices{if choice==group{c.mu.Unlock();return nil,ErrConflict}}};return c.mu.Unlock,nil
}
func (c *Collaboration) holdTransform(a CollaborationAdmission, id, fence uint64, op OperationIdentity, versions []TargetVersion, objects []Object) (func(), error) {
	c.mu.Lock()
	if err := c.checkTransformLocked(a, id, fence, op, versions, objects); err != nil {
		c.mu.Unlock()
		return nil, err
	}
	return c.mu.Unlock, nil
}
func (c *Collaboration) checkTransformLocked(a CollaborationAdmission, id, fence uint64, op OperationIdentity, versions []TargetVersion, objects []Object) error {
	c.tick()
	m, e := c.member(a, id, Edit)
	if e != nil {
		return e
	}
	if m.lease == nil || m.lease.Fence != fence {
		return ErrConflict
	}
	if len(versions) == 0 || len(versions) > MaxOperationTargets || op.ClientID != m.client {
		return ErrInvalid
	}
	targets := make([]ID, len(versions))
	for i, v := range versions {
		if v.Expected <= 0 {
			return ErrInvalid
		}
		targets[i] = v.ID
	}
	graph, ids, e := c.targets(objects, a.Board, targets)
	if e != nil {
		return e
	}
	if !sameIDs(ids, m.lease.Targets) || !c.available(id, ids, graph) || m.lease == nil {
		return ErrConflict
	}
	current := make(map[ID]int64, len(graph))
	for id, o := range graph {
		current[id] = o.Revision
	}
	return ValidateOperation(a.Board, op, versions, current)
}
func (c *Collaboration) Leave(a CollaborationAdmission, id uint64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tick()
	if _, e := c.member(a, id, View); e != nil {
		return e
	}
	delete(c.members, id)
	return nil
}

// Trusted lifecycle events only. Caller must invalidate auth at its source too;
// this is not a session-revocation list or a substitute for live ACL checks.
func (c *Collaboration) RevokeSession(session ID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, m := range c.members {
		if m.session == session {
			delete(c.members, id)
		}
	}
}
func (c *Collaboration) RevokeAccount(account int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, m := range c.members {
		if m.account == account {
			delete(c.members, id)
		}
	}
}

// Trusted transport disconnect and board-generation retirement. Close is
// terminal: an old coordinator cannot be reused after a reset/policy shutdown.
func (c *Collaboration) Disconnect(connection ID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, m := range c.members {
		if m.connection == connection {
			delete(c.members, id)
		}
	}
}
func (c *Collaboration) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	c.timer = nil
	c.presenter = nil
	c.voting = nil
	clear(c.members)
}

// Timer-driven expiry may be triggered without a client message. Publication
// still requires a freshly authorized consumer Snapshot, never a global feed.
func (c *Collaboration) Sweep() { c.mu.Lock(); defer c.mu.Unlock(); c.tick() }
