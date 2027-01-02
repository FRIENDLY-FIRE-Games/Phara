package auth

import (
 "fmt"
 "net/http"
)

// Only the already-authorized canonical root first page is eligible for a
// strong representation validator. Branches/cursors remain ordinary reads.
func respondAuthorizedTreePage(w http.ResponseWriter,r *http.Request,accountID,spaceID int64,role string,page any){
 if r.URL.EscapedPath()!=fmt.Sprintf("/api/spaces/%d/library/tree",spaceID)||r.URL.RawQuery!="kind=root"{
  respond(w,http.StatusOK,page);return
 }
 respondAuthorizedScopedPage(w,r,accountID,spaceID,role,page,"X-Phara-Tree-Page-Cache","phara-tree-page-v1")
}