package auth

import (
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
)
func TestAuthorizedTreeRootPageConditional(t *testing.T){
 root:="/api/spaces/7/library/tree?kind=root"
 get:=func(route,tag string,account int64,role,title string)*httptest.ResponseRecorder{
  r:=httptest.NewRequest(http.MethodGet,route,nil);r.Header.Set("X-Phara-Tree-Page-Cache","1");if tag!=""{r.Header.Set("If-None-Match",tag)}
  w:=httptest.NewRecorder();respondAuthorizedTreePage(w,r,account,7,role,map[string]any{"nodes":[]any{map[string]any{"title":title}},"next":nil});return w
 }
 first:=get(root,"",7,"reader","first");tag:=first.Header().Get("ETag")
 if first.Code!=200||!strings.HasPrefix(tag,`"phara-tree-page-v1-`)||first.Header().Get("Cache-Control")!="no-store"{t.Fatal("missing current root tag")}
 matched:=get(root,tag,7,"reader","first");if matched.Code!=304||matched.Body.Len()!=0||matched.Header().Get("ETag")!=tag{t.Fatal("wrong 304")}
 for _,w:=range []*httptest.ResponseRecorder{get(root,tag,8,"reader","first"),get(root,tag,7,"editor","first"),get(root,tag,7,"reader","changed")}{if w.Code!=200||w.Header().Get("ETag")==tag{t.Fatal("cross-scope or changed tree reused")}}
 for _,route:=range []string{"/api/spaces/7/library/tree","/api/spaces/7/library/tree?kind=root&kind=root","/api/spaces/7/library/tree?kind=root&after=x","/api/spaces/7/library/tree?kind=folder&id=2","/api/spaces/8/library/tree?kind=root"}{w:=get(route,tag,7,"reader","first");if w.Code!=200||w.Header().Get("ETag")!=""{t.Fatal("noncanonical tree request cache tagged",route)}}
}