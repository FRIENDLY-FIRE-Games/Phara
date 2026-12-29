package auth

import (
 "context"
 "errors"
 "net/http"
 "slices"
 "strconv"

 "github.com/jackc/pgx/v5"
)

// Dormant same-column Kanban placement. Not registered, no production schema.
const kanbanRankLimit=50
const kanbanRankMaxRevision int64=9007199254740991
var errKanbanRankUnavailable=errors.New("kanban rank unavailable")
type kanbanRankItem struct{ ID int64 `json:"id"`; Version int64 `json:"version"` }
type kanbanRankRow struct{ item kanbanRankItem; rank int64 }
type kanbanRankPage struct{ StatusID int64 `json:"statusId"`; Revision int64 `json:"revision"`; Items []kanbanRankItem `json:"items"` }
type kanbanRankCommand struct{ StatusID int64 `json:"statusId"`; ExpectedRevision int64 `json:"expectedRevision"`; Expected []kanbanRankItem `json:"expected"`; Source,Anchor kanbanRankItem; Side string }
func kanbanRankEligible(ctx context.Context,tx pgx.Tx,space,status int64)error{
 // A board is eligible only when its whole active unfiltered task set fits
 // the existing single 50-card page and every active task has a live status.
 var eligible bool;err:=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM phara_task_statuses WHERE space_id=$1 AND id=$2 AND archived_at IS NULL) AND
 (SELECT count(*) FROM (SELECT 1 FROM phara_tasks WHERE space_id=$1 AND NOT archived LIMIT 51) active)<=50 AND
 NOT EXISTS(SELECT 1 FROM phara_tasks t JOIN phara_task_statuses s ON s.space_id=t.space_id AND s.id=t.status_id WHERE t.space_id=$1 AND NOT t.archived AND s.archived_at IS NOT NULL)`,space,status).Scan(&eligible)
 if err!=nil{return err};if !eligible{return errKanbanRankUnavailable};return nil
}
func loadKanbanRank(ctx context.Context,tx pgx.Tx,space,status int64)(kanbanRankPage,[]kanbanRankRow,error){
 p:=kanbanRankPage{StatusID:status,Items:[]kanbanRankItem{}};if e:=kanbanRankEligible(ctx,tx,space,status);e!=nil{return p,nil,e}
 if e:=tx.QueryRow(ctx,`SELECT revision FROM phara_kanban_rank_bucket_fixture WHERE space_id=$1 AND status_id=$2`,space,status).Scan(&p.Revision);e!=nil{return p,nil,e}
 rows,e:=tx.Query(ctx,`SELECT t.id,t.version,r.rank FROM phara_tasks t LEFT JOIN phara_kanban_rank_fixture r ON r.task_id=t.id AND r.space_id=t.space_id AND r.status_id=t.status_id WHERE t.space_id=$1 AND t.status_id=$2 AND NOT t.archived ORDER BY r.rank NULLS LAST,t.id LIMIT 51`,space,status);if e!=nil{return p,nil,e};defer rows.Close();out:=[]kanbanRankRow{}
 for rows.Next(){var item kanbanRankItem;var rank *int64;if e=rows.Scan(&item.ID,&item.Version,&rank);e!=nil{return p,nil,e};if rank==nil{return p,nil,errKanbanRankUnavailable};out=append(out,kanbanRankRow{item,*rank});p.Items=append(p.Items,item)}
 if e=rows.Err();e!=nil{return p,nil,e};if len(out)>kanbanRankLimit{return p,nil,errKanbanRankUnavailable};return p,out,nil
}
func kanbanRankError(w http.ResponseWriter,e error){if errors.Is(e,errKanbanRankUnavailable){respond(w,http.StatusConflict,map[string]string{"error":"kanban-rank-unavailable"});return};taskError(w,e)}
func(s *Service) readKanbanRank(w http.ResponseWriter,r *http.Request,account,space int64){
 if s.tasksDisabled{http.NotFound(w,r);return};if r.Header.Get("X-Phara-Account")!=strconv.FormatInt(account,10){invalidCredentials(w);return}
 q:=r.URL.Query();if len(q)!=1||len(q["status"])!=1{invalidLibraryInput(w,"kanban-rank-query");return};status,e:=positiveID(q.Get("status"));if e!=nil{invalidLibraryInput(w,"kanban-rank-query");return};var out kanbanRankPage
 ctx:=r.Context();e=pgx.BeginTxFunc(ctx,s.db,pgx.TxOptions{IsoLevel:pgx.RepeatableRead,AccessMode:pgx.ReadOnly},func(tx pgx.Tx)error{if _,e:=libraryRole(ctx,tx,account,space);e!=nil{return e};var e error;out,_,e=loadKanbanRank(ctx,tx,space,status);return e});if e!=nil{kanbanRankError(w,e);return};respond(w,http.StatusOK,out)
}
func validKanbanRankItem(x kanbanRankItem)bool{return x.ID>0&&x.ID<=kanbanRankMaxRevision&&x.Version>0&&x.Version<=kanbanRankMaxRevision}
func kanbanRankReorder(p kanbanRankPage,c kanbanRankCommand)([]kanbanRankItem,bool){
 if p.StatusID!=c.StatusID||p.Revision!=c.ExpectedRevision||!slices.Equal(p.Items,c.Expected)||!slices.Contains(p.Items,c.Source)||!slices.Contains(p.Items,c.Anchor){return nil,false}
 next:=make([]kanbanRankItem,0,len(p.Items));for _,item:=range p.Items{if item==c.Source{continue};if item==c.Anchor&&c.Side=="before"{next=append(next,c.Source)};next=append(next,item);if item==c.Anchor&&c.Side=="after"{next=append(next,c.Source)}};return next,len(next)==len(p.Items)
}
func(s *Service) moveKanbanRank(w http.ResponseWriter,r *http.Request,account,space int64){
 if s.tasksDisabled{http.NotFound(w,r);return};if r.Header.Get("X-Phara-Account")!=strconv.FormatInt(account,10){invalidCredentials(w);return};var c kanbanRankCommand;if !readRequest(w,r,&c){return}
 if c.StatusID<1||c.ExpectedRevision<1||c.ExpectedRevision>kanbanRankMaxRevision||len(c.Expected)<2||len(c.Expected)>kanbanRankLimit||!validKanbanRankItem(c.Source)||!validKanbanRankItem(c.Anchor)||c.Source.ID==c.Anchor.ID||(c.Side!="before"&&c.Side!="after"){invalidLibraryInput(w,"kanban-rank");return};seen:=map[int64]bool{};for _,item:=range c.Expected{if !validKanbanRankItem(item)||seen[item.ID]{invalidLibraryInput(w,"kanban-rank");return};seen[item.ID]=true};var out kanbanRankPage;ctx:=r.Context()
 e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
  // Acquire exclusive existing space policy row first, not an upgrade from
  // FOR SHARE: serializes workflow settings and ordinary card writes. Then
  // team locks, role check, bounded task locks, and bucket lock in that order.
  var owner int64;if e:=tx.QueryRow(ctx,`SELECT owner_id FROM phara_spaces WHERE id=$1 FOR UPDATE`,space).Scan(&owner);e!=nil{return e};if e:=lockSpaceTeams(ctx,tx,space);e!=nil{return e};role,e:=libraryRole(ctx,tx,account,space);if e!=nil{return e};if role!="editor"{return errLibraryReadOnly};if e=kanbanRankEligible(ctx,tx,space,c.StatusID);e!=nil{return e}
  if _,e=tx.Exec(ctx,`SELECT id FROM phara_tasks WHERE space_id=$1 AND NOT archived ORDER BY id FOR UPDATE`,space);e!=nil{return e}
  var revision int64;if e=tx.QueryRow(ctx,`SELECT revision FROM phara_kanban_rank_bucket_fixture WHERE space_id=$1 AND status_id=$2 FOR UPDATE`,space,c.StatusID).Scan(&revision);e!=nil{return e}
  p,rows,e:=loadKanbanRank(ctx,tx,space,c.StatusID);if e!=nil{return e};next,ok:=kanbanRankReorder(p,c);if !ok{return errTaskConflict};if slices.Equal(next,p.Items){out=p;return nil};if revision>=kanbanRankMaxRevision{return errTaskConflict}
  for i,item:=range next{if item==p.Items[i]{continue};tag,e:=tx.Exec(ctx,`UPDATE phara_kanban_rank_fixture SET rank=$4 WHERE space_id=$1 AND status_id=$2 AND task_id=$3`,space,c.StatusID,item.ID,rows[i].rank);if e!=nil{return e};if tag.RowsAffected()!=1{return errTaskConflict}}
  if _,e=tx.Exec(ctx,`UPDATE phara_kanban_rank_bucket_fixture SET revision=revision+1 WHERE space_id=$1 AND status_id=$2`,space,c.StatusID);e!=nil{return e};out,_,e=loadKanbanRank(ctx,tx,space,c.StatusID);if e!=nil{return e};if out.Revision!=revision+1||!slices.Equal(out.Items,next){return errTaskConflict};return recordAudit(ctx,tx,s.now(),auditEvent{actor:account,space:space,kind:"task",object:c.Source.ID,action:"task.order",origin:"web"})
 });if e!=nil{kanbanRankError(w,e);return};respond(w,http.StatusOK,out)
}
