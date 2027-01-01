package auth

import (
	"context"
	"time"
)

// Actual notification row identity captured by an INSERT/ID-rotating UPDATE
// RETURNING in the comment mutation transaction. Not an inbox lookup or
// request argument. No titles or other content in this optional source.
type workspaceAlertSourceReview struct {
	Source string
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
	if c!=nil&&len(c.events)<100&&event.Source=="task"&&event.NotificationID>0&&event.AccountID>0&&!event.CreatedAt.IsZero(){c.events=append(c.events,event)}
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
