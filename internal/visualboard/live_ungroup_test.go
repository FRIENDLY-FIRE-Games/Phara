package visualboard

import (
 "errors"
 "math"
 "net/http/httptest"
 "strings"
 "testing"
)

func TestLiveManagedUngroupPoseAndExactSet(t *testing.T){
 bID:=ID("10000000-0000-4000-8000-000000000001");parent:=ID("10000000-0000-4000-8000-000000000002");a:=ID("10000000-0000-4000-8000-000000000003");z:=ID("10000000-0000-4000-8000-000000000004");group:=ID("10000000-0000-4000-8000-000000000005");line:=ID("10000000-0000-4000-8000-000000000006")
 b:=Board{ID:bID,SpaceID:1,Schema:SchemaVersion,Generation:1,Revision:7};objects:=map[ID]Object{parent:{ID:parent,BoardID:bID,Kind:Frame,Revision:3,Geometry:Geometry{X:10,Y:-40,Width:500,Height:400,Rotation:37}},group:{ID:group,BoardID:bID,ParentID:parent,Kind:Group,Revision:2,Geometry:Geometry{X:-20,Y:50,Width:200,Height:180,Rotation:-53}},a:{ID:a,BoardID:bID,ParentID:group,Kind:Sticky,Revision:3,Geometry:Geometry{X:11,Y:-8,Width:120,Height:80,Rotation:73}},z:{ID:z,BoardID:bID,ParentID:group,Kind:Shape,Revision:2,Geometry:Geometry{X:-20,Y:110,Width:50,Height:90,Rotation:-24}}}
 q:=LiveUngroupRequest{Operation:OperationIdentity{Protocol:SchemaVersion,BoardID:bID,ClientID:parent,OpID:line,Generation:1,BaseSeq:7},GroupID:group,ParentID:parent,GroupExpected:2,ParentExpected:3,Leaves:[]TargetVersion{{ID:a,Expected:3},{ID:z,Expected:2}},Confirm:true}
 digest,e:=liveUngroupDigest(q);if e!=nil{t.Fatal(e)};req,target,e:=planLiveUngroup(objects,q);if e!=nil||target.ID!=parent||target.Expected!=3||len(req.Changes)!=2||req.Changes[0].ID!=a||req.Changes[1].ID!=z{t.Fatal(req,target,e)}
 presentation:=PresentationSnapshot{Board:b,Labels:[]LabelStyle{{ObjectID:a,Label:"literal",Color:Rose}},Lines:[]VersionedLine{{Line:Line{ID:line,From:Endpoint{Anchor:&Anchor{ObjectID:a,Side:Right}},To:Endpoint{Anchor:&Anchor{ObjectID:z,Side:Left}},Color:Sky,Arrow:true},Revision:1}}};if e=validateStoredPresentation(b,objects,presentation);e!=nil{t.Fatal(e)}
 moved:=map[ID]Object{};for id,o:=range objects{moved[id]=o};for _,c:=range req.Changes{o:=moved[c.ID];o.ParentID=c.ParentID;o.Geometry=c.Geometry;o.Revision++;moved[c.ID]=o};delete(moved,group)
 if e=validateStoredPresentation(b,moved,presentation);e!=nil{t.Fatal(e)};if moved[parent]!=objects[parent]{t.Fatal("parent changed")};for _,id:=range []ID{a,z}{old,e:=reparentWorldPose(objects,id);if e!=nil{t.Fatal(e)};next,e:=reparentWorldPose(moved,id);if e!=nil{t.Fatal(e)};if math.Abs(old.x-next.x)>1e-8||math.Abs(old.y-next.y)>1e-8||math.Abs(math.Sin(old.angle)-math.Sin(next.angle))>1e-8||math.Abs(math.Cos(old.angle)-math.Cos(next.angle))>1e-8||objects[id].Geometry.Width!=moved[id].Geometry.Width||objects[id].Geometry.Height!=moved[id].Geometry.Height||moved[id].Revision!=objects[id].Revision+1{t.Fatal("pose/id/size changed",id)}}
 stale:=q;stale.GroupExpected--;if _,_,e=planLiveUngroup(objects,stale);!errors.Is(e,ErrConflict){t.Fatal(e)};other,e:=liveUngroupDigest(stale);if e!=nil||digest==other{t.Fatal("group revision omitted",e)};stale=q;stale.ParentExpected--;if _,_,e=planLiveUngroup(objects,stale);!errors.Is(e,ErrConflict){t.Fatal(e)};stale=q;stale.Leaves=[]TargetVersion{{ID:a,Expected:3}};if _,_,e=planLiveUngroup(objects,stale);!errors.Is(e,ErrConflict){t.Fatal("omitted child accepted",e)};stale=q;stale.Leaves=[]TargetVersion{{ID:a,Expected:2},{ID:z,Expected:2}};if _,_,e=planLiveUngroup(objects,stale);!errors.Is(e,ErrConflict){t.Fatal(e)}
 invalid:=q;invalid.Confirm=false;if e=invalid.Validate();!errors.Is(e,ErrInvalid){t.Fatal(e)};invalid=q;invalid.ParentID="";if e=invalid.Validate();!errors.Is(e,ErrInvalid){t.Fatal(e)};o:=objects[a];o.Kind=Frame;objects[a]=o;if _,_,e=planLiveUngroup(objects,q);!errors.Is(e,ErrForbidden){t.Fatal("subtree",e)}
}

