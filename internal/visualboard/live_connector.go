package visualboard

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"sort"

	"github.com/jackc/pgx/v5"
)

// A live connector creation is one fresh native line with two distinct
// existing native anchors. The endpoints are read-only CAS targets, not
// mutated objects. No free points, arbitrary presentation writes or source
// reference anchors are accepted by this command.
type LiveConnectorRequest struct {
	Operation OperationIdentity
	LineID ID
	From, To Anchor
	FromExpected, ToExpected int64
	Color Color
	Arrow bool
}

func (q LiveConnectorRequest) Validate() error {
	op := q.Operation
	if op.Protocol != SchemaVersion || !op.BoardID.Valid() || !op.ClientID.Valid() || !op.OpID.Valid() || op.Generation < 1 || op.Generation > MaxWireInteger || op.BaseSeq < 0 || op.BaseSeq > MaxWireInteger || !q.LineID.Valid() || q.LineID == q.From.ObjectID || q.LineID == q.To.ObjectID || q.From.ObjectID == q.To.ObjectID || q.FromExpected < 1 || q.FromExpected >= MaxWireInteger || q.ToExpected < 1 || q.ToExpected >= MaxWireInteger || !q.Color.valid() || !validEndpointShape(Endpoint{Anchor: &q.From}) || !validEndpointShape(Endpoint{Anchor: &q.To}) {
		return ErrInvalid
	}
	return nil
}

func liveConnectorDigest(q LiveConnectorRequest) (RequestHash, error) {
	if e := q.Validate(); e != nil { return RequestHash{}, e }
	raw, e := json.Marshal(q)
	if e != nil { return RequestHash{}, ErrInvalid }
	return RequestHash(sha256.Sum256(append([]byte("live-connector-create-v1\x00"), raw...))), nil
}

// Check both endpoint versions in the locked current graph. The existing
// transform lease collapses an ancestor/descendant selection to the ancestor;
// its overlap guard protects that ancestor's descendants as well. This does
// not discard the descendant's CAS check or admit an arbitrary lease target.
func connectorLeaseVersions(objects map[ID]Object, q LiveConnectorRequest) ([]TargetVersion, error) {
	from, ok := objects[q.From.ObjectID]
	if !ok || from.Revision != q.FromExpected { return nil, ErrConflict }
	to, ok := objects[q.To.ObjectID]
	if !ok || to.Revision != q.ToExpected { return nil, ErrConflict }
	if !presentationKind(from.Kind) || !presentationKind(to.Kind) { return nil, ErrForbidden }
	ancestor := func(parent, child ID) bool {
		for depth := 0; child != "" && depth <= MaxDepth; depth++ {
			o, ok := objects[child]
			if !ok { return false }
			if o.ParentID == parent { return true }
			child = o.ParentID
		}
		return false
	}
	f := TargetVersion{ID: from.ID, Expected: from.Revision}
	t := TargetVersion{ID: to.ID, Expected: to.Revision}
	if ancestor(from.ID, to.ID) { return []TargetVersion{f}, nil }
	if ancestor(to.ID, from.ID) { return []TargetVersion{t}, nil }
	return []TargetVersion{f, t}, nil
}

// A lifecycle command may change only the style or tombstone an existing
// anchored connector. Both endpoint revisions and its own revision are CAS.
type LiveConnectorMutationRequest struct {
    Connector LiveConnectorRequest
    Action ResultAction
    Expected int64
    Confirm bool
}

func (q LiveConnectorMutationRequest) Validate() error {
    if q.Connector.Validate() != nil || q.Expected < 1 || q.Expected >= MaxWireInteger || !(q.Action == Updated && !q.Confirm || q.Action == Deleted && q.Confirm) { return ErrInvalid }
    return nil
}

func liveConnectorMutationDigest(q LiveConnectorMutationRequest) (RequestHash, error) {
    if e := q.Validate(); e != nil { return RequestHash{}, e }
    raw, e := json.Marshal(q)
    if e != nil { return RequestHash{}, ErrInvalid }
    return RequestHash(sha256.Sum256(append([]byte("live-connector-mutation-v1\x00"), raw...))), nil
}

