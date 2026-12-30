// Package presence is a review-only pure owner-state contract. It is not a
// registered route, telemetry collector, persistence schema, or authorization
// provider. A future adapter must derive HumanSession from actual current
// identity-owner authentication on every mutation and serialize per account.
package presence

import (
	"errors"
	"math"
	"time"

	"phara/internal/platform"
)

var (
	ErrInvalid  = errors.New("presence context invalid")
	ErrDenied   = errors.New("presence authority denied")
	ErrConflict = errors.New("presence state conflict")
	ErrCapacity = errors.New("presence capacity exceeded")
)

const (
	AwayAfter            = 5 * time.Minute  // Roman-approved exact inactivity interval.
	HeartbeatTTL         = 45 * time.Second // provisional review, not a released setting.
	RecommendedHeartbeat = 15 * time.Second
	ProofFreshness       = 2 * time.Second
	ProofLifetime        = platform.TicketLifetime
	MaxLiveLeases        = 32 // provisional bounded per account, not a released limit.
	MaxRevocations       = 128
	maxSequence          = int64(9007199254740991)
)

type Mode string

const (
	Available    Mode = "available" // selectable online; auto-away when idle.
	ManualAway   Mode = "away"
	DoNotDisturb Mode = "dnd"
)

func (m Mode) valid() bool { return m == Available || m == ManualAway || m == DoNotDisturb }

type BaseStatus string

const (
	Online  BaseStatus = "online"
	Away    BaseStatus = "away"
	DND     BaseStatus = "dnd"
	Offline BaseStatus = "offline" // derived only, never selectable.
)

type Binding struct {
	Scope, Incarnation string
	AccountID          int64
}

func (b Binding) valid() bool {
	return platform.ValidID(b.Scope) && platform.ValidID(b.Incarnation) && b.AccountID > 0
}

// HumanSession is an already checked, current server-side session attestation,
// NOT a browser request shape, signed ticket verifier, or reusable proof.
// A future trusted adapter must verify the actual signed capability/cookie,
// active human account, exact scope/session ID/epoch and current revocation
// against the owner DB, and derive these server timestamps; no client wall time.
type HumanSession struct {
	Binding    Binding
	SessionID  string
	Epoch      int64
	Human      bool
	CheckedAt  time.Time
	ValidUntil time.Time // bounded current capability proof expiry, not login lifetime.
}

func (p HumanSession) valid(b Binding, now time.Time) bool {
	return p.Binding == b && b.valid() && p.Human && platform.ValidID(p.SessionID) && p.Epoch > 0 && !p.CheckedAt.IsZero() && !p.CheckedAt.After(now) && now.Sub(p.CheckedAt) < ProofFreshness && p.ValidUntil.After(now) && p.ValidUntil.Sub(p.CheckedAt) > 0 && p.ValidUntil.Sub(p.CheckedAt) <= ProofLifetime
}

// Settings are durable account choices. AvailabilityRevision is deliberately
// separate from choice version, activity and label. Only a DND boundary
// advances it, so existing quiet policy version is not overloaded by status.
type Settings struct {
	Mode                          Mode
	LabelID                       string
	Version, AvailabilityRevision int64
}

func DefaultSettings() Settings {
	return Settings{Mode: Available, Version: 1, AvailabilityRevision: 1}
}
func (s Settings) valid() bool {
	return s.Mode.valid() && (s.LabelID == "" || platform.ValidID(s.LabelID)) && s.Version > 0 && s.AvailabilityRevision > 0 && s.AvailabilityRevision <= s.Version
}

type Lease struct {
	// Both IDs selected by the authenticated server, never client input.
	ID, ConnectionID string
	SessionID        string
	Epoch            int64
	Until            time.Time
	LastConfirmed    time.Time
	Sequence         int64
}
type revoked struct {
	Epoch int64
	Until time.Time
}

