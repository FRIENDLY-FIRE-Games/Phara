package visualboard

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Scope comes from a verified server-side session/token, never from a board
// request body. The authorizer must read and lock current workspace identity,
// membership and service grants in this same transaction. Production wiring
// must use existing workspace authorization; no HTTP routes are registered.
type Scope struct{ AccountID, SpaceID int64 }
type WorkspaceAuthorizer func(context.Context, pgx.Tx, Scope) (Viewer, error)
type Repository struct {
	db            *pgxpool.Pool
	authorize     WorkspaceAuthorizer
	collaboration *Collaboration
	runtime       *RuntimeAuthority
}

func NewRepository(db *pgxpool.Pool, authorize WorkspaceAuthorizer) (*Repository, error) {
	if db == nil || authorize == nil {
		return nil, ErrInvalid
	}
	return &Repository{db: db, authorize: authorize}, nil
}

// WithCollaboration creates a dedicated draft repository for one board authority.
// This is not a global router mode. Future production wiring must guarantee a
// single authority across all mutation entry points; do not use the unbound
// repository concurrently for that board. No server calls this factory today.
func (r *Repository) WithCollaboration(hub *Collaboration) (*Repository, error) {
	if r == nil || r.db == nil || r.authorize == nil || r.collaboration != nil || hub == nil {
		return nil, ErrInvalid
	}
	return &Repository{db: r.db, authorize: r.authorize, collaboration: hub}, nil
}

func (r *Repository) boundBoardMatches(b Board) bool {
	return r.collaboration == nil || b.ID == r.collaboration.board.ID && b.SpaceID == r.collaboration.board.SpaceID && b.Generation == r.collaboration.board.Generation
}

// TransformAdmission is internal. Account authorization is freshly loaded by
// the existing WorkspaceAuthorizer in the transaction, not provided here.
// Session/Connection must come from the verified transport, never request JSON;
// ClientID is the operation identity bound at admission. Participant/Fence are
// only correlation values and do not authenticate a connection.
type TransformAdmission struct {
	Session, Connection, ClientID ID
	Participant, Fence            uint64
	rootCreate                    bool // trusted, never a wire field
}

const transformDecisionTimeout = 3 * time.Second

// ApplyTransform is the only first-time write admitted by a bound draft
// repository. Same-parent structural geometry updates only, no reparent/delete
// or presentation writes until their complete authority paths are designed.
func (r *Repository) ApplyTransform(ctx context.Context, scope Scope, req StructuralRequest, a TransformAdmission) (StructuralAck, error) {
	if r.collaboration == nil || a.rootCreate || scope.SpaceID != r.collaboration.board.SpaceID || !a.Session.Valid() || !a.Connection.Valid() || !a.ClientID.Valid() || req.Operation.ClientID != a.ClientID || !validSequence(a.Participant) || a.Fence > maxTransientSequence {
		return StructuralAck{}, ErrForbidden
	}
	for _, change := range req.Changes {
		if change.Action != Updated {
			return StructuralAck{}, ErrForbidden
		}
	}
	ctx, cancel := context.WithTimeout(ctx, transformDecisionTimeout)
	defer cancel()
	return r.apply(ctx, scope, req, &a, nil)
}

// ApplyRootCreate is a distinct, bounded structural authority. A single fresh
// root has no existing ancestor/descendant to lease; the current editor and
// participant are fenced through COMMIT. No parent/reparent/delete/style/data.
func (r *Repository) ApplyRootCreate(ctx context.Context, scope Scope, req StructuralRequest, a TransformAdmission) (StructuralAck, error) {
	if r == nil || r.runtime == nil || r.collaboration == nil || scope.SpaceID != r.collaboration.board.SpaceID || !a.Session.Valid() || !a.Connection.Valid() || !a.ClientID.Valid() || req.Operation.ClientID != a.ClientID || !validSequence(a.Participant) || a.Fence != 0 || a.rootCreate {
		return StructuralAck{}, ErrForbidden
	}
	if e := validateRootCreate(req); e != nil {
		return StructuralAck{}, e
	}
	a.rootCreate = true
	ctx, cancel := context.WithTimeout(ctx, transformDecisionTimeout)
	defer cancel()
	return r.apply(ctx, scope, req, &a, nil)
}
func validateRootCreate(req StructuralRequest) error {
	if req.Validate() != nil || len(req.Changes) != 1 {
		return ErrInvalid
	}
	c := req.Changes[0]
	if c.Action != Created || c.Expected != 0 || c.ParentID != "" || c.Kind != Frame && c.Kind != Sticky && c.Kind != Text && c.Kind != Shape {
		return ErrInvalid
	}
	return nil
}

