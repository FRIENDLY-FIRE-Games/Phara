package auth

import (
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "fmt"
 "net/http"
)

// Only exact, current authorized personal representations may use this writer.
// The ordinary handler resolves account, visible rows and complete current ACL
// first. An ETag is never a grant and never permits a skipped query.
func respondAuthorizedPersonalPage(w http.ResponseWriter, r *http.Request, accountID int64, page any) {
 const ns = "phara-personal-page-v1"
 path, query := r.URL.EscapedPath(), r.URL.RawQuery
 allowed := path == "/api/auth/navigation" && query == "" ||
  path == "/api/content-notifications" && (query == "" || query == "unread=1")
 const header = "X-Phara-Personal-Page-Cache"
 if !allowed || r.Method != http.MethodGet || accountID < 1 ||
  len(r.Header.Values(header)) != 1 || r.Header.Get(header) != "1" {
  respond(w,http.StatusOK,page)
  return
 }
 raw, err := json.Marshal(page)
 if err != nil || len(raw)>1<<20 { respond(w,http.StatusOK,page); return }
 h:=sha256.New()
 fmt.Fprintf(h,"%s\x00%d\x00%s\x00%s\x00",ns,accountID,path,query)
 _,_ = h.Write(raw)
 tag := `"`+ns+`-`+hex.EncodeToString(h.Sum(nil))+`"`
 w.Header().Set("Cache-Control","no-store")
 w.Header().Set("Content-Type","application/json")
 w.Header().Set("X-Content-Type-Options","nosniff")
 w.Header().Set("ETag",tag)
 if candidates:=r.Header.Values("If-None-Match");len(candidates)==1&&candidates[0]==tag {
  w.WriteHeader(http.StatusNotModified);return
 }
 w.WriteHeader(http.StatusOK)
 _,_=w.Write(append(raw,'\n'))
}