func connectorChange(old PresentationSnapshot, q LiveConnectorMutationRequest) (PresentationChange, error) {
    for _, stored := range old.Lines {
        if stored.ID != q.Connector.LineID { continue }
        if stored.Revision != q.Expected || stored.From.Anchor == nil || stored.To.Anchor == nil || stored.From.Point != nil || stored.To.Point != nil || *stored.From.Anchor != q.Connector.From || *stored.To.Anchor != q.Connector.To { return PresentationChange{}, ErrConflict }
        change := PresentationChange{Entity: LineEntity, Action: q.Action, ID: stored.ID, Expected: stored.Revision}
        if q.Action == Deleted {
            if stored.Color != q.Connector.Color || stored.Arrow != q.Connector.Arrow { return PresentationChange{}, ErrConflict }
        } else {
            if stored.Color == q.Connector.Color && stored.Arrow == q.Connector.Arrow { return PresentationChange{}, ErrConflict }
            line := stored.Line
            line.Color, line.Arrow = q.Connector.Color, q.Connector.Arrow
            change.Line = &line
        }
        return change,nil
    }
    return PresentationChange{}, ErrConflict
}

func (r *Repository) ApplyLiveConnector(ctx context.Context, scope Scope, q LiveConnectorRequest, a TransformAdmission) (StructuralAck, error) {
    digest, e := liveConnectorDigest(q)
    if e != nil { return StructuralAck{}, e }
    return r.applyLiveConnector(ctx, scope, q, nil, nil, digest, a)
}

func (r *Repository) ApplyLiveConnectorMutation(ctx context.Context, scope Scope, q LiveConnectorMutationRequest, a TransformAdmission) (StructuralAck, error) {
    digest, e := liveConnectorMutationDigest(q)
    if e != nil { return StructuralAck{}, e }
    return r.applyLiveConnector(ctx, scope, q.Connector, &q, nil, digest, a)
}

func (r *Repository) applyLiveConnector(ctx context.Context, scope Scope, q LiveConnectorRequest, mutation *LiveConnectorMutationRequest, reanchor *LiveConnectorReanchorRequest, digest RequestHash, a TransformAdmission) (StructuralAck, error) {
	if r == nil || r.runtime == nil || r.collaboration == nil || scope.SpaceID != r.collaboration.board.SpaceID || !a.Session.Valid() || !a.Connection.Valid() || !a.ClientID.Valid() || q.Operation.ClientID != a.ClientID || !validSequence(a.Participant) || a.Fence > maxTransientSequence || a.rootCreate {
		return StructuralAck{}, ErrForbidden
	}
    var e error
	op := q.Operation
	ctx, cancel := context.WithTimeout(ctx, transformDecisionTimeout)
	defer cancel()
	var ack StructuralAck
	var release func()
	defer func(){ if release != nil { release() } }()
	e = pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if e := r.lockStructuralAuthority(ctx, tx); e != nil { return e }
		v, p, e := r.lockScope(ctx, tx, scope)
		if e != nil { return e }
		b, e := readBoard(ctx, tx, scope.SpaceID, true)
		if errors.Is(e, pgx.ErrNoRows) { return ErrForbidden }
		if e != nil { return e }
		if b.ID != op.BoardID || !r.boundBoardMatches(b) || !v.Human || Permissions(b, v, p)&Edit == 0 { return ErrForbidden }
		if b.Generation != op.Generation || b.Generation > MaxWireInteger || b.Revision > MaxWireInteger || op.BaseSeq > b.Revision { return ErrConflict }
		admission := CollaborationAdmission{Board: b, Viewer: v, Policy: p, Session: a.Session, Connection: a.Connection, ClientID: a.ClientID}
		stored, found, e := readReceipt(ctx, tx, OperationKey{AccountID: v.AccountID, BoardID: b.ID, Generation: b.Generation, OpID: op.OpID})
		if e != nil { return e }
		if found {
			release, e = r.collaboration.holdReceiptParticipant(admission, a.Participant)
			if e != nil { return e }
			ack, e = ReplayStructuralReceipt(b, v, p, op, digest, stored)
			return e
		}
		if b.Revision >= MaxWireInteger || op.BaseSeq != b.Revision { return ErrConflict }
		objects, e := readObjects(ctx, tx, b)
		if e != nil { return e }
		old, e := readPresentation(ctx, tx, b)
		if e != nil { return e }
		if e = validateStoredPresentation(b, objects, old); e != nil { return e }
		versions, e := connectorLeaseVersions(objects, q)
        if reanchor != nil { versions, e = reanchorLeaseVersions(objects,*reanchor) }
		if e != nil { return e }
        var change PresentationChange
        if mutation == nil && reanchor == nil {
            exists, e := reservedEntity(ctx, tx, b, q.LineID)
            if e != nil { return e }
            if exists { return ErrConflict }
            line := Line{ID: q.LineID, From: Endpoint{Anchor: &q.From}, To: Endpoint{Anchor: &q.To}, Color: q.Color, Arrow: q.Arrow}
            change = PresentationChange{Entity: LineEntity, Action: Created, ID: q.LineID, Expected: 0, Line: &line}
        } else if mutation != nil {
            change, e = connectorChange(old, *mutation)
            if e != nil { return e }
        } else {
            change, e = reanchorChange(old,*reanchor)
            if e != nil { return e }
        }
        req := PresentationRequest{Operation: op, Changes: []PresentationChange{change}}
		graph := make([]Object, 0, len(objects))
		for _, o := range objects { graph = append(graph, o) }
		if _, e = planPresentation(b, objects, old, req); e != nil { return e }
		release, e = r.collaboration.holdTransform(admission, a.Participant, a.Fence, op, versions, graph)
		if e != nil { return e }
		ack, e = writePresentationDecision(ctx, tx, b, v, req, digest)
		return e
	})
	if e != nil { return StructuralAck{}, e }
	return ack, nil
}