// This initial structural contract supports only create/update of geometry and
// hierarchy. Reference binding, media, delete, text, edges and leases are not
// accepted until their dedicated authorization and lifecycle stages exist.
type StructuralChange struct {
	Action   ResultAction
	ID       ID
	Expected int64
	Kind     Kind
	ParentID ID
	Geometry Geometry
}
type StructuralRequest struct {
	Operation OperationIdentity
	Changes   []StructuralChange
}

func (req StructuralRequest) Validate() error {
	op := req.Operation
	if op.Protocol != SchemaVersion || !op.BoardID.Valid() || !op.ClientID.Valid() || !op.OpID.Valid() || op.Generation <= 0 || op.Generation > MaxWireInteger || op.BaseSeq < 0 || op.BaseSeq > MaxWireInteger || len(req.Changes) == 0 || len(req.Changes) > MaxOperationTargets {
		return ErrInvalid
	}
	seen := make(map[ID]bool, len(req.Changes))
	for _, c := range req.Changes {
		if !c.ID.Valid() || seen[c.ID] || (c.ParentID != "" && (!c.ParentID.Valid() || c.ParentID == c.ID)) || !(c.Kind == Frame || c.Kind == Group || c.Kind == Sticky || c.Kind == Text || c.Kind == Shape) || !c.Geometry.valid() {
			return ErrInvalid
		}
		if !(c.Action == Created && c.Expected == 0 || c.Action == Updated && c.Expected > 0 && c.Expected < MaxWireInteger) {
			return ErrInvalid
		}
		seen[c.ID] = true
	}
	return nil
}

func structuralDigest(req StructuralRequest) (RequestHash, error) {
	if err := req.Validate(); err != nil {
		return RequestHash{}, err
	}
	// Typed canonical payload only; no client-supplied digest, raw JSON or map.
	raw, err := json.Marshal(req)
	if err != nil {
		return RequestHash{}, ErrInvalid
	}
	return RequestHash(sha256.Sum256(raw)), nil
}

func (r *Repository) lockScope(ctx context.Context, tx pgx.Tx, scope Scope) (Viewer, Policy, error) {
	if scope.AccountID <= 0 || scope.SpaceID <= 0 {
		return Viewer{}, Policy{}, ErrForbidden
	}
	v, err := r.authorize(ctx, tx, scope)
	if err != nil {
		return Viewer{}, Policy{}, err
	}
	if v.AccountID != scope.AccountID || v.SpaceID != scope.SpaceID || !v.Active {
		return Viewer{}, Policy{}, ErrForbidden
	}
	var p Policy
	var view, comment, edit bool
	err = tx.QueryRow(ctx, `SELECT enabled,allow_view,allow_comment,allow_edit,allow_cross_space_references
        FROM phara_board_policy WHERE space_id=$1 FOR SHARE`, scope.SpaceID).Scan(&p.Enabled, &view, &comment, &edit, &p.AllowCrossSpaceReferences)
	if errors.Is(err, pgx.ErrNoRows) {
		return Viewer{}, Policy{}, ErrForbidden
	}
	if err != nil {
		return Viewer{}, Policy{}, err
	}
	if view {
		p.Allowed |= View
	}
	if comment {
		p.Allowed |= Comment
	}
	if edit {
		p.Allowed |= Edit
	}
	if !p.Enabled {
		return Viewer{}, Policy{}, ErrForbidden
	}
	return v, p, nil
}
func readBoard(ctx context.Context, tx pgx.Tx, spaceID int64, exclusive bool) (Board, error) {
	var b Board
	var id string
	lock := ` FOR SHARE`
	if exclusive {
		lock = ` FOR UPDATE`
	}
	err := tx.QueryRow(ctx, `SELECT id::text,space_id,schema_version,generation,revision FROM phara_visual_boards WHERE space_id=$1`+lock, spaceID).Scan(&id, &b.SpaceID, &b.Schema, &b.Generation, &b.Revision)
	if err != nil {
		return Board{}, err
	}
	b.ID = ID(id)
	if b.Validate() != nil {
		return Board{}, ErrInvalid
	}
	return b, nil
}
func randomID() (ID, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = raw[6]&0x0f | 0x40
	raw[8] = raw[8]&0x3f | 0x80
	return ID(fmt.Sprintf("%x-%x-%x-%x-%x", raw[:4], raw[4:6], raw[6:8], raw[8:10], raw[10:])), nil
}

