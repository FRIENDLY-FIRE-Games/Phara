package visualboard

import (
    "errors"
    "math"
    "net/http/httptest"
    "strings"
    "testing"
)

func TestLiveLeafReparentWorldPoseCAS(t *testing.T){
    boardID:=ID("10000000-0000-4000-8000-000000000001");root:=ID("10000000-0000-4000-8000-000000000002");from:=ID("10000000-0000-4000-8000-000000000003");to:=ID("10000000-0000-4000-8000-000000000004");child:=ID("10000000-0000-4000-8000-000000000005");line:=ID("10000000-0000-4000-8000-000000000006")
    b:=Board{ID:boardID,SpaceID:1,Schema:SchemaVersion,Generation:1,Revision:3}
    objects:=map[ID]Object{root:{ID:root,BoardID:boardID,Kind:Frame,Revision:1,Geometry:Geometry{X:50,Y:-60,Width:500,Height:400,Rotation:37}},from:{ID:from,BoardID:boardID,ParentID:root,Kind:Group,Revision:2,Geometry:Geometry{X:20,Y:40,Width:200,Height:150,Rotation:-41}},to:{ID:to,BoardID:boardID,Kind:Frame,Revision:3,Geometry:Geometry{X:-200,Y:300,Width:300,Height:220,Rotation:179}},child:{ID:child,BoardID:boardID,ParentID:from,Kind:Sticky,Revision:2,Geometry:Geometry{X:11,Y:-8,Width:120,Height:80,Rotation:73}}}
    q:=LiveReparentRequest{Operation:OperationIdentity{Protocol:SchemaVersion,BoardID:boardID,ClientID:root,OpID:line,Generation:1,BaseSeq:3},ObjectID:child,ObjectExpected:2,FromParentID:from,FromExpected:2,ToParentID:to,ToExpected:3}
    digest,e:=liveReparentDigest(q);if e!=nil{t.Fatal(e)}
    old,e:=reparentWorldPose(objects,child);if e!=nil{t.Fatal(e)}
    c,targets,e:=planLiveReparent(objects,q);if e!=nil||len(targets)!=2||targets[0].ID!=from||targets[1].ID!=to||c.Action!=Updated||c.ID!=child||c.ParentID!=to||c.Expected!=2{t.Fatalf("plan: %v %v %v",c,targets,e)}
    p:=PresentationSnapshot{Board:b,Labels:[]LabelStyle{{ObjectID:child,Label:"literal",Color:Rose}},Lines:[]VersionedLine{{Line:Line{ID:line,From:Endpoint{Anchor:&Anchor{ObjectID:child,Side:Right}},To:Endpoint{Anchor:&Anchor{ObjectID:to,Side:Left}},Color:Sky,Arrow:true},Revision:1}}}
    if e=validateStoredPresentation(b,objects,p);e!=nil{t.Fatal(e)}
    original:=objects[child];o:=original;o.ParentID=c.ParentID;o.Geometry=c.Geometry;o.Revision++;objects[child]=o
    after,e:=reparentWorldPose(objects,child);if e!=nil{t.Fatal(e)}
    near:=func(a,b float64)bool{return math.Abs(a-b)<1e-8};if !near(old.x,after.x)||!near(old.y,after.y)||!near(math.Sin(old.angle),math.Sin(after.angle))||!near(math.Cos(old.angle),math.Cos(after.angle))||o.Geometry.Width!=original.Geometry.Width||o.Geometry.Height!=original.Geometry.Height{t.Fatalf("world pose changed: %v %v",old,after)}
    if e=validateStoredPresentation(b,objects,p);e!=nil{t.Fatal("labels/lines no longer valid",e)}
    objects[child]=original
    stale:=q;stale.ToExpected--;if _,_,e=planLiveReparent(objects,stale);!errors.Is(e,ErrConflict){t.Fatalf("destination CAS: %v",e)};other,e:=liveReparentDigest(stale);if e!=nil||other==digest{t.Fatal("destination CAS omitted from digest",e)}
    stale=q;stale.FromExpected--;if _,_,e=planLiveReparent(objects,stale);!errors.Is(e,ErrConflict){t.Fatalf("source CAS: %v",e)}
    stale=q;stale.ObjectExpected--;if _,_,e=planLiveReparent(objects,stale);!errors.Is(e,ErrConflict){t.Fatalf("child CAS: %v",e)}
    ancestor:=q;ancestor.ToParentID=root;ancestor.ToExpected=1;_,targets,e=planLiveReparent(objects,ancestor);if e!=nil||len(targets)!=1||targets[0].ID!=root{t.Fatalf("ancestor collapsed union: %v %v",targets,e)}
    invalid:=q;invalid.ToParentID=from;if e=invalid.Validate();!errors.Is(e,ErrInvalid){t.Fatalf("same destination accepted: %v",e)}
    invalid=q;invalid.ToParentID="";if e=invalid.Validate();!errors.Is(e,ErrInvalid){t.Fatalf("root detach accepted: %v",e)}
    otherObj:=objects[to];otherObj.Kind=Shape;objects[to]=otherObj;if _,_,e=planLiveReparent(objects,q);!errors.Is(e,ErrForbidden){t.Fatalf("noncontainer destination: %v",e)}
    otherObj.Kind=Frame;objects[to]=otherObj;o=objects[child];o.Kind=Frame;objects[child]=o;if _,_,e=planLiveReparent(objects,q);!errors.Is(e,ErrForbidden){t.Fatalf("subtree reparent: %v",e)}
}

func TestLiveLeafReparentStrictWire(t *testing.T){
 const body=`{"action":"leaf-reparent","boardId":"10000000-0000-4000-8000-000000000001","generation":1,"clientId":"10000000-0000-4000-8000-000000000002","connection":"10000000-0000-4000-8000-000000000003","participant":1,"fence":2,"reparentOperation":{"protocol":1,"boardId":"10000000-0000-4000-8000-000000000001","generation":1,"baseSeq":1,"clientId":"10000000-0000-4000-8000-000000000002","opId":"10000000-0000-4000-8000-000000000004","objectId":"10000000-0000-4000-8000-000000000005","objectExpectedRevision":1,"fromParentId":"10000000-0000-4000-8000-000000000006","fromExpectedRevision":1,"toParentId":"10000000-0000-4000-8000-000000000007","toExpectedRevision":1}}`
 decode:=func(raw string)(liveWire,int){r:=httptest.NewRequest("POST","https://fixture.test/x",strings.NewReader(raw));r.Header.Set("Content-Type","application/json");return decodeLive(httptest.NewRecorder(),r)}
 w,status:=decode(body);if status!=0{t.Fatal(status)};if _,e:=w.ReparentOperation.domain();e!=nil{t.Fatal(e)}
 for _,raw:=range []string{strings.Replace(body,`"toExpectedRevision":1`,`"toExpectedRevision":null`,1),strings.Replace(body,`"fromExpectedRevision":1,`,``,1),strings.Replace(body,`"objectExpectedRevision":1`,`"objectExpectedRevision":1,"objectExpectedRevision":1`,1),strings.Replace(body,`"toExpectedRevision":1`,`"toExpectedRevision":1,"geometry":{"x":0,"y":0,"width":10,"height":10,"rotation":0}`,1)}{if _,status=decode(raw);status!=400{t.Fatalf("malformed reparent admitted: %d",status)}}
}
