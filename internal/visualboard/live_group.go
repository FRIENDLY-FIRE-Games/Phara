package visualboard

import (
    "context"
    "crypto/sha256"
    "encoding/json"
    "errors"
    "math"

    "github.com/jackc/pgx/v5"
)

// Group only explicit same-parent native leaves under an existing container.
// A fresh group and all affected leaves share one structural receipt. No new
// generic writer, root grouping, subtree movement, or deletion is authorized.
type LiveGroupRequest struct {
    Operation OperationIdentity
    GroupID, ParentID ID
    ParentExpected int64
    Leaves []TargetVersion // canonical strictly increasing IDs and exact CAS
}

func (q LiveGroupRequest) Validate() error {
    o:=q.Operation
    version:=func(n int64)bool{return n>0&&n<MaxWireInteger}
    if o.Protocol!=SchemaVersion||!o.BoardID.Valid()||!o.ClientID.Valid()||!o.OpID.Valid()||o.Generation<1||o.Generation>MaxWireInteger||o.BaseSeq<0||o.BaseSeq>MaxWireInteger||!q.GroupID.Valid()||!q.ParentID.Valid()||q.GroupID==q.ParentID||!version(q.ParentExpected)||len(q.Leaves)<2||len(q.Leaves)>=MaxOperationTargets{return ErrInvalid}
    var last ID
    for _,v:=range q.Leaves{if !v.ID.Valid()||v.ID<=last||v.ID==q.GroupID||v.ID==q.ParentID||!version(v.Expected){return ErrInvalid};last=v.ID}
    return nil
}
func liveGroupDigest(q LiveGroupRequest)(RequestHash,error){
    if e:=q.Validate();e!=nil{return RequestHash{},e};raw,e:=json.Marshal(q);if e!=nil{return RequestHash{},ErrInvalid};return RequestHash(sha256.Sum256(append([]byte("live-native-leaf-group-v1\x00"),raw...))),nil
}

func planLiveGroup(objects map[ID]Object,q LiveGroupRequest)(StructuralRequest,TargetVersion,error){
    empty:=StructuralRequest{};noTarget:=TargetVersion{}
    if e:=q.Validate();e!=nil{return empty,noTarget,e}
    parent,ok:=objects[q.ParentID];if !ok||parent.Revision!=q.ParentExpected{return empty,noTarget,ErrConflict};if parent.Kind!=Frame&&parent.Kind!=Group{return empty,noTarget,ErrForbidden}
    if _,ok=objects[q.GroupID];ok{return empty,noTarget,ErrConflict}
    selected:=make(map[ID]bool,len(q.Leaves));minX,minY,maxX,maxY:=math.Inf(1),math.Inf(1),math.Inf(-1),math.Inf(-1)
    for _,v:=range q.Leaves{
        leaf,ok:=objects[v.ID];if !ok||leaf.Revision!=v.Expected||leaf.ParentID!=parent.ID{return empty,noTarget,ErrConflict};if leaf.Kind!=Sticky&&leaf.Kind!=Text&&leaf.Kind!=Shape||leaf.ReferenceSlot!=""{return empty,noTarget,ErrForbidden};if !leaf.Geometry.valid(){return empty,noTarget,ErrInvalid};selected[v.ID]=true
        g:=leaf.Geometry;sin,cos:=math.Sincos(g.Rotation*math.Pi/180)
        for _,p:=range [4][2]float64{{0,0},{g.Width,0},{0,g.Height},{g.Width,g.Height}}{x,y:=g.X+p[0]*cos-p[1]*sin,g.Y+p[0]*sin+p[1]*cos;minX,minY,maxX,maxY=math.Min(minX,x),math.Min(minY,y),math.Max(maxX,x),math.Max(maxY,y)}
    }
    for _,o:=range objects{if selected[o.ParentID]{return empty,noTarget,ErrForbidden}}
    group:=Geometry{X:minX,Y:minY,Width:maxX-minX,Height:maxY-minY};if !group.valid(){return empty,noTarget,ErrInvalid}
    changes:=[]StructuralChange{{Action:Created,ID:q.GroupID,Kind:Group,ParentID:parent.ID,Geometry:group}}
    for _,v:=range q.Leaves{o:=objects[v.ID];g:=o.Geometry;g.X-=group.X;g.Y-=group.Y;if !g.valid(){return empty,noTarget,ErrInvalid};changes=append(changes,StructuralChange{Action:Updated,ID:o.ID,Expected:o.Revision,Kind:o.Kind,ParentID:q.GroupID,Geometry:g})}
    req:=StructuralRequest{Operation:q.Operation,Changes:changes};if e:=req.Validate();e!=nil{return empty,noTarget,e}
    return req,TargetVersion{ID:parent.ID,Expected:parent.Revision},nil
}

func (r *Repository) ApplyLiveGroup(ctx context.Context,scope Scope,q LiveGroupRequest,a TransformAdmission)(StructuralAck,error){
    if r==nil||r.runtime==nil||r.collaboration==nil||scope.SpaceID!=r.collaboration.board.SpaceID||!a.Session.Valid()||!a.Connection.Valid()||!a.ClientID.Valid()||q.Operation.ClientID!=a.ClientID||!validSequence(a.Participant)||a.Fence>maxTransientSequence||a.rootCreate{return StructuralAck{},ErrForbidden}
    digest,e:=liveGroupDigest(q);if e!=nil{return StructuralAck{},e}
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
        objects,e:=readObjects(ctx,tx,b);if e!=nil{return e};presentation,e:=readPresentation(ctx,tx,b);if e!=nil{return e}
        if e=validateStoredPresentation(b,objects,presentation);e!=nil{return e}
        req,target,e:=planLiveGroup(objects,q);if e!=nil{return e}
        taken,e:=reservedEntity(ctx,tx,b,q.GroupID);if e!=nil{return e};if taken{return ErrConflict}
        current:=make([]Object,0,len(objects));for _,o:=range objects{current=append(current,o)}
        for _,c:=range req.Changes {if c.Action==Created{objects[c.ID]=Object{ID:c.ID,BoardID:b.ID,ParentID:c.ParentID,Kind:c.Kind,Revision:1,Geometry:c.Geometry}}else{o:=objects[c.ID];o.ParentID=c.ParentID;o.Geometry=c.Geometry;o.Revision++;objects[c.ID]=o}}
        if e=validateStoredPresentation(b,objects,presentation);e!=nil{return e}
        release,e=r.collaboration.holdTransform(admission,a.Participant,a.Fence,op,[]TargetVersion{target},current);if e!=nil{return e}
        ack,e=writeStructuralDecision(ctx,tx,b,v,req,digest,objects,nil);return e
    })
    if e!=nil{return StructuralAck{},e};return ack,nil
}
