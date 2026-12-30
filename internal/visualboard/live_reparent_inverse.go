package visualboard

import (
 "context"
 "crypto/sha256"
 "encoding/json"
 "errors"

 "github.com/jackc/pgx/v5"
)

type ReparentInverseDirection string
const (
 InverseUndo ReparentInverseDirection="undo"
 InverseRedo ReparentInverseDirection="redo"
)

// A deliberately bounded same-live-client inverse of a pure leaf membership
// operation. The old request's canonical digest proves the actor's exact
// immutable receipt; an immediate board head is mandatory, so unrelated or
// ancestor structural changes cannot be overwritten. No before-state guessing,
// arbitrary client geometry, tombstone resurrection, or general history API.
type LiveReparentInverseRequest struct {
 Operation OperationIdentity
 Direction ReparentInverseDirection
 Original LiveReparentRequest
 Undo OperationIdentity // zero for Undo; exact accepted undo identity for Redo
 Confirm bool
}
func (q LiveReparentInverseRequest) Validate()error{
 if !q.Confirm||q.Original.Validate()!=nil{return ErrInvalid};o,src:=q.Operation,q.Original.Operation
 if o.Protocol!=SchemaVersion||o.BoardID!=src.BoardID||o.Generation!=src.Generation||o.ClientID!=src.ClientID||!o.OpID.Valid()||o.OpID==src.OpID||o.BaseSeq<1||o.BaseSeq>=MaxWireInteger{return ErrInvalid}
 switch q.Direction{
 case InverseUndo:
  if q.Undo!=(OperationIdentity{})||src.BaseSeq>=MaxWireInteger-1||o.BaseSeq!=src.BaseSeq+1||q.Original.ObjectExpected>=MaxWireInteger-1{return ErrInvalid}
 case InverseRedo:
  if src.BaseSeq>=MaxWireInteger-2||o.BaseSeq!=src.BaseSeq+2||q.Original.ObjectExpected>=MaxWireInteger-2||q.Undo.Protocol!=SchemaVersion||q.Undo.BoardID!=src.BoardID||q.Undo.Generation!=src.Generation||q.Undo.ClientID!=src.ClientID||q.Undo.BaseSeq!=src.BaseSeq+1||!q.Undo.OpID.Valid()||q.Undo.OpID==src.OpID||q.Undo.OpID==o.OpID{return ErrInvalid}
 default:return ErrInvalid
 };return nil
}
func liveReparentInverseDigest(q LiveReparentInverseRequest)(RequestHash,error){if e:=q.Validate();e!=nil{return RequestHash{},e};raw,e:=json.Marshal(q);if e!=nil{return RequestHash{},ErrInvalid};return RequestHash(sha256.Sum256(append([]byte("live-leaf-reparent-inverse-v1\x00"),raw...))),nil}

// This exact relation is committed by the typed request digest. The current
// schema has no enumerable source-operation relation or old-state columns, so
// this contract cannot restore arbitrary history or survive lost client state.
func verifyInverseSource(account int64,op OperationIdentity,digest RequestHash,child ID,rev int64,receipt StructuralReceipt)error{
 key:=OperationKey{AccountID:account,BoardID:op.BoardID,Generation:op.Generation,OpID:op.OpID};if e:=Retry(key,receipt.Key,digest,receipt.RequestHash);e!=nil{return e}
 if receipt.Seq!=op.BaseSeq+1||len(receipt.Targets)!=1||receipt.Targets[0]!=(TargetResult{ID:child,Revision:rev,Action:Updated}){return ErrConflict};return nil
}
func (q LiveReparentInverseRequest) reparentAt(b Board)(LiveReparentRequest,error){
 if e:=q.Validate();e!=nil{return LiveReparentRequest{},e};if b.ID!=q.Operation.BoardID||b.Generation!=q.Operation.Generation||b.Revision!=q.Operation.BaseSeq{return LiveReparentRequest{},ErrConflict}
 src:=q.Original;next:=src;next.Operation=q.Operation
 if q.Direction==InverseUndo{next.ObjectExpected=src.ObjectExpected+1;next.FromParentID,next.ToParentID=src.ToParentID,src.FromParentID;next.FromExpected,next.ToExpected=src.ToExpected,src.FromExpected}else{next.ObjectExpected=src.ObjectExpected+2}
 return next,next.Validate()
}

