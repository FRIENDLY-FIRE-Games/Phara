package messenger

import (
	"bytes"
	"context"
	_ "embed"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
	"phara/internal/testfixture"
)

//go:embed migrations/review_discussions.sql
var discussionReviewSQL string

func TestDiscussionReviewOrdinaryRouteAbsent(t *testing.T) {
	s := Server{}
	for _, route := range []struct{method,path string}{
		{http.MethodGet,"/api/messenger/v1/discussions?unread=0&offset=0"},
		{http.MethodPut,"/api/messenger/v1/channels/10000000-0000-4000-8000-000000000001/threads/10000000-0000-4000-8000-000000000002/follow"},
	} {
		w:=httptest.NewRecorder()
		s.Handler().ServeHTTP(w,httptest.NewRequest(route.method,route.path,nil))
		if w.Code!=http.StatusNotFound{t.Fatalf("ordinary discussion route enabled: %s %d",route.path,w.Code)}
	}
}

func TestDiscussionReviewFollowReceiptsAndMembershipPostgres(t *testing.T) {
	dsn:=os.Getenv("PHARA_TEST_MESSENGER_DATABASE_URL")
	if dsn==""{t.Skip("requires disposable local messenger fixture")}
	cfg,err:=pgxpool.ParseConfig(dsn)
	if err!=nil||cfg.ConnConfig.Host!="127.0.0.1"||cfg.ConnConfig.Database!="phara_messenger_fixture"{t.Fatal("expected disposable loopback messenger fixture")}
	ctx,cancel:=context.WithTimeout(t.Context(),30*time.Second);defer cancel()
	admin,err:=pgxpool.NewWithConfig(ctx,cfg);if err!=nil{t.Fatal(err)};defer admin.Close()
	db,cleanup:=testfixture.FixedMessenger(t,ctx,admin,cfg,"discussionreview");defer cleanup()
	store:=Store{DB:db,Scope:platform.RandomID()}
	if err=store.Migrate(ctx);err!=nil{t.Fatal(err)}
	var absent bool
	if err=db.QueryRow(ctx,`SELECT to_regclass('messenger_draft_discussion_follows') IS NULL`).Scan(&absent);err!=nil||!absent{t.Fatal("ordinary migration added discussion storage",err)}
	if _,err=db.Exec(ctx,discussionReviewSQL);err!=nil{t.Fatal(err)}
	store.discussionsReview=true
	room,err:=store.CreateChannel(ctx,1,channelInput{Kind:"text",Visibility:"private",Name:"Discussion fixture"});if err!=nil{t.Fatal(err)}
	for _,account:=range []int64{2,3}{if err=store.ChangeMember(ctx,1,room.ID,account,true);err!=nil{t.Fatal(err)}}
	capFor:=func(account int64)platform.Capability{return platform.Capability{ServerScope:store.Scope,Subject:account,SessionID:platform.RandomID(),SessionEpoch:1,ExpiresAt:time.Now().Add(time.Hour).Unix(),Permissions:[]string{"messenger:access"}}}
	owner,member,other,outsider:=capFor(1),capFor(2),capFor(3),capFor(99)
	identity:=channelFilesCheck(func(context.Context,string)(bool,error){return true,nil})
	input:=func(root string)MessageInput{return MessageInput{ClientMessageID:platform.RandomID(),SchemaVersion:1,ThreadRootID:root,Body:[]byte(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"fixture"}]}]}`)}}
	send:=func(cap platform.Capability,in MessageInput)Message{t.Helper();result,e:=store.SendMessage(ctx,cap,"fixture",room.ID,in,nil,identity);if e!=nil{t.Fatal("send",e)};return result.Message}
	root:=send(owner,input(""))
	if err=store.setDiscussionFollow(ctx,owner,room.ID,root.ID,true);err!=nil{t.Fatal(err)}
	firstInput:=input(root.ID)
	first:=send(member,firstInput)
	second:=send(other,input(root.ID))
	check:=func(cap platform.Capability,unreadOnly bool,wantRows,wantUnread int){t.Helper();page,e:=store.discussionPage(ctx,cap,unreadOnly,0);if e!=nil||len(page.Rows)!=wantRows{t.Fatal("discussion list",page,e)};if wantRows>0&&(page.Rows[0].RootID!=root.ID||page.Rows[0].Unread!=int64(wantUnread)){t.Fatal("discussion row",page.Rows[0])}}
	check(owner,false,1,2);check(member,false,1,1);check(other,false,1,1);check(outsider,false,0,0)
	if err=store.setDiscussionFollow(ctx,outsider,room.ID,root.ID,true);err==nil{t.Fatal("outsider followed private root")}
	if err=store.setDiscussionFollow(ctx,member,room.ID,first.ID,true);err==nil{t.Fatal("reply accepted as root")}
	if err=store.setDiscussionFollow(ctx,member,room.ID,root.ID,false);err!=nil{t.Fatal(err)}
	retry:=send(member,firstInput);if retry.ID!=first.ID{t.Fatal("retry changed message")}
	check(member,false,0,0)
	if err=store.setDiscussionFollow(ctx,member,room.ID,root.ID,true);err!=nil{t.Fatal(err)}
	contexts,e:=store.MessageContexts(ctx,member.Subject,room.ID,[]string{root.ID})
	if e!=nil||len(contexts)!=1||contexts[0].ThreadFollowed==nil||!*contexts[0].ThreadFollowed{t.Fatal("context follow state",contexts,e)}
	var membership int64
	if err=db.QueryRow(ctx,`SELECT id FROM messenger_channel_members WHERE channel_id=$1::uuid AND account_id=1 AND left_at IS NULL`,room.ID).Scan(&membership);err!=nil{t.Fatal(err)}
	key:=bytes.Repeat([]byte{7},32)
	proof:=ReceiptProof{MessageID:second.ID,Token:receiptToken(key,owner,membership,room.ID,second.ID,second.Seq)}
	if _,e=store.RecordReceipts(ctx,owner,key,room.ID,[]ReceiptProof{proof},true);e!=nil{t.Fatal(e)}
	check(owner,true,1,1)
	if _,e=db.Exec(ctx,`INSERT INTO messenger_message_hides(message_id,account_id) VALUES($1::uuid,1)`,first.ID);e!=nil{t.Fatal(e)}
	check(owner,true,0,0)
	check(owner,false,1,0)
	if e=store.ChangeMember(ctx,1,room.ID,2,false);e!=nil{t.Fatal(e)}
	check(member,false,0,0)
	if e=store.ChangeMember(ctx,1,room.ID,2,true);e!=nil{t.Fatal(e)}
	check(member,false,0,0)
	if _,e=db.Exec(ctx,`UPDATE messenger_messages SET deleted_at=clock_timestamp(),deleted_by=1 WHERE id=$1::uuid`,root.ID);e!=nil{t.Fatal(e)}
	page,e:=store.discussionPage(ctx,owner,false,0)
	if e!=nil||len(page.Rows)!=1||!page.Rows[0].RootDeleted||page.Rows[0].AuthorID!=0||page.Rows[0].RootAt!=nil||page.Rows[0].Text!=""{t.Fatal("deleted root leaked identity/body",page,e)}
	if _,e=db.Exec(ctx,`INSERT INTO messenger_message_hides(message_id,account_id) VALUES($1::uuid,1)`,root.ID);e!=nil{t.Fatal(e)}
	check(owner,false,0,0)
}
