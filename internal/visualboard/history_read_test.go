package visualboard

import (
 "encoding/json"
 "testing"
)

func TestBoardHistoryExactCurrentPageBoundAndNoPrivateFields(t *testing.T){
 b:=Board{ID:collaborationID(1),SpaceID:9,Schema:SchemaVersion,Generation:2,Revision:10};q:=HistoryRequest{BoardID:b.ID,Generation:2,Revision:10,Limit:2};entry:=func(seq int64)HistoryEntry{return HistoryEntry{Seq:seq,ActorID:7,AcceptedAt:"2026-12-30T00:00:00Z",Targets:[]TargetResult{{ID:collaborationID(2),Revision:2,Action:Updated}}}}
 page:=HistoryPage{Board:b,Entries:[]HistoryEntry{entry(10),entry(9)},NextBefore:9};if e:=page.Validate(9,q);e!=nil{t.Fatal(e)};raw,e:=json.Marshal(page);if e!=nil{t.Fatal(e)};var decoded map[string]any;if e=json.Unmarshal(raw,&decoded);e!=nil{t.Fatal(e)};if len(decoded)!=3{t.Fatal(decoded)};row:=decoded["entries"].([]any)[0].(map[string]any);if len(row)!=4||row["actorId"]!=float64(7){t.Fatal(row)};target:=row["targets"].([]any)[0].(map[string]any);if len(target)!=3{t.Fatal(target)}
 for _,mutate:=range []func(*HistoryPage){func(p *HistoryPage){p.Board.Generation--},func(p *HistoryPage){p.Board.Revision--},func(p *HistoryPage){p.NextBefore=10},func(p *HistoryPage){p.Entries[1].Seq=10},func(p *HistoryPage){p.Entries[0].ActorID=0},func(p *HistoryPage){p.Entries[0].AcceptedAt="2026-12-30T00:00:00+10:00"},func(p *HistoryPage){p.Entries[0].Targets=nil},func(p *HistoryPage){p.Entries[0].Targets=append(p.Entries[0].Targets,p.Entries[0].Targets[0])},func(p *HistoryPage){p.Entries[0].Targets[0].Action="private"}}{p:=HistoryPage{Board:b,Entries:[]HistoryEntry{entry(10),entry(9)},NextBefore:9};mutate(&p);if p.Validate(9,q)==nil{t.Fatal("malformed history page accepted")}}
 q.Before=9;page=HistoryPage{Board:b,Entries:[]HistoryEntry{entry(8),entry(7)}};if e:=page.Validate(9,q);e!=nil{t.Fatal(e)};page.Entries[0].Seq=9;if page.Validate(9,q)==nil{t.Fatal("inclusive cursor accepted")};q.Limit=MaxHistoryPage+1;if q.Validate()==nil{t.Fatal("unbounded page")}
 q=HistoryRequest{BoardID:b.ID,Generation:2,Revision:10,Limit:MaxHistoryPage};page=HistoryPage{Board:b,Entries:[]HistoryEntry{}};for i:=0;i<MaxHistoryPage;i++{v:=entry(int64(10-i));v.Targets=nil;for n:=0;n<MaxOperationTargets;n++{v.Targets=append(v.Targets,TargetResult{ID:collaborationID(n+100),Revision:MaxWireInteger,Action:Updated})};page.Entries=append(page.Entries,v)};page.NextBefore=page.Entries[len(page.Entries)-1].Seq;if e:=page.Validate(9,q);e!=nil{t.Fatal(e)};raw,e=json.Marshal(page);if e!=nil||len(raw)+1>MaxSnapshotBytes{t.Fatal("legal capped response exceeds wire bound",len(raw),e)}
}