// Open lazily creates the one board only for someone with actual view access.
// A missing/disabled policy or management-only role never creates data.
func (r *Repository) Open(ctx context.Context, scope Scope) (Board, error) {
	if r.collaboration != nil {
		return Board{}, ErrForbidden
	} // authority is bound after initial open
	var result Board
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if e := r.lockStructuralAuthority(ctx, tx); e != nil {
			return e
		}
		v, p, err := r.lockScope(ctx, tx, scope)
		if err != nil {
			return err
		}
		b, err := readBoard(ctx, tx, scope.SpaceID, true)
		if errors.Is(err, pgx.ErrNoRows) {
			id, randomErr := randomID()
			if randomErr != nil {
				return randomErr
			}
			candidate := Board{ID: id, SpaceID: scope.SpaceID, Schema: SchemaVersion, Generation: 1}
			if Permissions(candidate, v, p)&View == 0 {
				return ErrForbidden
			}
			if _, err = tx.Exec(ctx, `INSERT INTO phara_visual_boards(id,space_id) VALUES($1::uuid,$2) ON CONFLICT(space_id) DO NOTHING`, string(id), scope.SpaceID); err != nil {
				return err
			}
			b, err = readBoard(ctx, tx, scope.SpaceID, true)
		}
		if err != nil {
			return err
		}
		if Permissions(b, v, p)&View == 0 {
			return ErrForbidden
		}
		result = b
		return nil
	})
	if err != nil {
		return Board{}, err
	}
	return result, nil
}

func readReceipt(ctx context.Context, tx pgx.Tx, key OperationKey) (StructuralReceipt, bool, error) {
	receipt := StructuralReceipt{Key: key}
	var digest []byte
	err := tx.QueryRow(ctx, `SELECT seq,request_sha256 FROM phara_board_operations WHERE board_id=$1::uuid AND generation=$2 AND actor_id=$3 AND op_id=$4::uuid`, string(key.BoardID), key.Generation, key.AccountID, string(key.OpID)).Scan(&receipt.Seq, &digest)
	if errors.Is(err, pgx.ErrNoRows) {
		return StructuralReceipt{}, false, nil
	}
	if err != nil {
		return StructuralReceipt{}, false, err
	}
	if len(digest) != len(receipt.RequestHash) {
		return StructuralReceipt{}, false, ErrInvalid
	}
	copy(receipt.RequestHash[:], digest)
	rows, err := tx.Query(ctx, `SELECT object_id::text,object_revision,action FROM phara_board_operation_targets WHERE board_id=$1::uuid AND seq=$2 ORDER BY position LIMIT $3`, string(key.BoardID), receipt.Seq, MaxOperationTargets+1)
	if err != nil {
		return StructuralReceipt{}, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var t TargetResult
		var id, action string
		if err := rows.Scan(&id, &t.Revision, &action); err != nil {
			return StructuralReceipt{}, false, err
		}
		t.ID = ID(id)
		t.Action = ResultAction(action)
		receipt.Targets = append(receipt.Targets, t)
	}
	if err := rows.Err(); err != nil {
		return StructuralReceipt{}, false, err
	}
	return receipt, true, nil
}