// State is an account-local reducer, in memory. Only Settings and a coarse
// last-confirmed checkpoint can be durable. Never serialize leases/activity,
// client identifiers, session attestations or raw activity into a public DTO.
// State methods are not concurrent; the eventual owner transaction/actor must
// serialize mutations, and use DB/server time across replicas.
type State struct {
	binding                                   Binding
	settings                                  Settings
	leases                                    map[string]Lease
	revoked                                   map[string]revoked
	blockedUntil                              time.Time
	lastActivity, lastConfirmed, lastMutation time.Time
}

func New(b Binding, s Settings, confirmed time.Time) (*State, error) {
	if !b.valid() || !s.valid() {
		return nil, ErrInvalid
	}
	return &State{binding: b, settings: s, leases: map[string]Lease{}, revoked: map[string]revoked{}, lastConfirmed: confirmed.UTC()}, nil
}
func (s *State) Settings() Settings { return s.settings }
func (s *State) Binding() Binding   { return s.binding }
func (s *State) checkpoint(now time.Time) error {
	if now.IsZero() || now.Before(s.lastMutation) {
		return ErrInvalid
	}
	now = now.UTC()
	s.lastMutation = now
	for id, l := range s.leases {
		if !l.Until.After(now) {
			delete(s.leases, id)
		}
	}
	for id, r := range s.revoked {
		if !r.Until.After(now) {
			delete(s.revoked, id)
		}
	}
	return nil
}
func (s *State) authorize(p HumanSession, now time.Time) bool {
	if !p.valid(s.binding, now) || now.Before(s.blockedUntil) {
		return false
	}
	if r, ok := s.revoked[p.SessionID]; ok && r.Until.After(now) && p.Epoch <= r.Epoch {
		return false
	}
	for _, l := range s.leases {
		if l.SessionID == p.SessionID && l.Epoch > p.Epoch && l.Until.After(now) {
			return false
		}
	}
	return true
}
func (s *State) confirm(now time.Time, activity bool) {
	if now.After(s.lastConfirmed) {
		s.lastConfirmed = now.UTC()
	}
	if activity && now.After(s.lastActivity) {
		s.lastActivity = now.UTC()
	}
}

// Register is a new authenticated server handshake, independent of heartbeat.
// interaction means an explicit Phara action (e.g. actual sign-in/open by the
// human), not a background reconnect, polling or external OS keyboard/mouse.
func (s *State) Register(now time.Time, p HumanSession, id, connection string, interaction bool) (Lease, error) {
	if s == nil || !platform.ValidID(id) || !platform.ValidID(connection) || now.Before(s.lastMutation) {
		return Lease{}, ErrInvalid
	}
	if !s.authorize(p, now) {
		return Lease{}, ErrDenied
	}
	if e := s.checkpoint(now); e != nil {
		return Lease{}, e
	}
	// A genuine newly observed higher session epoch independently fences old
	// leases even if a separate revocation message is delayed.
	if p.Epoch > 1 {
		old, ok := s.revoked[p.SessionID]
		if !ok || old.Epoch < p.Epoch-1 {
			if e := s.Revoke(now, s.binding, p.SessionID, p.Epoch-1); e != nil {
				return Lease{}, e
			}
			if !s.authorize(p, now) {
				return Lease{}, ErrDenied
			}
		}
	}
	if len(s.leases) >= MaxLiveLeases {
		return Lease{}, ErrCapacity
	}
	if _, ok := s.leases[id]; ok {
		return Lease{}, ErrConflict
	}
	for _, l := range s.leases {
		if l.ConnectionID == connection {
			return Lease{}, ErrConflict
		}
	}
	// Keep this lease bounded by current capability proof and explicit heartbeat;
	// expired/revoked connections must perform a genuinely new current handshake.
	l := Lease{ID: id, ConnectionID: connection, SessionID: p.SessionID, Epoch: p.Epoch, Until: minTime(now.Add(HeartbeatTTL), p.ValidUntil), LastConfirmed: now.UTC()}
	s.leases[id] = l
	s.confirm(now, interaction)
	return l, nil
}
func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a.UTC()
	}
	return b.UTC()
}