func TestManagedGroupProvenanceExactDigest(t *testing.T){
 for _,x:=range []struct{cur,n,u,d,min,max,want int64;ok bool}{{3,2,2,2,2,3,1,true},{1,0,0,0,0,0,1,true},{3,2,2,1,2,3,0,false},{3,2,1,2,2,3,0,false},{4,2,2,2,2,4,0,false},{1,1,1,1,1,1,0,false}}{got,e:=managedGroupOriginalParent(x.cur,x.n,x.u,x.d,x.min,x.max);if x.ok&&(e!=nil||got!=x.want)||!x.ok&&!errors.Is(e,ErrConflict){t.Fatal(x,got,e)}}
 id:=func(v int)ID{return collaborationID(v)};q:=LiveGroupRequest{Operation:OperationIdentity{Protocol:SchemaVersion,BoardID:id(1),ClientID:id(2),OpID:id(3),Generation:1,BaseSeq:4},GroupID:id(4),ParentID:id(5),ParentExpected:3,Leaves:[]TargetVersion{{ID:id(6),Expected:2},{ID:id(7),Expected:1}}};digest,e:=liveGroupDigest(q);if e!=nil||managedGroupDigestMatches(q,digest[:])!=nil{t.Fatal(e)};wrong:=q;wrong.ParentExpected++;if !errors.Is(managedGroupDigestMatches(wrong,digest[:]),ErrConflict){t.Fatal("parent provenance mismatch accepted")};wrong=q;wrong.Operation.Generation++;if !errors.Is(managedGroupDigestMatches(wrong,digest[:]),ErrConflict){t.Fatal("generation mismatch accepted")};if !errors.Is(managedGroupDigestMatches(q,make([]byte,32)),ErrConflict){t.Fatal("unknown generic receipt accepted")}
}

func TestLiveManagedUngroupStrictWire(t *testing.T){
 const body=`{"action":"leaf-ungroup","boardId":"10000000-0000-4000-8000-000000000001","generation":1,"clientId":"10000000-0000-4000-8000-000000000002","connection":"10000000-0000-4000-8000-000000000003","participant":1,"fence":2,"ungroupOperation":{"protocol":1,"boardId":"10000000-0000-4000-8000-000000000001","generation":1,"baseSeq":1,"clientId":"10000000-0000-4000-8000-000000000002","opId":"10000000-0000-4000-8000-000000000004","groupId":"10000000-0000-4000-8000-000000000005","parentId":"10000000-0000-4000-8000-000000000006","parentExpectedRevision":1,"groupExpectedRevision":2,"confirm":true,"leaves":[{"id":"10000000-0000-4000-8000-000000000007","expectedRevision":1}]}}`
 decode:=func(raw string)(liveWire,int){r:=httptest.NewRequest("POST","https://fixture.test/x",strings.NewReader(raw));r.Header.Set("Content-Type","application/json");return decodeLive(httptest.NewRecorder(),r)};w,status:=decode(body);if status!=0{t.Fatal(status)};if _,e:=w.UngroupOperation.domain();e!=nil{t.Fatal(e)}
 for _,raw:=range []string{strings.Replace(body,`"expectedRevision":1`,`"expectedRevision":null`,1),strings.Replace(body,`"confirm":true,`,``,1),strings.Replace(body,`"groupExpectedRevision":2`,`"groupExpectedRevision":2,"geometry":{}`,1)}{if _,status=decode(raw);status!=400{t.Fatalf("malformed ungroup accepted: %d",status)}}
}

func TestManagedUngroupParentLeaseAndVotingGuard(t *testing.T){
 c,_,auth,objects:=collaborationFixture(t);parent,group,leaf:=objects[0].ID,objects[1].ID,objects[2].ID;objects[1].Kind=Group;objects[2].ParentID=group
 editor,host:=auth(1),auth(2);a,h:=mustJoin(t,c,editor),mustJoin(t,c,host);opened,e:=c.StartVoting(host,h,1,[]ID{group,leaf},objects);if e!=nil{t.Fatal(e)};lease:=mustAcquire(t,c,editor,a,1,[]ID{parent},objects);op:=OperationIdentity{Protocol:SchemaVersion,BoardID:editor.Board.ID,ClientID:editor.ClientID,OpID:collaborationID(100),Generation:1,BaseSeq:3};target:=TargetVersion{ID:parent,Expected:1}
 if release,e:=c.holdUngroup(editor,a,lease.Fence,op,target,group,objects);!errors.Is(e,ErrConflict)||release!=nil{t.Fatal("voted group deletion admitted",e)}
 if _,e=c.StopVoting(host,h,2,opened.Round,objects);e!=nil{t.Fatal(e)};if _,e=c.StartVoting(host,h,3,[]ID{parent,leaf},objects);e!=nil{t.Fatal(e)}
 release,e:=c.holdUngroup(editor,a,lease.Fence,op,target,group,objects);if e!=nil||release==nil{t.Fatal(e)};release()
}