// Move exactly one existing endpoint; the old endpoints and style are part of
// the command identity, not freely replaceable attributes. The new anchor is a
// native current object, possibly a different side of the same original object.
type LiveConnectorReanchorRequest struct {
    Connector LiveConnectorRequest
    Expected int64
    End string
    New Anchor
    NewExpected int64
}

func (q LiveConnectorReanchorRequest) Validate() error {
    if q.Connector.Validate()!=nil || q.Expected<1 || q.Expected>=MaxWireInteger || q.NewExpected<1 || q.NewExpected>=MaxWireInteger || !validEndpointShape(Endpoint{Anchor:&q.New}) || q.New.ObjectID==q.Connector.LineID {return ErrInvalid}
    switch q.End {
    case "from": if q.New==q.Connector.From || q.New.ObjectID==q.Connector.To.ObjectID {return ErrInvalid}
    case "to": if q.New==q.Connector.To || q.New.ObjectID==q.Connector.From.ObjectID {return ErrInvalid}
    default: return ErrInvalid
    }
    return nil
}

func liveConnectorReanchorDigest(q LiveConnectorReanchorRequest) (RequestHash,error) {
    if e:=q.Validate();e!=nil{return RequestHash{},e}
    raw,e:=json.Marshal(q);if e!=nil{return RequestHash{},ErrInvalid}
    return RequestHash(sha256.Sum256(append([]byte("live-connector-reanchor-v1\x00"),raw...))),nil
}

func reanchorLeaseVersions(objects map[ID]Object,q LiveConnectorReanchorRequest)([]TargetVersion,error){
    all:=[]TargetVersion{{ID:q.Connector.From.ObjectID,Expected:q.Connector.FromExpected},{ID:q.Connector.To.ObjectID,Expected:q.Connector.ToExpected},{ID:q.New.ObjectID,Expected:q.NewExpected}}
    chosen:=map[ID]TargetVersion{}
    for _,v:=range all {o,ok:=objects[v.ID];if !ok||o.Revision!=v.Expected{return nil,ErrConflict};if !presentationKind(o.Kind){return nil,ErrForbidden};chosen[v.ID]=v}
    out:=make([]TargetVersion,0,len(chosen))
    for _,v:=range chosen {
        covered:=false
        for parent,depth:=objects[v.ID].ParentID,0;parent!=""&&depth<=MaxDepth;depth++ {if _,ok:=chosen[parent];ok {covered=true;break};parent=objects[parent].ParentID}
        if !covered {out=append(out,v)}
    }
    sort.Slice(out,func(i,j int)bool{return out[i].ID<out[j].ID})
    return out,nil
}

func reanchorChange(old PresentationSnapshot,q LiveConnectorReanchorRequest)(PresentationChange,error){
    for _,stored:=range old.Lines {
        if stored.ID!=q.Connector.LineID {continue}
        if stored.Revision!=q.Expected||stored.From.Anchor==nil||stored.To.Anchor==nil||stored.From.Point!=nil||stored.To.Point!=nil||*stored.From.Anchor!=q.Connector.From||*stored.To.Anchor!=q.Connector.To||stored.Color!=q.Connector.Color||stored.Arrow!=q.Connector.Arrow{return PresentationChange{},ErrConflict}
        line:=stored.Line
        if q.End=="from" {line.From=Endpoint{Anchor:&q.New}} else {line.To=Endpoint{Anchor:&q.New}}
        return PresentationChange{Entity:LineEntity,Action:Updated,ID:line.ID,Expected:stored.Revision,Line:&line},nil
    }
    return PresentationChange{},ErrConflict
}

func (r *Repository) ApplyLiveConnectorReanchor(ctx context.Context,scope Scope,q LiveConnectorReanchorRequest,a TransformAdmission)(StructuralAck,error){
    digest,e:=liveConnectorReanchorDigest(q);if e!=nil{return StructuralAck{},e}
    return r.applyLiveConnector(ctx,scope,q.Connector,nil,&q,digest,a)
}