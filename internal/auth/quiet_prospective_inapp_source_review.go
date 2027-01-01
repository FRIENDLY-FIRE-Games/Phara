package auth

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Actual notification row identity captured by an INSERT/ID-rotating UPDATE
// RETURNING in an explicit mention mutation transaction. Not an inbox lookup or
// request argument. No titles or other content in this optional source.
type workspaceAlertSourceReview struct {
	Source string
	Kind string // empty = explicit task comment mention; other exact kinds below
	NotificationID, AccountID int64
	CreatedAt time.Time
}
type workspaceAlertSourceContextKey struct{}
type workspaceAlertSourceCollector struct { events []workspaceAlertSourceReview }

func collectWorkspaceAlertSourcesReview(ctx context.Context, enabled bool)(context.Context,*workspaceAlertSourceCollector){
	if !enabled {return ctx,nil}
	collector:=new(workspaceAlertSourceCollector)
	return context.WithValue(ctx,workspaceAlertSourceContextKey{},collector),collector
}
func(c *workspaceAlertSourceCollector)add(event workspaceAlertSourceReview){
	// Drop overflow rather than modify the successful ordinary transaction.
	if c!=nil&&len(c.events)<100&&validWorkspaceAlertSourceReview(event){c.events=append(c.events,event)}
}
func publishWorkspaceAlertSourcesReview(commitErr error,c *workspaceAlertSourceCollector,destination chan<- workspaceAlertSourceReview){
	if c==nil{return}
	events:=c.events;c.events=nil // consume once even on unknown/failed commit
	if commitErr!=nil||destination==nil{return}
	for _, event:=range events{
		// If there is no consumer or overload, the real inbox row still exists.
		select {case destination<-event: default:}
	}
}

const workspaceAlertDescriptionKindReview="description-mention"
const workspaceAlertDocumentKindReview="document-person-mention"
func validWorkspaceAlertSourceReview(event workspaceAlertSourceReview)bool{
	return event.NotificationID>0&&event.AccountID>0&&!event.CreatedAt.IsZero()&&
		(event.Source=="task"&&(event.Kind==""||event.Kind==workspaceAlertDescriptionKindReview)||event.Source=="document"&&event.Kind==workspaceAlertDocumentKindReview)
}

// Closed SQL callers are the existing explicit INSERT .. DO NOTHING
// producers. When absent, execute precisely their original statement.
// RETURNING only captures an actual inserted row; conflict/ACL-no-insert
// returns no event, never rekeys old unread history or changes semantics.
func captureWorkspaceAlertInsertReview(ctx context.Context,tx pgx.Tx,source,kind,statement string,args ...any)error{
	collector,_:=ctx.Value(workspaceAlertSourceContextKey{}).(*workspaceAlertSourceCollector)
	if collector==nil{_,e:=tx.Exec(ctx,statement,args...);return e}
	event:=workspaceAlertSourceReview{Source:source,Kind:kind}
	e:=tx.QueryRow(ctx,statement+" RETURNING id,account_id,created_at",args...).Scan(&event.NotificationID,&event.AccountID,&event.CreatedAt)
	if errors.Is(e,pgx.ErrNoRows){return nil}
	if e!=nil{return e}
	collector.add(event);return nil
}
