package visualboard

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Internal transport decision. Caller is the explicit draft HTTP harness only;
// board and identity are re-read under repository workspace/policy/board locks.
// A peer recheck callback must not take hub/connection-map locks across DB I/O.
func (r *Repository) liveDecision(ctx context.Context, scope Scope, decide func(context.Context, pgx.Tx, Board, Viewer, Policy, []Object) error) error {
	if r.collaboration == nil || scope.SpaceID != r.collaboration.board.SpaceID || decide == nil {
		return ErrForbidden
	}
	ctx, cancel := context.WithTimeout(ctx, transformDecisionTimeout)
	defer cancel()
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if e := r.lockStructuralAuthority(ctx, tx); e != nil {
			return e
		}
		v, p, e := r.lockScope(ctx, tx, scope)
		if e != nil {
			return e
		}
		b, e := readBoard(ctx, tx, scope.SpaceID, true)
		if errors.Is(e, pgx.ErrNoRows) {
			return ErrForbidden
		}
		if e != nil {
			return e
		}
		if !r.boundBoardMatches(b) || !v.Human || Permissions(b, v, p)&View == 0 {
			return ErrForbidden
		}
		m, e := readObjects(ctx, tx, b)
		if e != nil {
			return e
		}
		objects := make([]Object, 0, len(m))
		for _, o := range m {
			objects = append(objects, o)
		}
		return decide(ctx, tx, b, v, p, objects)
	})
}

// Trusted peer ACL reconciliation. No stale participant can remain visible at
// the next authorized poll after a confirmed revoke; edit downgrade drops its
// lease without hiding a still-authorized viewer. Not a global auth registry.
func (c *Collaboration) recheckConnection(connection ID, canView, canEdit bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tick()
	for id, m := range c.members {
		if m.connection == connection {
			if !canView {
				delete(c.members, id)
			} else if !canEdit {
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
		}
	}
}

const liveHTTPMaxInFlight = 8
const liveHTTPMinInterval = 50 * time.Millisecond
const liveHTTPMaxPerAccount = 4
const liveHTTPMaxBody = 128 << 10
const liveHTTPMaxResult = 64 << 10