func (r *Repository) ApplyLiveReparentInverse(ctx context.Context,scope Scope,q LiveReparentInverseRequest,a TransformAdmission)(StructuralAck,error){
    if r==nil||r.runtime==nil||r.collaboration==nil||scope.SpaceID!=r.collaboration.board.SpaceID||!a.Session.Valid()||!a.Connection.Valid()||!a.ClientID.Valid()||q.Operation.ClientID!=a.ClientID||!validSequence(a.Participant)||a.Fence>maxTransientSequence||a.rootCreate{return StructuralAck{},ErrForbidden}
    digest,e:=liveReparentInverseDigest(q);if e!=nil{return StructuralAck{},e}
    op:=q.Operation;ctx,cancel:=context.WithTimeout(ctx,transformDecisionTimeout);defer cancel()
    var ack StructuralAck;var release func();defer func(){if release!=nil{release()}}()
    e=pgx.BeginFunc(ctx,r.db,func(tx pgx.Tx)error{
        if e:=r.lockStructuralAuthority(ctx,tx);e!=nil{return e}
        v,p,e:=r.lockScope(ctx,tx,scope);if e!=nil{return e}
        b,e:=readBoard(ctx,tx,scope.SpaceID,true);if errors.Is(e,pgx.ErrNoRows){return ErrForbidden};if e!=nil{return e}
        if b.ID!=op.BoardID||!r.boundBoardMatches(b)||!v.Human||Permissions(b,v,p)&Edit==0{return ErrForbidden}
        if b.Generation!=op.Generation||b.Generation>MaxWireInteger||b.Revision>MaxWireInteger||op.BaseSeq>b.Revision{return ErrConflict}
        admission:=CollaborationAdmission{Board:b,Viewer:v,Policy:p,Session:a.Session,Connection:a.Connection,ClientID:a.ClientID}
        stored,found,e:=readReceipt(ctx,tx,OperationKey{AccountID:v.AccountID,BoardID:b.ID,Generation:b.Generation,OpID:op.OpID});if e!=nil{return e}
        if found{release,e=r.collaboration.holdReceiptParticipant(admission,a.Participant);if e!=nil{return e};ack,e=ReplayStructuralReceipt(b,v,p,op,digest,stored);return e}
        if b.Revision>=MaxWireInteger||op.BaseSeq!=b.Revision{return ErrConflict}
        // Current actor and exact immutable original/undo receipt must match;
        // never reconstruct absent metadata or invert a foreign operation.
        originalDigest,e:=liveReparentDigest(q.Original);if e!=nil{return e}
        original,found,e:=readReceipt(ctx,tx,OperationKey{AccountID:v.AccountID,BoardID:b.ID,Generation:b.Generation,OpID:q.Original.Operation.OpID});if e!=nil{return e};if !found{return ErrConflict}
        if e=verifyInverseSource(v.AccountID,q.Original.Operation,originalDigest,q.Original.ObjectID,q.Original.ObjectExpected+1,original);e!=nil{return e}
        if q.Direction==InverseRedo{undoRequest:=LiveReparentInverseRequest{Operation:q.Undo,Direction:InverseUndo,Original:q.Original,Confirm:true};undoDigest,e:=liveReparentInverseDigest(undoRequest);if e!=nil{return e};undo,found,e:=readReceipt(ctx,tx,OperationKey{AccountID:v.AccountID,BoardID:b.ID,Generation:b.Generation,OpID:q.Undo.OpID});if e!=nil{return e};if !found{return ErrConflict};if e=verifyInverseSource(v.AccountID,q.Undo,undoDigest,q.Original.ObjectID,q.Original.ObjectExpected+2,undo);e!=nil{return e}}
        objects,e:=readObjects(ctx,tx,b);if e!=nil{return e};presentation,e:=readPresentation(ctx,tx,b);if e!=nil{return e}
        if e=validateStoredPresentation(b,objects,presentation);e!=nil{return e}
        inverse,e:=q.reparentAt(b);if e!=nil{return e};change,targets,e:=planLiveReparent(objects,inverse);if e!=nil{return e}
        current:=make([]Object,0,len(objects));for _,o:=range objects{current=append(current,o)}
        child:=objects[change.ID];child.ParentID=change.ParentID;child.Geometry=change.Geometry;child.Revision++;objects[child.ID]=child
        if e=validateStoredPresentation(b,objects,presentation);e!=nil{return e}
        release,e=r.collaboration.holdTransform(admission,a.Participant,a.Fence,op,targets,current);if e!=nil{return e}
        req:=StructuralRequest{Operation:op,Changes:[]StructuralChange{change}}
        if e=req.Validate();e!=nil{return e}
        ack,e=writeStructuralDecision(ctx,tx,b,v,req,digest,objects,nil);return e
    })
    if e!=nil{return StructuralAck{},e};return ack,nil
}
