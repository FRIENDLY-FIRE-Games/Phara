package auth

import (
 "context"
 "crypto/sha256"
 "crypto/subtle"
 "encoding/base64"
 "encoding/json"
 "errors"
 "net/http"
 "slices"
 "strconv"

 "github.com/jackc/pgx/v5"
)

// Dormant non-root same-parent rank candidate. No production registration or
// schema migration. The existing tree parent/ACL/cycle authority is unchanged.
const siblingRankAAD = "phara-library-sibling-rank-v1"
type siblingRankPlacement struct{ node libraryTreeNode; rank int64 }
type siblingRankPage struct { Nodes []libraryTreeNode `json:"nodes"`; OrderToken string `json:"orderToken"` }
type siblingRankCommand struct{ Parent,Node,Anchor libraryTreeRef; Side,OrderToken string }
var errSiblingRankUnavailable=errors.New("sibling rank unavailable")

func siblingRankParent(ctx context.Context,tx pgx.Tx,space,account int64,editor bool,p libraryTreeRef)error{
 if !p.valid(false){return pgx.ErrNoRows};_,err:=loadVisibleTreeNode(ctx,tx,space,account,editor,p);return err
}
func loadSiblingRanks(ctx context.Context,tx pgx.Tx,space,account int64,editor bool,p libraryTreeRef)([]siblingRankPlacement,error){
 // The projection is the same existing ACL-visible tree. Rank is joined only
 // for a visible non-root actual parent; no projected-root ranking or markers.
 if err:=siblingRankParent(ctx,tx,space,account,editor,p);err!=nil{return nil,err}
 rows,err:=tx.Query(ctx,visibleLibraryTree+`SELECT `+treeNodeColumns+`,r.rank FROM tree_nodes n `+treeNodeJoin+`
 LEFT JOIN phara_tree_rank_fixture r ON r.space_id=$1 AND r.node_kind=n.kind AND r.node_id=n.id AND r.parent_kind=n.parent_kind AND r.parent_id=n.parent_id
 WHERE n.parent_kind=$4 AND n.parent_id=$5 ORDER BY r.rank NULLS LAST,n.kind,n.id LIMIT $6`,space,account,editor,p.Kind,p.ID,libraryTreePageSize+1)
 if err!=nil{return nil,err};defer rows.Close();out:=[]siblingRankPlacement{}
 for rows.Next(){var n libraryTreeNode;var rank *int64;if err=rows.Scan(&n.Kind,&n.ID,&n.Title,&n.Published,&n.ParentKind,&n.ParentID,&n.HasChildren,&n.SortKind,&n.SortTitle,&rank);err!=nil{return nil,err};if rank==nil{return nil,errSiblingRankUnavailable};out=append(out,siblingRankPlacement{n,*rank})}
 if err=rows.Err();err!=nil{return nil,err};if len(out)>libraryTreePageSize{return nil,errSiblingRankUnavailable};return out,nil
}
func siblingRankDigest(account,space int64,p libraryTreeRef,editor bool,rows []siblingRankPlacement)[32]byte{
 refs:=make([]libraryTreeRef,0,len(rows));for _,row:=range rows{refs=append(refs,libraryTreeRef{row.node.Kind,row.node.ID})}
 data,_:=json.Marshal(struct{Account,Space int64; Parent libraryTreeRef; Editor bool; Refs []libraryTreeRef}{account,space,p,editor,refs});return sha256.Sum256(data)
}
func(s *Service) siblingRankToken(account,space int64,p libraryTreeRef,editor bool,rows []siblingRankPlacement)string{
 digest:=siblingRankDigest(account,space,p,editor,rows);return base64.RawURLEncoding.EncodeToString(s.secrets.Seal(nil,nil,digest[:],[]byte(siblingRankAAD)))
}
func(s *Service) siblingRankMatches(token string,account,space int64,p libraryTreeRef,editor bool,rows []siblingRankPlacement)bool{
 if len(token)>256{return false};raw,err:=base64.RawURLEncoding.DecodeString(token);if err!=nil{return false};plain,err:=s.secrets.Open(nil,nil,raw,[]byte(siblingRankAAD));if err!=nil{return false};digest:=siblingRankDigest(account,space,p,editor,rows);return subtle.ConstantTimeCompare(plain,digest[:])==1
}
func(s *Service) siblingRankResponse(account,space int64,p libraryTreeRef,editor bool,rows []siblingRankPlacement)siblingRankPage{
 out:=siblingRankPage{Nodes:make([]libraryTreeNode,0,len(rows)),OrderToken:s.siblingRankToken(account,space,p,editor,rows)};for _,row:=range rows{out.Nodes=append(out.Nodes,row.node)};return out
}
func siblingRankError(w http.ResponseWriter,err error){if errors.Is(err,errSiblingRankUnavailable){respond(w,http.StatusConflict,map[string]string{"error":"tree-rank-unavailable"});return};libraryError(w,err)}
func(s *Service) readSiblingRank(w http.ResponseWriter,r *http.Request,account,space int64){
 if r.Header.Get("X-Phara-Account")!=strconv.FormatInt(account,10){invalidCredentials(w);return};p,err:=treeRefQuery(r);if err!=nil||!p.valid(false)||r.URL.Query().Get("after")!=""{libraryError(w,pgx.ErrNoRows);return};var out siblingRankPage
 err=s.withLibraryRole(r.Context(),account,space,false,func(tx pgx.Tx,role string)error{rows,e:=loadSiblingRanks(r.Context(),tx,space,account,role=="editor",p);if e!=nil{return e};out=s.siblingRankResponse(account,space,p,role=="editor",rows);return nil});if err!=nil{siblingRankError(w,err);return};respond(w,http.StatusOK,out)
}
func siblingRankReorder(rows []siblingRankPlacement,c siblingRankCommand)([]siblingRankPlacement,bool){
 var source *siblingRankPlacement;for i:=range rows{r:=rows[i];if (libraryTreeRef{r.node.Kind,r.node.ID})==c.Node{source=&r;break}}
 if source==nil||c.Anchor==c.Node{return nil,false};out:=make([]siblingRankPlacement,0,len(rows));found:=false
 for _,r:=range rows{ref:=libraryTreeRef{r.node.Kind,r.node.ID};if ref==c.Node{continue};if ref==c.Anchor{found=true;if c.Side=="before"{out=append(out,*source)}};out=append(out,r);if ref==c.Anchor&&c.Side=="after"{out=append(out,*source)}}
 if !found||len(out)!=len(rows){return nil,false};for i:=range out{out[i].rank=rows[i].rank};return out,true
}
func(s *Service) moveSiblingRank(w http.ResponseWriter,r *http.Request,account,space int64){
 if r.Header.Get("X-Phara-Account")!=strconv.FormatInt(account,10){invalidCredentials(w);return};var c siblingRankCommand;if !readRequest(w,r,&c){return};if !c.Parent.valid(false)||!c.Node.valid(false)||!c.Anchor.valid(false)||c.Node==c.Anchor||(c.Side!="before"&&c.Side!="after")||c.OrderToken==""{invalidLibraryInput(w,"tree-rank");return};var out siblingRankPage;ctx:=r.Context()
 err:=s.withLibraryRole(ctx,account,space,true,func(tx pgx.Tx,_ string)error{
  if e:=lockLibraryTree(ctx,tx,space);e!=nil{return e};rows,e:=loadSiblingRanks(ctx,tx,space,account,true,c.Parent);if e!=nil{return e}
  if !s.siblingRankMatches(c.OrderToken,account,space,c.Parent,true,rows){return errTreeConflict}
  next,ok:=siblingRankReorder(rows,c);if !ok{return pgx.ErrNoRows}
  // Reassign only previously visible rank slots. Hidden rows are untouched,
  // and a hidden-only change cannot invalidate a visible CAS token.
  changed:=false;for i,placement:=range next{if placement.node.Kind==rows[i].node.Kind&&placement.node.ID==rows[i].node.ID{continue};changed=true;tag,e:=tx.Exec(ctx,`UPDATE phara_tree_rank_fixture SET rank=$6 WHERE space_id=$1 AND parent_kind=$2 AND parent_id=$3 AND node_kind=$4 AND node_id=$5`,space,c.Parent.Kind,c.Parent.ID,placement.node.Kind,placement.node.ID,placement.rank);if e!=nil{return e};if tag.RowsAffected()!=1{return errTreeConflict}}
  // Check visibility/persisted ordering again before commit. No raw rank is
  // exposed, and no title/draft metadata from hidden documents is returned.
  ack,e:=loadSiblingRanks(ctx,tx,space,account,true,c.Parent);if e!=nil{return e};if !slices.EqualFunc(ack,next,func(a,b siblingRankPlacement)bool{return a.node.Kind==b.node.Kind&&a.node.ID==b.node.ID}){return errTreeConflict}
  if changed{if e:=recordAudit(ctx,tx,s.now(),auditEvent{actor:account,space:space,kind:c.Node.Kind,object:c.Node.ID,action:c.Node.Kind+".order",origin:"web"});e!=nil{return e}};out=s.siblingRankResponse(account,space,c.Parent,true,ack);return nil
 });if err!=nil{siblingRankError(w,err);return};respond(w,http.StatusOK,out)
}
