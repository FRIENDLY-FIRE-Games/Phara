package auth

import (
 "net/http"
 "phara/internal/visualboard"
 "strings"
 "testing"
)

func TestBoardHistoryHTTPCurrentBoundAccountAndNoPrivateFields(t *testing.T){
 path:="/api/spaces/9/board/history";query:="?boardId="+string(fixtureBoardID)+"&generation=1&revision=2&limit=1";mux:=func(h http.HandlerFunc)*http.ServeMux{m:=http.NewServeMux();m.HandleFunc("/api/spaces/{space}/board/history",h);return m};if w:=testBoardRequest(mux((&Service{}).boardHistoryHandler(false)),"GET",path+query,"");w.Code!=404{t.Fatal(w.Code)}
 calls:=0;var result error;handler:=mux(boardHistoryHTTP(true,fixtureOrigin,func(http.ResponseWriter,*http.Request)(browserSession,bool){return browserSession{ID:73},true},func(_ *http.Request,s visualboard.Scope,q visualboard.HistoryRequest)(visualboard.HistoryPage,error){calls++;if s.AccountID!=73||s.SpaceID!=9||q.BoardID!=fixtureBoardID||q.Generation!=1||q.Revision!=2||q.Limit!=1{t.Fatal(s,q)};if result!=nil{return visualboard.HistoryPage{},result};return visualboard.HistoryPage{Board:fixtureBoardPage(fixtureObjectID).Board,Entries:[]visualboard.HistoryEntry{{Seq:2,ActorID:73,AcceptedAt:"2026-12-30T00:00:00Z",Targets:[]visualboard.TargetResult{{ID:fixtureObjectID,Revision:2,Action:visualboard.Updated}}}},NextBefore:2},nil}));bound:=[2]string{"X-Phara-Account","73"}
 for _,bad:=range []string{"",query+"&sourceId=3",query+"&revision=2",query+"&before=0",query+"&before=3",strings.Replace(query,"limit=1","limit=5",1)}{if w:=testBoardRequest(handler,"GET",path+bad,"",bound);w.Code!=400{t.Fatalf("invalid history request %d",w.Code)}}
 if w:=testBoardRequest(handler,"GET",path+query,"",bound,[2]string{"Origin","https://foreign.invalid"});w.Code!=403{t.Fatal(w.Code)};if w:=testBoardRequest(handler,"GET",path+query,"");w.Code!=401{t.Fatal(w.Code)};if w:=testBoardRequest(handler,"GET",path+query,"",[2]string{"X-Phara-Account","74"});w.Code!=401{t.Fatal(w.Code)};if w:=testBoardRequest(handler,"POST",path+query,"",bound);w.Code!=405{t.Fatal(w.Code)};if calls!=0{t.Fatal("invalid request reached history read")}
 if w:=testBoardRequest(handler,"GET",path+query,"",bound);w.Code!=200||w.Header().Get("Cache-Control")!="no-store"||!strings.Contains(w.Body.String(),`"actorId":73`)||strings.Contains(w.Body.String(),"opId")||strings.Contains(w.Body.String(),"clientId")||strings.Contains(w.Body.String(),"request_sha256")||strings.Contains(w.Body.String(),"geometry"){t.Fatal(w.Code,w.Body.String())}
 result=visualboard.ErrForbidden;if w:=testBoardRequest(handler,"GET",path+query,"",bound);w.Code!=404||w.Body.String()!="{\"error\":\"board\"}\n"{t.Fatal(w.Code,w.Body.String())};result=visualboard.ErrConflict;if w:=testBoardRequest(handler,"GET",path+query,"",bound);w.Code!=409{t.Fatal(w.Code)}
}
