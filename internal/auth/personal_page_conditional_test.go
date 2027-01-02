package auth

import (
 "net/http"
 "net/http/httptest"
 "testing"
)

func TestAuthorizedPersonalPageConditional(t *testing.T) {
 page:=navigationPreferences{VisibleTabs:[]string{"overview"},RecentSpaces:[]int64{7}}
 request:=func(account int64,path,tag string,opt bool,current any)*httptest.ResponseRecorder{
  r:=httptest.NewRequest(http.MethodGet,path,nil)
  if opt {r.Header.Set("X-Phara-Personal-Page-Cache","1")}
  if tag!="" {r.Header.Set("If-None-Match",tag)}
  w:=httptest.NewRecorder()
  respondAuthorizedPersonalPage(w,r,account,current)
  return w
 }
 path:="/api/auth/navigation"
 first:=request(7,path,"",true,page)
 tag:=first.Header().Get("ETag")
 if first.Code!=200||tag==""||first.Header().Get("Cache-Control")!="no-store" {t.Fatal("missing validator")}
 same:=request(7,path,tag,true,page)
 if same.Code!=304||same.Body.Len()!=0||same.Header().Get("ETag")!=tag {t.Fatal("exact match not empty 304")}
 for _,w:=range []*httptest.ResponseRecorder{
  request(8,path,tag,true,page),request(7,path,tag,true,navigationPreferences{VisibleTabs:[]string{},RecentSpaces:[]int64{}}),
  request(7,"/api/content-notifications",tag,true,page),request(7,"/api/content-notifications?unread=1",tag,true,page),
  request(7,path,"W/"+tag,true,page),request(7,path,"*",true,page),request(7,path,tag+", "+tag,true,page),
 } {if w.Code!=200 {t.Fatal("cross representation or invalid validator accepted")}}
 for _,w:=range []*httptest.ResponseRecorder{
  request(7,path,tag,false,page),request(7,path+"?unused=1",tag,true,page),
  request(7,"/api/content-notifications?summary=1",tag,true,page),request(7,"/api/content-notifications?unread=1&before=x",tag,true,page),
  request(7,"/api/content-notifications?unread=1&unread=1",tag,true,page),
 } {if w.Code!=200||w.Header().Get("ETag")!="" {t.Fatal("unsupported selector received cache validator")}}
}
