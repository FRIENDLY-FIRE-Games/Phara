package visualboard

import (
 "context"
 "crypto/sha256"
 "encoding/json"
 "errors"
 "math"

 "github.com/jackc/pgx/v5"
)

// Ungroup only a managed nested native group, all its current native leaves,
// and its current parent. No root detach, subtree move, or generic delete.
type LiveUngroupRequest struct {
 Operation OperationIdentity
 GroupID, ParentID ID
 GroupExpected, ParentExpected int64
 Leaves []TargetVersion
 Confirm bool
}
func (q LiveUngroupRequest) Validate() error {
 o:=q.Operation;version:=func(n int64)bool{return n>0&&n<MaxWireInteger}
 if !q.Confirm||o.Protocol!=SchemaVersion||!o.BoardID.Valid()||!o.ClientID.Valid()||!o.OpID.Valid()||o.Generation<1||o.Generation>MaxWireInteger||o.BaseSeq<0||o.BaseSeq>MaxWireInteger||!q.GroupID.Valid()||!q.ParentID.Valid()||q.GroupID==q.ParentID||!version(q.GroupExpected)||!version(q.ParentExpected)||len(q.Leaves)<1||len(q.Leaves)>=MaxOperationTargets{return ErrInvalid}
 var last ID;for _,v:=range q.Leaves{if !v.ID.Valid()||v.ID<=last||v.ID==q.GroupID||v.ID==q.ParentID||!version(v.Expected){return ErrInvalid};last=v.ID};return nil
}
func liveUngroupDigest(q LiveUngroupRequest)(RequestHash,error){if e:=q.Validate();e!=nil{return RequestHash{},e};raw,e:=json.Marshal(q);if e!=nil{return RequestHash{},ErrInvalid};return RequestHash(sha256.Sum256(append([]byte("live-native-leaf-ungroup-v1\x00"),raw...))),nil}
func planLiveUngroup(objects map[ID]Object,q LiveUngroupRequest)(StructuralRequest,TargetVersion,error){
 empty:=StructuralRequest{};noTarget:=TargetVersion{};if e:=q.Validate();e!=nil{return empty,noTarget,e}
 group,ok:=objects[q.GroupID];if !ok||group.Revision!=q.GroupExpected||group.ParentID!=q.ParentID{return empty,noTarget,ErrConflict};parent,ok:=objects[q.ParentID];if !ok||parent.Revision!=q.ParentExpected{return empty,noTarget,ErrConflict};if group.Kind!=Group||group.ReferenceSlot!=""||parent.Kind!=Frame&&parent.Kind!=Group{return empty,noTarget,ErrForbidden};if !group.Geometry.valid()||!parent.Geometry.valid(){return empty,noTarget,ErrInvalid}
 chosen:=map[ID]bool{};changes:=make([]StructuralChange,0,len(q.Leaves));sg,cg:=math.Sincos(group.Geometry.Rotation*math.Pi/180)
 for _,v:=range q.Leaves{leaf,ok:=objects[v.ID];if !ok||leaf.Revision!=v.Expected||leaf.ParentID!=group.ID{return empty,noTarget,ErrConflict};if leaf.Kind!=Sticky&&leaf.Kind!=Text&&leaf.Kind!=Shape||leaf.ReferenceSlot!=""{return empty,noTarget,ErrForbidden};if !leaf.Geometry.valid(){return empty,noTarget,ErrInvalid};chosen[v.ID]=true;g:=leaf.Geometry;g.X,g.Y=group.Geometry.X+g.X*cg-g.Y*sg,group.Geometry.Y+g.X*sg+g.Y*cg;g.Rotation=math.Mod(group.Geometry.Rotation+g.Rotation,360);if g.Rotation>180{g.Rotation-=360}else if g.Rotation < -180{g.Rotation+=360};if !g.valid(){return empty,noTarget,ErrInvalid};changes=append(changes,StructuralChange{Action:Updated,ID:leaf.ID,Expected:leaf.Revision,Kind:leaf.Kind,ParentID:parent.ID,Geometry:g})}
 for _,o:=range objects{if o.ParentID==group.ID&&!chosen[o.ID]{return empty,noTarget,ErrConflict};if chosen[o.ParentID]{return empty,noTarget,ErrForbidden}}
 req:=StructuralRequest{Operation:q.Operation,Changes:changes};if e:=req.Validate();e!=nil{return empty,noTarget,e};return req,TargetVersion{ID:parent.ID,Expected:parent.Revision},nil
}