// A fresh authenticated heartbeat records only server-confirmed liveliness and
// one coarse optional Phara interaction bit. Duplicate/reordered/expired/old
// connection or epoch cannot renew, update last seen or reset inactivity.
func (s *State) Heartbeat(now time.Time, p HumanSession, id, connection string, sequence int64, interaction bool) (Lease, error) {
	if s == nil || !platform.ValidID(id) || !platform.ValidID(connection) || sequence < 1 || sequence > maxSequence || now.Before(s.lastMutation) {
		return Lease{}, ErrInvalid
	}
	if !s.authorize(p, now) {
		return Lease{}, ErrDenied
	}
	l, ok := s.leases[id]
	if !ok || !l.Until.After(now) || l.ConnectionID != connection || l.SessionID != p.SessionID || l.Epoch != p.Epoch {
		return Lease{}, ErrDenied
	}
	if sequence <= l.Sequence {
		return Lease{}, ErrConflict
	}
	if e := s.checkpoint(now); e != nil {
		return Lease{}, e
	}
	l.Sequence = sequence
	l.LastConfirmed = now.UTC()
	l.Until = minTime(now.Add(HeartbeatTTL), p.ValidUntil)
	s.leases[id] = l
	s.confirm(now, interaction)
	return l, nil
}

// Disconnect is an internal server-held lease closure, not proof of activity
// or a synthetic last-seen timestamp. A later legitimate new connection can
// restore live state without rewriting the account's stored voluntary mode.
func (s *State) Disconnect(now time.Time, id, connection string) error {
	if s == nil || !platform.ValidID(id) || !platform.ValidID(connection) || now.Before(s.lastMutation) {
		return ErrInvalid
	}
	l, ok := s.leases[id]
	if !ok {
		return nil
	}
	if l.ConnectionID != connection {
		return ErrDenied
	}
	if e := s.checkpoint(now); e != nil {
		return e
	}
	delete(s.leases, id)
	return nil
}

// Revoke is trusted owner lifecycle input, not a public request. Close every
// lease at/below revoked session epoch. Keep bounded short tombstones covering
// any earlier capability proof; never evict a still-valid tombstone to admit
// stale state. Overflow seals admission until old proofs expire.
func (s *State) Revoke(now time.Time, b Binding, session string, throughEpoch int64) error {
	if s == nil || b != s.binding || !platform.ValidID(session) || throughEpoch < 1 || now.Before(s.lastMutation) {
		return ErrInvalid
	}
	if e := s.checkpoint(now); e != nil {
		return e
	}
	for id, l := range s.leases {
		if l.SessionID == session && l.Epoch <= throughEpoch {
			delete(s.leases, id)
		}
	}
	old, found := s.revoked[session]
	if found && throughEpoch <= old.Epoch {
		return nil
	}
	if !found && len(s.revoked) >= MaxRevocations {
		// Cannot preserve another valid tombstone. Fail closed, not a partial
		// revocation: invalidate all live leases and temporarily deny admission.
		s.leases = map[string]Lease{}
		until := now.Add(ProofLifetime)
		if until.After(s.blockedUntil) {
			s.blockedUntil = until
		}
		return nil
	}
	if throughEpoch > old.Epoch {
		old.Epoch = throughEpoch
	}
	until := now.Add(ProofLifetime)
	if until.After(old.Until) {
		old.Until = until
	}
	s.revoked[session] = old
	return nil
}

