package auth

import (
 "net/http"
 "slices"
 "strconv"

 "github.com/jackc/pgx/v5"
)

// Dormant complete non-root to non-root ranked reparenting. This handler is
// deliberately not registered in production, and invokes the exact existing
// hierarchy/domain operation while holding its original policy and tree locks.
type treeCrossRankCommand struct {
 Node, ExpectedParent, Parent, Anchor libraryTreeRef
 SourceOrderToken, TargetOrderToken, Side string
}
type treeCrossRankResult struct {
 Source siblingRankPage `json:"source"`
 Target siblingRankPage `json:"target"`
 Node libraryTreeNode `json:"node"`
}
func treeRankRefs(rows []siblingRankPlacement) []libraryTreeRef {
 refs:=make([]libraryTreeRef,0,len(rows));for _,row:=range rows {refs=append(refs,libraryTreeRef{row.node.Kind,row.node.ID})};return refs
}
func(s *Service) moveCrossSiblingRank(w http.ResponseWriter,r *http.Request,account,space int64){
 if r.Header.Get("X-Phara-Account")!=strconv.FormatInt(account,10){invalidCredentials(w);return}
 var c treeCrossRankCommand;if !readRequest(w,r,&c){return}
 if !c.Node.valid(false)||!c.ExpectedParent.valid(false)||!c.Parent.valid(false)||!c.Anchor.valid(false)||c.ExpectedParent==c.Parent||c.Node==c.Anchor||c.SourceOrderToken==""||c.TargetOrderToken==""||(c.Side!="before"&&c.Side!="after"){invalidLibraryInput(w,"tree-rank-cross");return}
 var out treeCrossRankResult;ctx:=r.Context()
 err:=s.withLibraryRole(ctx,account,space,true,func(tx pgx.Tx,_ string)error{
  if e:=lockLibraryTree(ctx,tx,space);e!=nil{return e}
  source,e:=loadSiblingRanks(ctx,tx,space,account,true,c.ExpectedParent);if e!=nil{return e}
  dest,e:=loadSiblingRanks(ctx,tx,space,account,true,c.Parent);if e!=nil{return e}
  if !s.siblingRankMatches(c.SourceOrderToken,account,space,c.ExpectedParent,true,source)||!s.siblingRankMatches(c.TargetOrderToken,account,space,c.Parent,true,dest){return errTreeConflict}
  sourceRefs,targetRefs:=treeRankRefs(source),treeRankRefs(dest)
  if !slices.Contains(sourceRefs,c.Node)||!slices.Contains(targetRefs,c.Anchor)||slices.Contains(targetRefs,c.Node){return pgx.ErrNoRows}
  if len(dest)>=libraryTreePageSize{return errSiblingRankUnavailable}
  // Use one existing move, preserving mixed ancestry, ACL, subtree, links and
  // audit. The staged legacy trigger appends the placement in the destination.
  node,e:=s.moveLibraryTreeNodeLocked(ctx,tx,account,space,libraryTreeMoveCommand{Node:c.Node,ExpectedParent:c.ExpectedParent,Parent:c.Parent});if e!=nil{return e}
  if (libraryTreeRef{node.ParentKind,node.ParentID})!=c.Parent{return errTreeConflict}
  sourceExpected:=make([]libraryTreeRef,0,len(sourceRefs)-1);for _,ref:=range sourceRefs{if ref!=c.Node{sourceExpected=append(sourceExpected,ref)}}
  sourceAck,e:=loadSiblingRanks(ctx,tx,space,account,true,c.ExpectedParent);if e!=nil{return e};if !slices.Equal(treeRankRefs(sourceAck),sourceExpected){return errTreeConflict}
  appended,e:=loadSiblingRanks(ctx,tx,space,account,true,c.Parent);if e!=nil{return e}
  expectedAppend:=append(slices.Clone(targetRefs),c.Node);if !slices.Equal(treeRankRefs(appended),expectedAppend){return errTreeConflict}
  next,ok:=siblingRankReorder(appended,siblingRankCommand{Parent:c.Parent,Node:c.Node,Anchor:c.Anchor,Side:c.Side});if !ok{return errTreeConflict}
  for i,placement:=range next {if placement.node.Kind==appended[i].node.Kind&&placement.node.ID==appended[i].node.ID{continue};tag,e:=tx.Exec(ctx,`UPDATE phara_tree_rank_fixture SET rank=$6 WHERE space_id=$1 AND parent_kind=$2 AND parent_id=$3 AND node_kind=$4 AND node_id=$5`,space,c.Parent.Kind,c.Parent.ID,placement.node.Kind,placement.node.ID,placement.rank);if e!=nil{return e};if tag.RowsAffected()!=1{return errTreeConflict}}
  targetAck,e:=loadSiblingRanks(ctx,tx,space,account,true,c.Parent);if e!=nil{return e};if !slices.Equal(treeRankRefs(targetAck),treeRankRefs(next)){return errTreeConflict}
  // Recheck both authorized orders immediately before commit. No raw rank,
  // hidden slot or parent identity is returned, and a single audit event came
  // from the original move operation; rollback protects it and the hierarchy.
  sourceAck,e=loadSiblingRanks(ctx,tx,space,account,true,c.ExpectedParent);if e!=nil{return e};if !slices.Equal(treeRankRefs(sourceAck),sourceExpected){return errTreeConflict}
  out=treeCrossRankResult{Source:s.siblingRankResponse(account,space,c.ExpectedParent,true,sourceAck),Target:s.siblingRankResponse(account,space,c.Parent,true,targetAck),Node:node};return nil
 });if err!=nil{siblingRankError(w,err);return};respond(w,http.StatusOK,out)
}