// Every parent mutation is an exact revision increment. Refuse gaps,
// duplicates, non-updates, and impossible starting revisions. No guessing.
func managedGroupOriginalParent(current,n,updates,distinct,min,max int64)(int64,error){original:=current-n;if current<1||n<0||n!=updates||n!=distinct||original<1||n==0&&(min!=0||max!=0)||n>0&&(min!=original+1||max!=current){return 0,ErrConflict};return original,nil}
func managedGroupDigestMatches(q LiveGroupRequest,stored []byte)error{if len(stored)!=32{return ErrConflict};computed,e:=liveGroupDigest(q);if e!=nil{return ErrConflict};var hash RequestHash;copy(hash[:],stored);if hash!=computed{return ErrConflict};return nil}

// Prove the group's immutable creation operation was the specific native
// grouping command, not a template, generic fixture, or unknown operation.
// Derive the original parent CAS from contiguous subsequent parent receipts;
// a missing/foreign generation, ambiguity, or malformed history fails closed.
func verifyManagedGroup(ctx context.Context,tx pgx.Tx,b Board,q LiveUngroupRequest)error{
 var seq,count int64;var client,op string;var digest []byte
 e:=tx.QueryRow(ctx,`SELECT o.seq,o.client_id::text,o.op_id::text,o.request_sha256,count(*) OVER () FROM phara_board_operations o JOIN phara_board_operation_targets t ON o.board_id=t.board_id AND o.seq=t.seq WHERE o.board_id=$1::uuid AND o.generation=$2 AND t.object_id=$3::uuid AND t.action='created' AND t.object_revision=1 LIMIT 1`,string(b.ID),b.Generation,string(q.GroupID)).Scan(&seq,&client,&op,&digest,&count)
 if errors.Is(e,pgx.ErrNoRows){return ErrConflict};if e!=nil{return e};if count!=1||seq<1||seq>b.Revision||len(digest)!=32{return ErrConflict}
 var n,updates,distinct,min,max int64
 e=tx.QueryRow(ctx,`SELECT count(*),count(*) FILTER(WHERE t.action='updated'),count(DISTINCT t.object_revision),COALESCE(min(t.object_revision),0),COALESCE(max(t.object_revision),0) FROM phara_board_operation_targets t JOIN phara_board_operations o ON o.board_id=t.board_id AND o.seq=t.seq WHERE t.board_id=$1::uuid AND o.generation=$2 AND t.object_id=$3::uuid AND t.seq>$4`,string(b.ID),b.Generation,string(q.ParentID),seq).Scan(&n,&updates,&distinct,&min,&max);if e!=nil{return e}
 originalExpected,e:=managedGroupOriginalParent(q.ParentExpected,n,updates,distinct,min,max);if e!=nil{return e}
 original:=LiveGroupRequest{Operation:OperationIdentity{Protocol:SchemaVersion,BoardID:b.ID,ClientID:ID(client),OpID:ID(op),Generation:b.Generation,BaseSeq:seq-1},GroupID:q.GroupID,ParentID:q.ParentID,ParentExpected:originalExpected}
 rows,e:=tx.Query(ctx,`SELECT position,object_id::text,object_revision,action FROM phara_board_operation_targets WHERE board_id=$1::uuid AND seq=$2 ORDER BY position LIMIT $3`,string(b.ID),seq,MaxOperationTargets+1);if e!=nil{return e};defer rows.Close();position:=0
 for rows.Next(){var p int;var id,action string;var rev int64;if e=rows.Scan(&p,&id,&rev,&action);e!=nil{return e};position++;if p!=position||position>MaxOperationTargets{return ErrConflict};if p==1{if ID(id)!=q.GroupID||action!=string(Created)||rev!=1{return ErrConflict}}else{if action!=string(Updated)||rev<2{return ErrConflict};original.Leaves=append(original.Leaves,TargetVersion{ID:ID(id),Expected:rev-1})}}
 if e=rows.Err();e!=nil{return e};if position<3{return ErrConflict};return managedGroupDigestMatches(original,digest)
}

