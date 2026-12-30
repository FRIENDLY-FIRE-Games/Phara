package visualboard

import (
    "context"
    "crypto/sha256"
    "encoding/json"
    "errors"
    "math"
    "sort"

    "github.com/jackc/pgx/v5"
)

// Move one native noncontainer child between current frame/group containers.
// This does not accept a client transform, root detach, subtree reparent,
// reference/media mutation or arbitrary same-parent geometry write.
type LiveReparentRequest struct {
    Operation OperationIdentity
    ObjectID, FromParentID, ToParentID ID
    ObjectExpected, FromExpected, ToExpected int64
}

func (q LiveReparentRequest) Validate() error {
    o:=q.Operation
    version:=func(n int64)bool{return n>0&&n<MaxWireInteger}
    if o.Protocol!=SchemaVersion||!o.BoardID.Valid()||!o.ClientID.Valid()||!o.OpID.Valid()||o.Generation<1||o.Generation>MaxWireInteger||o.BaseSeq<0||o.BaseSeq>MaxWireInteger||!q.ObjectID.Valid()||!q.FromParentID.Valid()||!q.ToParentID.Valid()||q.ObjectID==q.FromParentID||q.ObjectID==q.ToParentID||q.FromParentID==q.ToParentID||!version(q.ObjectExpected)||!version(q.FromExpected)||!version(q.ToExpected){return ErrInvalid}
    return nil
}

func liveReparentDigest(q LiveReparentRequest)(RequestHash,error){
    if e:=q.Validate();e!=nil{return RequestHash{},e}
    raw,e:=json.Marshal(q);if e!=nil{return RequestHash{},ErrInvalid}
    return RequestHash(sha256.Sum256(append([]byte("live-leaf-reparent-v1\x00"),raw...))),nil
}

type reparentPose struct{x,y,angle float64}
// Compose exactly the model's translation + local degree rotation convention.
func reparentWorldPose(objects map[ID]Object,id ID)(reparentPose,error){
    var chain [MaxDepth]Geometry;n:=0;seen:=map[ID]bool{}
    for id!="" {if n==MaxDepth||seen[id]{return reparentPose{},ErrInvalid};seen[id]=true;o,ok:=objects[id];if !ok||!o.Geometry.valid(){return reparentPose{},ErrInvalid};chain[n]=o.Geometry;n++;id=o.ParentID}
    if n==0{return reparentPose{},ErrInvalid}
    var p reparentPose
    for i:=n-1;i>=0;i--{g:=chain[i];sin,cos:=math.Sincos(p.angle);p.x,p.y=p.x+g.X*cos-g.Y*sin,p.y+g.X*sin+g.Y*cos;p.angle+=g.Rotation*math.Pi/180}
    return p,nil
}

func planLiveReparent(objects map[ID]Object,q LiveReparentRequest)(StructuralChange,[]TargetVersion,error){
    empty:=StructuralChange{}
    if e:=q.Validate();e!=nil{return empty,nil,e}
    child,ok:=objects[q.ObjectID];if !ok||child.Revision!=q.ObjectExpected||child.ParentID!=q.FromParentID{return empty,nil,ErrConflict}
    from,ok:=objects[q.FromParentID];if !ok||from.Revision!=q.FromExpected{return empty,nil,ErrConflict}
    to,ok:=objects[q.ToParentID];if !ok||to.Revision!=q.ToExpected{return empty,nil,ErrConflict}
    if child.Kind!=Sticky&&child.Kind!=Text&&child.Kind!=Shape||child.ReferenceSlot!=""||from.Kind!=Frame&&from.Kind!=Group||to.Kind!=Frame&&to.Kind!=Group{return empty,nil,ErrForbidden}
    for _,o:=range objects{if o.ParentID==child.ID{return empty,nil,ErrForbidden}}
    world,e:=reparentWorldPose(objects,child.ID);if e!=nil{return empty,nil,e};dest,e:=reparentWorldPose(objects,to.ID);if e!=nil{return empty,nil,e}
    dx,dy:=world.x-dest.x,world.y-dest.y;sin,cos:=math.Sincos(dest.angle);g:=child.Geometry
    g.X,g.Y=dx*cos+dy*sin,-dx*sin+dy*cos
    // Normalize equivalent angle into representable local [-180,180].
    g.Rotation=math.Mod((world.angle-dest.angle)*180/math.Pi,360);if g.Rotation>180{g.Rotation-=360}else if g.Rotation < -180 {g.Rotation+=360}
    if !g.valid(){return empty,nil,ErrInvalid}
    ancestor:=func(parent,child ID)bool{for depth:=0;child!=""&&depth<MaxDepth;depth++{o,ok:=objects[child];if !ok{return false};if o.ParentID==parent{return true};child=o.ParentID};return false}
    a,b:=TargetVersion{ID:from.ID,Expected:from.Revision},TargetVersion{ID:to.ID,Expected:to.Revision}
    targets:=[]TargetVersion{a,b};if ancestor(from.ID,to.ID){targets=[]TargetVersion{a}}else if ancestor(to.ID,from.ID){targets=[]TargetVersion{b}};sort.Slice(targets,func(i,j int)bool{return targets[i].ID<targets[j].ID})
    return StructuralChange{Action:Updated,ID:child.ID,Expected:child.Revision,Kind:child.Kind,ParentID:to.ID,Geometry:g},targets,nil
}

func (r *Repository) ApplyLiveReparent(ctx context.Context,scope Scope,q LiveReparentRequest,a TransformAdmission)(StructuralAck,error){
    if r==nil||r.runtime==nil||r.collaboration==nil||scope.SpaceID!=r.collaboration.board.SpaceID||!a.Session.Valid()||!a.Connection.Valid()||!a.ClientID.Valid()||q.Operation.ClientID!=a.ClientID||!validSequence(a.Participant)||a.Fence>maxTransientSequence||a.rootCreate{return StructuralAck{},ErrForbidden}
    digest,e:=liveReparentDigest(q);if e!=nil{return StructuralAck{},e}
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
        change,targets,e:=planLiveReparent(objects,q);if e!=nil{return e}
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
