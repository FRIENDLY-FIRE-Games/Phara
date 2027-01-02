package auth

import (
 "crypto/sha256"
 "encoding/base64"
 "encoding/hex"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "strconv"
 "strings"
 "testing"
)

type deltaFixtureRow struct { ID int64 `json:"id"`; Text string `json:"text"` }
type deltaFixtureBoard struct { Fields []string `json:"fields"`; Cards []deltaFixtureRow `json:"cards"` }
type deltaFixturePage struct { Role string `json:"role"`; Tasks []deltaFixtureRow `json:"tasks"`; Next *int64 `json:"next"`; Board deltaFixtureBoard `json:"board"` }
func deltaFixtureHint(p deltaFixturePage)(string,[2]map[string]string){
 lists:=[2][][]string{make([][]string,0),make([][]string,0)};var raw [2]map[string]string
 for i,group:=range [][]deltaFixtureRow{p.Tasks,p.Board.Cards}{raw[i]=map[string]string{};for _,row:=range group{b,_:=json.Marshal(row);id:=strconv.FormatInt(row.ID,10);h:=sha256.Sum256(b);lists[i]=append(lists[i],[]string{id,hex.EncodeToString(h[:])});raw[i][id]=string(b)}}
 b,_:=json.Marshal(lists);return base64.RawURLEncoding.EncodeToString(b),raw
}
func taskDeltaResponse(page deltaFixturePage,route,role,previous,hint string,opt bool)*httptest.ResponseRecorder{
 r:=httptest.NewRequest(http.MethodGet,route,nil);if opt{r.Header.Set("X-Phara-Task-Page-Cache","1")};if previous!=""{r.Header.Set("If-None-Match",previous)};if hint!=""{r.Header.Set(taskDeltaHeader,hint)};w:=httptest.NewRecorder();respondAuthorizedTaskPage(w,r,7,3,role,page);return w
}
func TestTaskPageDeltaExactAuthorizedBytesChangedRowsAndDelete(t *testing.T){
 route:="/api/spaces/3/tasks?board=1";large:=strings.Repeat("large existing <&> 🙂 ",250);old:=deltaFixturePage{Role:"editor",Tasks:[]deltaFixtureRow{{1,large},{2,"old"},{4,"remove"}},Board:deltaFixtureBoard{Fields:[]string{"number"},Cards:[]deltaFixtureRow{{1,large},{2,"old card"},{4,"remove card"}}}};next:=deltaFixturePage{Role:"reader",Tasks:[]deltaFixtureRow{{3,"new"},{1,large},{2,"changed <&>"}},Board:deltaFixtureBoard{Fields:[]string{"number","title"},Cards:[]deltaFixtureRow{{3,"new card"},{1,large},{2,"old card"}}}};hints,oldRaw:=deltaFixtureHint(old);previous:=taskDeltaResponse(old,route,"editor","","",true).Header().Get("ETag")
 same:=taskDeltaResponse(old,route,"editor",previous,hints,true);if same.Code!=304||same.Body.Len()!=0||same.Header().Get(taskDeltaHeader)!=""{t.Fatal("same exact ETag must stay 304")}
 full:=taskDeltaResponse(next,route,"reader","","",true);delta:=taskDeltaResponse(next,route,"reader",previous,hints,true);if delta.Code!=200||delta.Header().Get(taskDeltaHeader)!="1"||delta.Header().Get("ETag")!=full.Header().Get("ETag")||delta.Header().Get("Cache-Control")!="no-store"||delta.Body.Len()>=full.Body.Len(){t.Fatal("expected smaller exact current delta")}
 var wire taskDeltaWire;if json.Unmarshal(delta.Body.Bytes(),&wire)!=nil||wire.Version!=1||len(wire.Tasks)!=3||len(wire.Cards)!=3||wire.Tasks[1].ID!="1"||wire.Tasks[1].Body!=nil||wire.Tasks[2].Body==nil||wire.Cards[1].Body!=nil||wire.Cards[2].Body!=nil{t.Fatal("unexpected changed-row coverage")}
 ordered:=func(rows []taskDeltaRow,old map[string]string)string{parts:=make([]string,0,len(rows));for _,row:=range rows{if row.ID=="4"{t.Fatal("deleted row in current order")};if row.Body!=nil{parts=append(parts,*row.Body)}else{parts=append(parts,old[row.ID])}};return strings.Join(parts,",")}
 exact:=wire.Parts[0]+ordered(wire.Tasks,oldRaw[0])+wire.Parts[1]+ordered(wire.Cards,oldRaw[1])+wire.Parts[2]+"\n";if exact!=full.Body.String(){t.Fatal("delta did not reconstruct exact Go representation bytes")}
}
func TestTaskPageDeltaFailsClosedToOrdinaryFull(t *testing.T){
 route:="/api/spaces/3/tasks?board=1";old:=deltaFixturePage{Role:"reader",Tasks:[]deltaFixtureRow{{1,"old"}},Board:deltaFixtureBoard{Fields:[]string{},Cards:[]deltaFixtureRow{{1,"old"}}}};next:=deltaFixturePage{Role:"reader",Tasks:[]deltaFixtureRow{{1,"new"}},Board:deltaFixtureBoard{Fields:[]string{},Cards:[]deltaFixtureRow{{1,"new"}}}};hints,_:=deltaFixtureHint(old);prior:=taskDeltaResponse(old,route,"reader","","",true).Header().Get("ETag");full:=taskDeltaResponse(next,route,"reader","","",true)
 for _,w:=range []*httptest.ResponseRecorder{taskDeltaResponse(next,route,"reader",prior,hints,true),taskDeltaResponse(next,route,"reader",prior,"not-base64",true),taskDeltaResponse(next,route,"reader",prior,strings.Repeat("a",taskDeltaMaxHint+1),true),taskDeltaResponse(next,route,"reader","not-etag",hints,true),taskDeltaResponse(next,route,"reader","",hints,true),taskDeltaResponse(next,route+"&q=x","reader",prior,hints,true),taskDeltaResponse(next,route,"",prior,hints,true),taskDeltaResponse(next,route,"reader",prior,hints,false)}{if w.Code!=200||w.Header().Get(taskDeltaHeader)!=""||w.Body.String()!=full.Body.String(){t.Fatal("noncanonical, small or ordinary call must use full page")}}
}
