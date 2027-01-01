package auth

import (
    "context"
    "reflect"
    "strings"
    "testing"
    "time"

    "github.com/jackc/pgx/v5"
    "phara/internal/platform"
)

// Contract-only query fixture: actual M073 PG/receiver acceptance is still a
// required future integration proof. The embedded unused Tx methods panic on
// unexpected mutation instead of silently simulating permission.
type workspaceAlertReviewRow struct{ at time.Time; err error }
func(r workspaceAlertReviewRow)Scan(dest ...any)error{
    if r.err!=nil{return r.err}
    *dest[0].(*time.Time)=r.at
    return nil
}
type workspaceAlertReviewTx struct{
    pgx.Tx
    t *testing.T
    queries []string
    args [][]any
    rows []workspaceAlertReviewRow
}
func(tx *workspaceAlertReviewTx)QueryRow(_ context.Context,q string,args ...any)pgx.Row{
    tx.t.Helper();tx.queries=append(tx.queries,q);tx.args=append(tx.args,args)
    if len(tx.rows)==0{tx.t.Fatal("unexpected query");return workspaceAlertReviewRow{err:pgx.ErrNoRows}}
    row:=tx.rows[0];tx.rows=tx.rows[1:];return row
}
func TestWorkspaceAlertRequiresUnreadCurrentInboxVisibility(t *testing.T){
    now:=time.UnixMicro(1800000000000000);scope:=platform.RandomID();ctx:=context.Background()
    for _,source:=range []string{"task","document"}{
        tx:=&workspaceAlertReviewTx{t:t,rows:[]workspaceAlertReviewRow{{at:now},{at:now}}}
        event,e:=lockWorkspaceAlertEvent(ctx,tx,7,scope,source,11,false)
        if e!=nil||event.Recipient!=7||event.Scope!=scope||event.Source!=source||event.NotificationID!=11||event.CreatedAtMicros!=now.UnixMicro(){t.Fatal("wrong event",e,event)}
        if len(tx.queries)!=2||!strings.Contains(tx.queries[0],"account_id=$2 AND read_at IS NULL FOR SHARE")||!strings.Contains(tx.queries[1],contentInboxSQL)||!strings.Contains(tx.queries[1],"source=$3 AND id=$4 AND read_at IS NULL")||!reflect.DeepEqual(tx.args[0],[]any{int64(11),int64(7)})||!reflect.DeepEqual(tx.args[1],[]any{int64(7),false,source,int64(11)}){t.Fatal("unscoped source or visibility query",tx.queries,tx.args)}
        if source=="task"&&!strings.Contains(tx.queries[0],"phara_task_notifications")||source=="document"&&!strings.Contains(tx.queries[0],"phara_document_person_notifications"){t.Fatal("wrong source table")}
    }
    for _,rows:=range [][]workspaceAlertReviewRow{{{err:pgx.ErrNoRows}},{{at:now},{err:pgx.ErrNoRows}},{{at:now},{at:now.Add(time.Microsecond)}}}{
        tx:=&workspaceAlertReviewTx{t:t,rows:rows};if _,e:=lockWorkspaceAlertEvent(ctx,tx,7,scope,"task",11,false);e==nil{t.Fatal("missing/read/revoked/changed event accepted")}
    }
    for _,source:=range []string{"task","incoming-ring","arbitrary-table"}{
        tx:=&workspaceAlertReviewTx{t:t};if _,e:=lockWorkspaceAlertEvent(ctx,tx,7,scope,source,11,true);e==nil||len(tx.queries)!=0{t.Fatal("disabled/unknown surface accepted")}
    }
}
