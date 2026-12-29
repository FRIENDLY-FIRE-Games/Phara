package visualboard

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"strconv"
	"sync"
	"time"
)

// RuntimeAuthority is a server-owned, monotonically fenced epoch for the
// one structural authority per workspace database. Claim is an explicit
// activation operation, not a per-request mechanism. It supersedes earlier
// processes; an old epoch cannot admit another transaction or replay receipt.
// A shared row lock lasts through COMMIT so takeover cannot cross an admitted
// transaction. Token never comes from HTTP. Only the separate default-off startup gate may call it; schema is not registered.
type RuntimeAuthority struct {
	db          *pgxpool.Pool
	epoch       int64
	mu          sync.Mutex
	hubs        map[int64]*Collaboration
	routerBound bool
}

func ClaimRuntimeAuthority(ctx context.Context, db *pgxpool.Pool) (*RuntimeAuthority, error) {
	if db == nil {
		return nil, ErrForbidden
	}
	var epoch int64
	err := db.QueryRow(ctx, `UPDATE phara_board_runtime_authority SET epoch=epoch+1 WHERE singleton AND epoch<9007199254740990 RETURNING epoch`).Scan(&epoch)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrForbidden
	}
	if err != nil {
		return nil, err
	}
	if epoch < 1 {
		return nil, ErrForbidden
	}
	return &RuntimeAuthority{db: db, epoch: epoch, hubs: map[int64]*Collaboration{}}, nil
}
func (r *Repository) WithRuntimeCollaboration(hub *Collaboration, a *RuntimeAuthority) (*Repository, error) {
	if r == nil || a == nil || a.db != r.db || a.epoch < 1 || hub == nil {
		return nil, ErrForbidden
	}
	a.mu.Lock()
	canonical := a.hubs[hub.board.SpaceID] == hub
	a.mu.Unlock()
	if !canonical {
		return nil, ErrForbidden
	}
	bound, e := r.WithCollaboration(hub)
	if e != nil {
		return nil, e
	}
	bound.runtime = a
	return bound, nil
}

// All structural writers (including the old isolated unbound draft writers)
// acquire this fence before workspace/board locks. The optional schema check
// preserves prior unregistered fixtures when the new draft is absent; the
// runtime path always fails closed if it is absent or not current.
func (r *Repository) lockStructuralAuthority(ctx context.Context, tx pgx.Tx) error {
	var exists bool
	if e := tx.QueryRow(ctx, `SELECT to_regclass('phara_board_runtime_authority') IS NOT NULL`).Scan(&exists); e != nil {
		return e
	}
	if !exists {
		if r.runtime != nil {
			return ErrForbidden
		}
		return nil
	}
	var epoch int64
	e := tx.QueryRow(ctx, `SELECT epoch FROM phara_board_runtime_authority WHERE singleton FOR SHARE`).Scan(&epoch)
	if errors.Is(e, pgx.ErrNoRows) {
		return ErrForbidden
	}
	if e != nil {
		return e
	}
	if r.runtime == nil {
		if epoch != 0 {
			return ErrForbidden
		}
		return nil
	}
	if epoch < 1 || epoch != r.runtime.epoch {
		return ErrForbidden
	}
	_, e = tx.Exec(ctx, `SELECT set_config('phara.board_runtime_epoch',$1,true)`, strconv.FormatInt(epoch, 10))
	return e
}

// A single router and canonical per-space hub for this epoch. No eviction or
// generation replacement within an epoch: a stale generation fails closed.
func (a *RuntimeAuthority) BindRouter() bool {
	if a == nil || a.db == nil || a.epoch < 1 || a.hubs == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.routerBound {
		return false
	}
	a.routerBound = true
	return true
}
func (a *RuntimeAuthority) Hub(board Board, now func() time.Time) (*Collaboration, error) {
	if a == nil || a.db == nil || a.epoch < 1 || a.hubs == nil || board.Validate() != nil {
		return nil, ErrForbidden
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if h := a.hubs[board.SpaceID]; h != nil {
		if h.board.ID != board.ID || h.board.Generation != board.Generation {
			return nil, ErrForbidden
		}
		return h, nil
	}
	if len(a.hubs) >= 64 {
		return nil, ErrForbidden
	}
	h, e := NewCollaboration(board, now)
	if e == nil {
		a.hubs[board.SpaceID] = h
	}
	return h, e
}