// Dedicated mixed receipt only. All live children were checked in plan and
// are moved first, then the existing strict dependency guard (also historical
// children/lines/comments/refs/templates) must find the group completely blank.
// No label deletion, hard delete, recursive update, or generic writer change.
func writeUngroupDecision(ctx context.Context,tx pgx.Tx,b Board,v Viewer,q LiveUngroupRequest,req StructuralRequest,digest RequestHash,objects map[ID]Object)(StructuralAck,error){
 op:=q.Operation;seq:=b.Revision+1
 if _,e:=tx.Exec(ctx,`INSERT INTO phara_board_operations(board_id,seq,generation,actor_id,client_id,op_id,request_sha256) VALUES($1::uuid,$2,$3,$4,$5::uuid,$6::uuid,$7)`,string(b.ID),seq,b.Generation,v.AccountID,string(op.ClientID),string(op.OpID),digest[:]);e!=nil{return StructuralAck{},e}
 results:=make([]TargetResult,0,len(req.Changes)+1)
 for i,c:=range req.Changes{o:=objects[c.ID];g:=o.Geometry;command,e:=tx.Exec(ctx,`UPDATE phara_board_objects SET parent_id=$3::uuid,revision=$4,x=$5,y=$6,width=$7,height=$8,rotation=$9 WHERE board_id=$1::uuid AND id=$2::uuid AND revision=$10 AND parent_id=$11::uuid AND kind=$12 AND deleted_at IS NULL`,string(b.ID),string(o.ID),string(o.ParentID),o.Revision,g.X,g.Y,g.Width,g.Height,g.Rotation,c.Expected,string(q.GroupID),string(c.Kind));if e!=nil{return StructuralAck{},e};if command.RowsAffected()!=1{return StructuralAck{},ErrConflict};if _,e=tx.Exec(ctx,`INSERT INTO phara_board_operation_targets(board_id,seq,position,object_id,object_revision,action) VALUES($1::uuid,$2,$3,$4::uuid,$5,'updated')`,string(b.ID),seq,i+1,string(o.ID),o.Revision);e!=nil{return StructuralAck{},e};results=append(results,TargetResult{ID:o.ID,Revision:o.Revision,Action:Updated})}
 if e:=lockBlankRootDependencies(ctx,tx,b,q.GroupID);e!=nil{return StructuralAck{},e}
 command,e:=tx.Exec(ctx,`UPDATE phara_board_objects SET deleted_at=now(),revision=$3 WHERE board_id=$1::uuid AND id=$2::uuid AND revision=$4 AND parent_id=$5::uuid AND kind='group' AND deleted_at IS NULL`,string(b.ID),string(q.GroupID),q.GroupExpected+1,q.GroupExpected,string(q.ParentID));if e!=nil{return StructuralAck{},e};if command.RowsAffected()!=1{return StructuralAck{},ErrConflict}
 if _,e=tx.Exec(ctx,`INSERT INTO phara_board_operation_targets(board_id,seq,position,object_id,object_revision,action) VALUES($1::uuid,$2,$3,$4::uuid,$5,'deleted')`,string(b.ID),seq,len(results)+1,string(q.GroupID),q.GroupExpected+1);e!=nil{return StructuralAck{},e};results=append(results,TargetResult{ID:q.GroupID,Revision:q.GroupExpected+1,Action:Deleted});return StructuralAck{OpID:op.OpID,Generation:b.Generation,Seq:seq,Targets:results},nil
}

func (r *Repository) ApplyLiveUngroup(ctx context.Context,scope Scope,q LiveUngroupRequest,a TransformAdmission)(StructuralAck,error){
    if r==nil||r.runtime==nil||r.collaboration==nil||scope.SpaceID!=r.collaboration.board.SpaceID||!a.Session.Valid()||!a.Connection.Valid()||!a.ClientID.Valid()||q.Operation.ClientID!=a.ClientID||!validSequence(a.Participant)||a.Fence>maxTransientSequence||a.rootCreate{return StructuralAck{},ErrForbidden}
    digest,e:=liveUngroupDigest(q);if e!=nil{return StructuralAck{},e}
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
        req,target,e:=planLiveUngroup(objects,q);if e!=nil{return e}
        if e=verifyManagedGroup(ctx,tx,b,q);e!=nil{return e}
        current:=make([]Object,0,len(objects));for _,o:=range objects{current=append(current,o)}
        for _,c:=range req.Changes{o:=objects[c.ID];o.ParentID=c.ParentID;o.Geometry=c.Geometry;o.Revision++;objects[c.ID]=o}
        delete(objects,q.GroupID)
        if e=validateStoredPresentation(b,objects,presentation);e!=nil{return e}
        release,e=r.collaboration.holdUngroup(admission,a.Participant,a.Fence,op,target,q.GroupID,current);if e!=nil{return e}
        ack,e=writeUngroupDecision(ctx,tx,b,v,q,req,digest,objects);return e
    })
    if e!=nil{return StructuralAck{},e};return ack,nil
}