// SelectMode and SelectLabel modify ONLY the same authenticated account's
// durable choice CAS. Offline/auto-away are derived and never selectable.
func (s *State) SelectMode(now time.Time, p HumanSession, expected int64, mode Mode) (Settings, error) {
	if s == nil || !mode.valid() || now.Before(s.lastMutation) {
		return Settings{}, ErrInvalid
	}
	if !s.authorize(p, now) {
		return Settings{}, ErrDenied
	}
	if expected != s.settings.Version {
		return Settings{}, ErrConflict
	}
	if s.settings.Mode == mode {
		// Explicit user mode selection is genuine Phara activity, even if
		// the durable choice is already Available (auto-away may be showing).
		if e := s.checkpoint(now); e != nil {
			return Settings{}, e
		}
		if now.After(s.lastActivity) {
			s.lastActivity = now.UTC()
		}
		return s.settings, nil
	}
	if s.settings.Version == math.MaxInt64 {
		return Settings{}, ErrConflict
	}
	if e := s.checkpoint(now); e != nil {
		return Settings{}, e
	}
	if (s.settings.Mode == DoNotDisturb) != (mode == DoNotDisturb) {
		s.settings.AvailabilityRevision++
	}
	if now.After(s.lastActivity) {
		s.lastActivity = now.UTC()
	}
	s.settings.Mode = mode
	s.settings.Version++
	return s.settings, nil
}
func (s *State) SelectLabel(now time.Time, p HumanSession, expected int64, id string, catalog *Catalog) (Settings, error) {
	if s == nil || now.Before(s.lastMutation) || catalog == nil || catalog.scope != s.binding.Scope || catalog.incarnation != s.binding.Incarnation {
		return Settings{}, ErrInvalid
	}
	if !s.authorize(p, now) {
		return Settings{}, ErrDenied
	}
	if expected != s.settings.Version {
		return Settings{}, ErrConflict
	}
	if id != "" {
		v, ok := catalog.templates[id]
		if !ok || !v.Enabled {
			return Settings{}, ErrInvalid
		}
	}
	if s.settings.LabelID == id {
		if e := s.checkpoint(now); e != nil {
			return Settings{}, e
		}
		if now.After(s.lastActivity) {
			s.lastActivity = now.UTC()
		}
		return s.settings, nil
	}
	if s.settings.Version == math.MaxInt64 {
		return Settings{}, ErrConflict
	}
	if e := s.checkpoint(now); e != nil {
		return Settings{}, e
	}
	if now.After(s.lastActivity) {
		s.lastActivity = now.UTC()
	}
	s.settings.LabelID = id
	s.settings.Version++
	return s.settings, nil
}

func (s *State) live(now time.Time) bool {
	if s == nil || now.IsZero() || now.Before(s.lastMutation) || now.Before(s.blockedUntil) {
		return false
	}
	for _, l := range s.leases {
		if l.Until.After(now) {
			return true
		}
	}
	return false
}
func (s *State) status(now time.Time) BaseStatus {
	if !s.live(now) {
		return Offline
	}
	switch s.settings.Mode {
	case DoNotDisturb:
		return DND
	case ManualAway:
		return Away
	}
	if s.lastActivity.IsZero() || now.Before(s.lastActivity) || now.Sub(s.lastActivity) >= AwayAfter {
		return Away
	}
	return Online
}

// LastConfirmedCheckpoint is a private owner storage candidate. Adapters may
// coarsely checkpoint confirmed data/at transition, never infer from expiry,
// wall-clock shutdown, restored process time, or last user input. Do NOT expose
// this method in a global person DTO, service event stream or raw activity log.
func (s *State) LastConfirmedCheckpoint() time.Time {
	if s == nil {
		return time.Time{}
	}
	return s.lastConfirmed
}

// RestoreUnknown starts an independently agreed new incarnation. Retain durable
// voluntary choices and optionally trusted historical confirmed checkpoint;
// no old lease or stale proof is reopened. A real coordinated owner recovery
// procedure must invalidate old capabilities/receivers before it supplies b.
func (s *State) RestoreUnknown(b Binding, confirmed time.Time) (*State, error) {
	if s == nil || b.Scope != s.binding.Scope || b.AccountID != s.binding.AccountID || b.Incarnation == s.binding.Incarnation {
		return nil, ErrInvalid
	}
	return New(b, s.settings, confirmed)
}
