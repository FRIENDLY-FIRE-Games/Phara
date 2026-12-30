package visualboard

import (
 "context"
 "errors"
 "time"

 "github.com/jackc/pgx/v5"
)

// Four receipts, each with existing max200 targets, stay below the ordinary
// 128KiB response ceiling even at maximum wire integer widths.
const MaxHistoryPage = 4

type HistoryRequest struct {
 BoardID ID
 Generation, Revision, Before int64
 Limit int
}
func (q HistoryRequest) Validate()error{
 if !q.BoardID.Valid()||q.Generation<1||q.Generation>MaxWireInteger||q.Revision<0||q.Revision>MaxWireInteger||q.Before<0||q.Before>q.Revision||q.Limit<1||q.Limit>MaxHistoryPage{return ErrInvalid};return nil
}
type HistoryEntry struct {
 Seq int64 `json:"seq"`
 ActorID int64 `json:"actorId"`
 AcceptedAt string `json:"acceptedAt"`
 Targets []TargetResult `json:"targets"`
}
type HistoryPage struct {
 Board Board `json:"board"`
 Entries []HistoryEntry `json:"entries"`
 NextBefore int64 `json:"nextBefore,omitempty"`
}
func (p HistoryPage) Validate(space int64,q HistoryRequest)error{
 if q.Validate()!=nil||p.Board.Validate()!=nil||p.Board.SpaceID!=space||p.Board.ID!=q.BoardID||p.Board.Generation!=q.Generation||p.Board.Revision!=q.Revision||p.Entries==nil||len(p.Entries)>q.Limit{return ErrInvalid}
 var prev int64;for i,e:=range p.Entries{if e.Seq<1||e.Seq>q.Revision||q.Before>0&&e.Seq>=q.Before||i>0&&e.Seq>=prev||e.ActorID<1||e.ActorID>MaxWireInteger||len(e.Targets)<1||len(e.Targets)>MaxOperationTargets{return ErrInvalid};stamp,err:=time.Parse(time.RFC3339Nano,e.AcceptedAt);if err!=nil||stamp.IsZero()||stamp.UTC().Format(time.RFC3339Nano)!=e.AcceptedAt{return ErrInvalid};prev=e.Seq;seen:=map[ID]bool{};for _,t:=range e.Targets{if !t.ID.Valid()||seen[t.ID]||t.Revision<1||t.Revision>MaxWireInteger||t.Action!=Created&&t.Action!=Updated&&t.Action!=Deleted{return ErrInvalid};seen[t.ID]=true}}
 if p.NextBefore!=0&&(len(p.Entries)!=q.Limit||p.NextBefore!=prev||p.NextBefore<1){return ErrInvalid};return nil
}

// Current human board View only (the Board plan explicitly permits board
// history to existing board viewers). Each page reauthorizes inside the
// transaction and requires exact current board generation/head. No earlier
// generation, raw command digest, operation/client IDs, source IDs, old
// geometry, text, label, reference, or comment payload is ever selected.
func (r *Repository) ReadHistoryPage(ctx context.Context,scope Scope,q HistoryRequest)(HistoryPage,error){
 if r==nil||q.Validate()!=nil{return HistoryPage{},ErrInvalid};ctx,cancel:=context.WithTimeout(ctx,3*time.Second);defer cancel();var out HistoryPage
 err:=pgx.BeginFunc(ctx,r.db,func(tx pgx.Tx)error{
  v,p,e:=r.lockScope(ctx,tx,scope);if e!=nil{return e};b,e:=readBoard(ctx,tx,scope.SpaceID,false);if errors.Is(e,pgx.ErrNoRows){return ErrForbidden};if e!=nil{return e};if !v.Human||!r.boundBoardMatches(b)||b.ID!=q.BoardID||Permissions(b,v,p)&View==0{return ErrForbidden};if b.Generation!=q.Generation||b.Revision!=q.Revision{return ErrConflict}
  if q.Before>0{var exists bool;e=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM phara_board_operations WHERE board_id=$1::uuid AND generation=$2 AND seq=$3)`,string(b.ID),b.Generation,q.Before).Scan(&exists);if e!=nil{return e};if !exists{return ErrConflict}}
  out=HistoryPage{Board:b,Entries:[]HistoryEntry{}}
  rows,e:=tx.Query(ctx,`SELECT seq,actor_id,accepted_at FROM phara_board_operations WHERE board_id=$1::uuid AND generation=$2 AND seq<=$3 AND ($4::bigint=0 OR seq<$4) ORDER BY seq DESC LIMIT $5`,string(b.ID),b.Generation,b.Revision,q.Before,q.Limit+1);if e!=nil{return e}
  for rows.Next(){var item HistoryEntry;var stamp time.Time;if e=rows.Scan(&item.Seq,&item.ActorID,&stamp);e!=nil{rows.Close();return e};if len(out.Entries)==q.Limit{out.NextBefore=out.Entries[len(out.Entries)-1].Seq;break};item.AcceptedAt=stamp.UTC().Format(time.RFC3339Nano);item.Targets=[]TargetResult{};out.Entries=append(out.Entries,item)};e=rows.Err();rows.Close();if e!=nil{return e}
  for i:=range out.Entries{item:=&out.Entries[i];rows,e:=tx.Query(ctx,`SELECT position,object_id::text,object_revision,action FROM phara_board_operation_targets WHERE board_id=$1::uuid AND seq=$2 ORDER BY position LIMIT $3`,string(b.ID),item.Seq,MaxOperationTargets+1);if e!=nil{return e};for rows.Next(){var pos int;var id,action string;var t TargetResult;if e=rows.Scan(&pos,&id,&t.Revision,&action);e!=nil{rows.Close();return e};if pos!=len(item.Targets)+1||pos>MaxOperationTargets{rows.Close();return ErrInvalid};t.ID=ID(id);t.Action=ResultAction(action);item.Targets=append(item.Targets,t)};e=rows.Err();rows.Close();if e!=nil{return e}}
  return out.Validate(scope.SpaceID,q)
 });if err!=nil{return HistoryPage{},err};return out,nil
}
