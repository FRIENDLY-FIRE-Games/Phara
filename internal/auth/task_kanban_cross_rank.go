package auth

import (
 "net/http"
 "slices"
 "strconv"

 "github.com/jackc/pgx/v5"
)

// Dormant complete-board cross-status rank. This is intentionally a separate
// command from same-column rank and uses actual versioned task workflow writes.
type kanbanCrossRankBucket struct {
 StatusID int64 `json:"statusId"`
 ExpectedRevision int64 `json:"expectedRevision"`
 Expected []kanbanRankItem `json:"expected"`
}
type kanbanCrossRankCommand struct {
 From,To kanbanCrossRankBucket
 WorkflowVersion int64 `json:"workflowVersion"`
 Source,Anchor kanbanRankItem
 Side string
}
type kanbanCrossRankResult struct {
 Source kanbanRankPage `json:"source"`
 Target kanbanRankPage `json:"target"`
 Card taskCard `json:"card"`
 WorkflowVersion int64 `json:"workflowVersion"`
}
func validKanbanCrossBucket(b kanbanCrossRankBucket)bool{
 if b.StatusID<1||b.StatusID>kanbanRankMaxRevision||b.ExpectedRevision<1||b.ExpectedRevision>=kanbanRankMaxRevision||len(b.Expected)<1||len(b.Expected)>kanbanRankLimit{return false};seen:=map[int64]bool{};for _,i:=range b.Expected{if !validKanbanRankItem(i)||seen[i.ID]{return false};seen[i.ID]=true};return true
}
func kanbanCrossBucketMatches(p kanbanRankPage,b kanbanCrossRankBucket)bool{return p.StatusID==b.StatusID&&p.Revision==b.ExpectedRevision&&slices.Equal(p.Items,b.Expected)}
func(s *Service) moveCrossKanbanRank(w http.ResponseWriter,r *http.Request,account,space int64){
 if s.tasksDisabled{http.NotFound(w,r);return};if r.Header.Get("X-Phara-Account")!=strconv.FormatInt(account,10){invalidCredentials(w);return}
 var c kanbanCrossRankCommand;if !readRequest(w,r,&c){return}
 if !validKanbanCrossBucket(c.From)||!validKanbanCrossBucket(c.To)||c.From.StatusID==c.To.StatusID||len(c.From.Expected)+len(c.To.Expected)>kanbanRankLimit||c.WorkflowVersion<1||c.WorkflowVersion>kanbanRankMaxRevision||!validKanbanRankItem(c.Source)||c.Source.Version>=kanbanRankMaxRevision||!validKanbanRankItem(c.Anchor)||c.Source.ID==c.Anchor.ID||(c.Side!="before"&&c.Side!="after"){invalidLibraryInput(w,"kanban-rank-cross");return}
 seen:=map[int64]bool{};for _,i:=range c.From.Expected{seen[i.ID]=true};for _,i:=range c.To.Expected{if seen[i.ID]{invalidLibraryInput(w,"kanban-rank-cross");return}}
 var out kanbanCrossRankResult;ctx:=r.Context()
 e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
  // Match existing policy and task lock order; no upgrade from FOR SHARE.
  var owner int64;if e:=tx.QueryRow(ctx,`SELECT owner_id FROM phara_spaces WHERE id=$1 FOR UPDATE`,space).Scan(&owner);e!=nil{return e};if e:=lockSpaceTeams(ctx,tx,space);e!=nil{return e};role,e:=libraryRole(ctx,tx,account,space);if e!=nil{return e};if role!="editor"{return errLibraryReadOnly}
  if e=kanbanRankEligible(ctx,tx,space,c.From.StatusID);e!=nil{return e};if e=kanbanRankEligible(ctx,tx,space,c.To.StatusID);e!=nil{return e}
  if _,e=tx.Exec(ctx,`SELECT id FROM phara_tasks WHERE space_id=$1 AND NOT archived ORDER BY id FOR UPDATE`,space);e!=nil{return e}
  if _,e=tx.Exec(ctx,`SELECT status_id FROM phara_kanban_rank_bucket_fixture WHERE space_id=$1 AND status_id IN($2,$3) ORDER BY status_id FOR UPDATE`,space,c.From.StatusID,c.To.StatusID);e!=nil{return e}
  workflow,e:=loadTaskWorkflowRules(ctx,tx,space);if e!=nil{return e};if workflow.Version!=c.WorkflowVersion{return errTaskConflict}
  from,_,e:=loadKanbanRank(ctx,tx,space,c.From.StatusID);if e!=nil{return e};to,_,e:=loadKanbanRank(ctx,tx,space,c.To.StatusID);if e!=nil{return e}
  if !kanbanCrossBucketMatches(from,c.From)||!kanbanCrossBucketMatches(to,c.To)||!slices.Contains(from.Items,c.Source)||!slices.Contains(to.Items,c.Anchor){return errTaskConflict}
  // Existing real task update owns transition checks, version, history,
  // notifications and field validation. Legacy trigger moves rank membership.
  status:=c.To.StatusID;card,e:=s.updateTaskRecord(ctx,tx,account,space,c.Source.ID,taskUpdateInput{Version:c.Source.Version,StatusID:&status});if e!=nil{return e}
  if card.ID!=c.Source.ID||card.StatusID!=status||card.Version!=c.Source.Version+1||card.Archived{return errTaskConflict}
  moved:=kanbanRankItem{ID:card.ID,Version:card.Version};sourceExpected:=make([]kanbanRankItem,0,len(from.Items)-1);for _,i:=range from.Items{if i!=c.Source{sourceExpected=append(sourceExpected,i)}}
  sourceAck,_,e:=loadKanbanRank(ctx,tx,space,c.From.StatusID);if e!=nil{return e};if sourceAck.Revision!=from.Revision+1||!slices.Equal(sourceAck.Items,sourceExpected){return errTaskConflict}
  appended,rows,e:=loadKanbanRank(ctx,tx,space,status);if e!=nil{return e};if appended.Revision!=to.Revision+1||!slices.Equal(appended.Items,append(slices.Clone(to.Items),moved)){return errTaskConflict}
  next,ok:=kanbanRankReorder(appended,kanbanRankCommand{StatusID:status,ExpectedRevision:appended.Revision,Expected:appended.Items,Source:moved,Anchor:c.Anchor,Side:c.Side});if !ok{return errTaskConflict}
  for i,item:=range next{if item==appended.Items[i]{continue};tag,e:=tx.Exec(ctx,`UPDATE phara_kanban_rank_fixture SET rank=$4 WHERE space_id=$1 AND status_id=$2 AND task_id=$3`,space,status,item.ID,rows[i].rank);if e!=nil{return e};if tag.RowsAffected()!=1{return errTaskConflict}}
  // Membership trigger already advanced each bucket once in this transaction;
  // the precise insertion commits atomically under those same revisions.
  targetAck,_,e:=loadKanbanRank(ctx,tx,space,status);if e!=nil{return e};if targetAck.Revision!=to.Revision+1||!slices.Equal(targetAck.Items,next){return errTaskConflict}
  sourceAck,_,e=loadKanbanRank(ctx,tx,space,c.From.StatusID);if e!=nil{return e};if sourceAck.Revision!=from.Revision+1||!slices.Equal(sourceAck.Items,sourceExpected){return errTaskConflict}
  out=kanbanCrossRankResult{Source:sourceAck,Target:targetAck,Card:card,WorkflowVersion:workflow.Version};return nil
 });if e!=nil{kanbanRankError(w,e);return};respond(w,http.StatusOK,out)
}