func readObjects(ctx context.Context, tx pgx.Tx, b Board) (map[ID]Object, error) {
	rows, err := tx.Query(ctx, `SELECT id::text,COALESCE(parent_id::text,''),kind,revision,x,y,width,height,rotation,COALESCE(reference_slot::text,'') FROM phara_board_objects WHERE board_id=$1::uuid AND deleted_at IS NULL LIMIT $2`, string(b.ID), MaxObjects+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	objects := make(map[ID]Object)
	for rows.Next() {
		var o Object
		var id, parent, kind, slot string
		o.BoardID = b.ID
		if err := rows.Scan(&id, &parent, &kind, &o.Revision, &o.Geometry.X, &o.Geometry.Y, &o.Geometry.Width, &o.Geometry.Height, &o.Geometry.Rotation, &slot); err != nil {
			return nil, err
		}
		o.ID = ID(id)
		o.ParentID = ID(parent)
		o.Kind = Kind(kind)
		o.ReferenceSlot = ID(slot)
		objects[o.ID] = o
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(objects) > MaxObjects {
		return nil, ErrInvalid
	}
	return objects, nil
}

// Apply commits the structural mutation and exact receipt together, returning
// no ack on rollback/commit failure. Callers must never present an ack before
// this returns successfully. Old generation and revoked scopes cannot replay.
func (r *Repository) Apply(ctx context.Context, scope Scope, req StructuralRequest) (StructuralAck, error) {
	if r.collaboration != nil {
		return StructuralAck{}, ErrForbidden
	}
	return r.apply(ctx, scope, req, nil, nil)
}
func (r *Repository) apply(ctx context.Context, scope Scope, req StructuralRequest, admission *TransformAdmission, template *nativeTemplatePlan) (StructuralAck, error) {
	digest, err := structuralDigest(req)
	if err != nil {
		return StructuralAck{}, err
	}
	if admission != nil && admission.rootCreate {
		digest = RequestHash(sha256.Sum256(append([]byte("live-root-create-v1\x00"), digest[:]...)))
	}
	if template != nil {
		digest, err = nativeTemplateDigest(req, template.presentation)
		if err != nil {
			return StructuralAck{}, err
		}
	}
	op := req.Operation
	var ack StructuralAck
	// Retain the hub mutex UNTIL BeginFunc has completed COMMIT or rollback,
	// not merely until its callback returns. An expired lease cannot be reassigned
	// while the admitted transaction is deciding its durable outcome.
	var release func()
	defer func() {
		if release != nil {
			release()
		}
	}()
	err = pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if e := r.lockStructuralAuthority(ctx, tx); e != nil {
			return e
		}
		v, p, err := r.lockScope(ctx, tx, scope)
		if err != nil {
			return err
		}
		b, err := readBoard(ctx, tx, scope.SpaceID, true)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrForbidden
		}
		if err != nil {
			return err
		}
		if b.ID != op.BoardID || Permissions(b, v, p)&Edit == 0 {
			return ErrForbidden
		}
		if b.Generation != op.Generation || b.Generation > MaxWireInteger || b.Revision > MaxWireInteger || op.BaseSeq > b.Revision {
			return ErrConflict
		}
		if (admission != nil || template != nil) && (!v.Human || !r.boundBoardMatches(b)) {
			return ErrForbidden
		}
		key := OperationKey{AccountID: v.AccountID, BoardID: b.ID, Generation: b.Generation, OpID: op.OpID}
		stored, found, err := readReceipt(ctx, tx, key)
		if err != nil {
			return err
		}
		if found {
			if admission != nil {
				release, err = r.collaboration.holdReceiptParticipant(CollaborationAdmission{Board: b, Viewer: v, Policy: p, Session: admission.Session, Connection: admission.Connection, ClientID: admission.ClientID}, admission.Participant)
				if err != nil {
					return err
				}
			}
			// Exact durable receipt precedes lease/optimistic version checks;
			// fence zero is permitted only for this read-only replay path.
			ack, err = ReplayStructuralReceipt(b, v, p, op, digest, stored)
			return err
		}
		if b.Revision >= MaxWireInteger || ((template != nil || r.runtime != nil) && op.BaseSeq != b.Revision) {
			return ErrConflict
		}
		objects, err := readObjects(ctx, tx, b)
		if err != nil {
			return err
		}
		presentation, err := readPresentation(ctx, tx, b)
		if err != nil {
			return err
		}
		if err = validateStoredPresentation(b, objects, presentation); err != nil {
			return err
		}
		versions := make(map[ID]int64, len(objects))
		for id, o := range objects {
			versions[id] = o.Revision
		}
		targets := make([]TargetVersion, 0, len(req.Changes))
		for _, c := range req.Changes {
			targets = append(targets, TargetVersion{ID: c.ID, Expected: c.Expected})
		}
		if err = ValidateOperation(b, op, targets, versions); err != nil {
			return err
		}
		if admission != nil && admission.rootCreate {
			release, err = r.collaboration.holdRootCreateParticipant(CollaborationAdmission{Board: b, Viewer: v, Policy: p, Session: admission.Session, Connection: admission.Connection, ClientID: admission.ClientID}, admission.Participant)
			if err != nil {
				return err
			}
		} else if admission != nil {
			current := make([]Object, 0, len(objects))
			for _, o := range objects {
				current = append(current, o)
			}
			// No creation/reparenting/deletion or source references through this
			// first fenced path. Lease checker also verifies exact target set.
			for _, c := range req.Changes {
				if c.Action != Updated || objects[c.ID].ParentID != c.ParentID || objects[c.ID].Kind != c.Kind {
					return ErrForbidden
				}
			}
			release, err = r.collaboration.holdTransform(CollaborationAdmission{Board: b, Viewer: v, Policy: p, Session: admission.Session, Connection: admission.Connection, ClientID: admission.ClientID}, admission.Participant, admission.Fence, op, targets, current)
			if err != nil {
				return err
			}
		}
		for _, c := range req.Changes {
			if c.Action == Created {
				exists, err := reservedEntity(ctx, tx, b, c.ID)
				if err != nil {
					return err
				}
				if exists {
					return ErrConflict
				}
			} else if objects[c.ID].Kind != c.Kind {
				return ErrConflict
			}
			objects[c.ID] = Object{ID: c.ID, BoardID: b.ID, ParentID: c.ParentID, Kind: c.Kind, Revision: c.Expected + 1, Geometry: c.Geometry}
		}
		if template != nil {
			for _, line := range template.presentation.Lines {
				exists, err := reservedEntity(ctx, tx, b, line.ID)
				if err != nil {
					return err
				}
				if exists {
					return ErrConflict
				}
				presentation.Lines = append(presentation.Lines, VersionedLine{Line: line, Revision: 1})
			}
			presentation.Labels = append(presentation.Labels, template.presentation.Labels...)
		}
		if err = validateStoredPresentation(b, objects, presentation); err != nil {
			return err
		}
		ack, err = writeStructuralDecision(ctx, tx, b, v, req, digest, objects, template)
		return err
	})
	if err != nil {
		return StructuralAck{}, err
	}
	return ack, nil
}

