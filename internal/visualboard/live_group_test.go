package visualboard

import (
 "errors"
 "math"
 "net/http/httptest"
 "strings"
 "testing"
)

func TestLiveLeafGroupingAtomicPlan(t *testing.T){
 bID:=ID("10000000-0000-4000-8000-000000000001");parent:=ID("10000000-0000-4000-8000-000000000002");a:=ID("10000000-0000-4000-8000-000000000003");z:=ID("10000000-0000-4000-8000-000000000004");group:=ID("10000000-0000-4000-8000-000000000005");line:=ID("10000000-0000-4000-8000-000000000006")
 b:=Board{ID:bID,SpaceID:1,Schema:SchemaVersion,Generation:1,Revision:3};objects:=map[ID]Object{parent:{ID:parent,BoardID:bID,Kind:Frame,Revision:3,Geometry:Geometry{X:10,Y:-40,Width:500,Height:400,Rotation:37}},a:{ID:a,BoardID:bID,ParentID:parent,Kind:Sticky,Revision:2,Geometry:Geometry{X:11,Y:-8,Width:120,Height:80,Rotation:73}},z:{ID:z,BoardID:bID,ParentID:parent,Kind:Shape,Revision:1,Geometry:Geometry{X:-20,Y:110,Width:50,Height:90,Rotation:-24}}}
 q:=LiveGroupRequest{Operation:OperationIdentity{Protocol:SchemaVersion,BoardID:bID,ClientID:parent,OpID:line,Generation:1,BaseSeq:3},GroupID:group,ParentID:parent,ParentExpected:3,Leaves:[]TargetVersion{{ID:a,Expected:2},{ID:z,Expected:1}}}
 digest,e:=liveGroupDigest(q);if e!=nil{t.Fatal(e)};req,target,e:=planLiveGroup(objects,q);if e!=nil||target.ID!=parent||target.Expected!=3||len(req.Changes)!=3||req.Changes[0].ID!=group||req.Changes[0].Kind!=Group||req.Changes[0].Action!=Created||req.Changes[1].ID!=a||req.Changes[2].ID!=z{t.Fatal(req,target,e)}
 presentation:=PresentationSnapshot{Board:b,Labels:[]LabelStyle{{ObjectID:a,Label:"literal",Color:Rose}},Lines:[]VersionedLine{{Line:Line{ID:line,From:Endpoint{Anchor:&Anchor{ObjectID:a,Side:Right}},To:Endpoint{Anchor:&Anchor{ObjectID:z,Side:Left}},Color:Sky,Arrow:true},Revision:1}}};if e=validateStoredPresentation(b,objects,presentation);e!=nil{t.Fatal(e)}
 moved:=map[ID]Object{};for id,o:=range objects{moved[id]=o};for _,c:=range req.Changes{if c.Action==Created{moved[c.ID]=Object{ID:c.ID,BoardID:bID,ParentID:c.ParentID,Kind:c.Kind,Revision:1,Geometry:c.Geometry}}else{o:=moved[c.ID];o.ParentID=c.ParentID;o.Geometry=c.Geometry;o.Revision++;moved[c.ID]=o}}
 if e=validateStoredPresentation(b,moved,presentation);e!=nil{t.Fatal(e)};if moved[parent]!=objects[parent]{t.Fatal("parent changed")};for _,id:=range []ID{a,z}{old,e:=reparentWorldPose(objects,id);if e!=nil{t.Fatal(e)};next,e:=reparentWorldPose(moved,id);if e!=nil{t.Fatal(e)};if math.Abs(old.x-next.x)>1e-8||math.Abs(old.y-next.y)>1e-8||math.Abs(old.angle-next.angle)>1e-8||objects[id].Geometry.Width!=moved[id].Geometry.Width||objects[id].Geometry.Height!=moved[id].Geometry.Height||moved[id].Revision!=objects[id].Revision+1{t.Fatal("pose/id/size changed",id)}}
 stale:=q;stale.ParentExpected--;if _,_,e=planLiveGroup(objects,stale);!errors.Is(e,ErrConflict){t.Fatal(e)};other,e:=liveGroupDigest(stale);if e!=nil||digest==other{t.Fatal("parent revision omitted",e)}
 stale=q;stale.Leaves=[]TargetVersion{{ID:a,Expected:1},{ID:z,Expected:1}};if _,_,e=planLiveGroup(objects,stale);!errors.Is(e,ErrConflict){t.Fatal(e)}
 invalid:=q;invalid.Leaves=[]TargetVersion{{ID:z,Expected:1},{ID:a,Expected:2}};if e=invalid.Validate();!errors.Is(e,ErrInvalid){t.Fatal(e)};invalid=q;invalid.ParentID="";if e=invalid.Validate();!errors.Is(e,ErrInvalid){t.Fatal(e)};invalid=q;invalid.Leaves=[]TargetVersion{{ID:a,Expected:2},{ID:a,Expected:2}};if e=invalid.Validate();!errors.Is(e,ErrInvalid){t.Fatal(e)}
 o:=objects[a];o.Kind=Frame;objects[a]=o;if _,_,e=planLiveGroup(objects,q);!errors.Is(e,ErrForbidden){t.Fatal(e)}
}

func TestLiveLeafGroupingStrictWire(t *testing.T){
 const body=`{"action":"leaf-group","boardId":"10000000-0000-4000-8000-000000000001","generation":1,"clientId":"10000000-0000-4000-8000-000000000002","connection":"10000000-0000-4000-8000-000000000003","participant":1,"fence":2,"groupOperation":{"protocol":1,"boardId":"10000000-0000-4000-8000-000000000001","generation":1,"baseSeq":1,"clientId":"10000000-0000-4000-8000-000000000002","opId":"10000000-0000-4000-8000-000000000004","groupId":"10000000-0000-4000-8000-000000000005","parentId":"10000000-0000-4000-8000-000000000006","parentExpectedRevision":1,"leaves":[{"id":"10000000-0000-4000-8000-000000000007","expectedRevision":1},{"id":"10000000-0000-4000-8000-000000000008","expectedRevision":1}]}}`
 decode:=func(raw string)(liveWire,int){r:=httptest.NewRequest("POST","https://fixture.test/x",strings.NewReader(raw));r.Header.Set("Content-Type","application/json");return decodeLive(httptest.NewRecorder(),r)};w,status:=decode(body);if status!=0{t.Fatal(status)};if _,e:=w.GroupOperation.domain();e!=nil{t.Fatal(e)}
 for _,raw:=range []string{strings.Replace(body,`"expectedRevision":1`,`"expectedRevision":null`,1),strings.Replace(body,`"expectedRevision":1`,`"expectedRevision":1,"expectedRevision":1`,1),strings.Replace(body,`"parentExpectedRevision":1`,`"parentExpectedRevision":1,"geometry":{}`,1)}{if _,status=decode(raw);status!=400{t.Fatalf("malformed group accepted: %d",status)}}
}