// writeStructuralDecision persists a fully validated prospective decision using
// the caller-owned transaction and already locked destination board.
func writeStructuralDecision(ctx context.Context, tx pgx.Tx, b Board, v Viewer, req StructuralRequest, digest RequestHash, objects map[ID]Object, template *nativeTemplatePlan) (StructuralAck, error) {
	op := req.Operation
	var err error
	seq := b.Revision + 1
	if _, err = tx.Exec(ctx, `INSERT INTO phara_board_operations(board_id,seq,generation,actor_id,client_id,op_id,request_sha256) VALUES($1::uuid,$2,$3,$4,$5::uuid,$6::uuid,$7)`, string(b.ID), seq, b.Generation, v.AccountID, string(op.ClientID), string(op.OpID), digest[:]); err != nil {
		return StructuralAck{}, err
	}
	results := make([]TargetResult, 0, len(req.Changes))
	for i, c := range req.Changes {
		o := objects[c.ID]
		g := o.Geometry
		if c.Action == Created {
			_, err = tx.Exec(ctx, `INSERT INTO phara_board_objects(board_id,id,parent_id,kind,revision,x,y,width,height,rotation) VALUES($1::uuid,$2::uuid,NULLIF($3,'')::uuid,$4,$5,$6,$7,$8,$9,$10)`, string(b.ID), string(o.ID), string(o.ParentID), string(o.Kind), o.Revision, g.X, g.Y, g.Width, g.Height, g.Rotation)
		} else {
			command, updateErr := tx.Exec(ctx, `UPDATE phara_board_objects SET parent_id=NULLIF($3,'')::uuid,revision=$4,x=$5,y=$6,width=$7,height=$8,rotation=$9 WHERE board_id=$1::uuid AND id=$2::uuid AND revision=$10 AND deleted_at IS NULL`, string(b.ID), string(o.ID), string(o.ParentID), o.Revision, g.X, g.Y, g.Width, g.Height, g.Rotation, c.Expected)
			err = updateErr
			if err == nil && command.RowsAffected() != 1 {
				return StructuralAck{}, ErrConflict
			}
		}
		if err != nil {
			return StructuralAck{}, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO phara_board_operation_targets(board_id,seq,position,object_id,object_revision,action) VALUES($1::uuid,$2,$3,$4::uuid,$5,$6)`, string(b.ID), seq, i+1, string(o.ID), o.Revision, string(c.Action)); err != nil {
			return StructuralAck{}, err
		}
		results = append(results, TargetResult{ID: o.ID, Revision: o.Revision, Action: c.Action})
	}
	if template != nil {
		for _, label := range template.presentation.Labels {
			if _, err = tx.Exec(ctx, `INSERT INTO phara_board_labels(board_id,object_id,label,color) VALUES($1::uuid,$2::uuid,$3,$4)`, string(b.ID), string(label.ObjectID), label.Label, string(label.Color)); err != nil {
				return StructuralAck{}, err
			}
		}
		for _, line := range template.presentation.Lines {
			if err = writePresentationLine(ctx, tx, b, PresentationChange{Entity: LineEntity, Action: Created, ID: line.ID, Line: &line}); err != nil {
				return StructuralAck{}, err
			}
			if _, err = tx.Exec(ctx, `INSERT INTO phara_board_operation_targets(board_id,seq,position,object_id,object_revision,action) VALUES($1::uuid,$2,$3,$4::uuid,1,$5)`, string(b.ID), seq, len(results)+1, string(line.ID), string(Created)); err != nil {
				return StructuralAck{}, err
			}
			results = append(results, TargetResult{ID: line.ID, Revision: 1, Action: Created})
		}
	}
	return StructuralAck{OpID: op.OpID, Generation: b.Generation, Seq: seq, Targets: results}, nil
}
