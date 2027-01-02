package messenger

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
	"phara/internal/schema11"
	"phara/internal/schema13"
	"phara/internal/schema72"
	"phara/internal/schema73"
	"phara/internal/testfixture"
)

type discussionCacheFixtureIdentity struct { *socialFixtureIdentity }
func (f discussionCacheFixtureIdentity) People(_ context.Context, ticket, _ string, ids []int64) ([]Person,error) { if ok,err:=f.Check(context.Background(),ticket);!ok||err!=nil{return nil,errIdentityDenied}; out:=[]Person{};for _,id:=range ids{out=append(out,Person{AccountID:id,DisplayName:fmt.Sprintf("Synthetic %d",id),Handle:fmt.Sprintf("person%d",id)})};return out,nil }
func (f discussionCacheFixtureIdentity) EmojiAvailable(context.Context,string)(bool,error){return true,nil}

func TestDiscussionReviewOrdinaryRouteAbsent(t *testing.T) {
	s := Server{}
	for _, setting := range []string{"", "false"} { if err:=s.ConfigureOrdinaryDiscussions(context.Background(),setting);err!=nil{t.Fatal(err)} }
	for _, setting := range []string{"1", "TRUE", " true", "true"} { if err:=s.ConfigureOrdinaryDiscussions(context.Background(),setting);err==nil{t.Fatal("unapproved or unavailable startup accepted",setting)} }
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
	// Explicit synthetic migration admission only after FixedMessenger's exact
	// local loopback cluster, roles and nonce checks. Historical target remains private.
	t.Setenv("PHARA_MESSENGER_M010_APPROVAL",schema72.MessengerPin)
	t.Setenv("PHARA_MESSENGER_M011_APPROVAL",schema11.CatalogPin)
	t.Setenv("PHARA_MESSENGER_M012_APPROVAL",schema73.MessengerPin)
	if err=store.migrate(ctx,schema73.MessengerVersion);err!=nil{t.Fatal(err)}
	if err=schema73.CheckMessenger(ctx,db,store.Scope);err!=nil{t.Fatal("exact M012 predecessor",err)}
	if store.Ready(ctx)==nil{t.Fatal("current readiness admitted M012")}
	remote,e:=NewRemoteIdentity("http://platform:8080",bytes.Repeat([]byte{9},32));if e!=nil{t.Fatal(e)}
	runtime:=Server{Store:store,Identity:remote,Hub:NewMessageHub()}
	if e=runtime.ConfigureOrdinaryDiscussions(ctx,"true");e==nil||runtime.Store.discussionsReview{t.Fatal("M012 activation admitted") }
	var absent bool
	if err=db.QueryRow(ctx,`SELECT to_regclass('messenger_discussion_follows') IS NULL AND (SELECT max(version) FROM messenger_schema_migrations)=12`).Scan(&absent);err!=nil||!absent{t.Fatal("historical migration added discussions storage",err)}
	if e:=pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{return schema13.MigrateTx(ctx,tx,store.Scope,"")});e==nil{t.Fatal("unapproved M013 accepted")}
	// M013 may not borrow older approvals; the current ordinary registry must
	// refuse wrong pins and preserve the exact M012 ledger and catalogue.
	t.Setenv("PHARA_MESSENGER_M012_APPROVAL","")
	for _,bad:=range []string{"","true",schema73.MessengerPin,schema73.OwnerPin}{
		t.Setenv("PHARA_MESSENGER_M013_APPROVAL",bad)
		if store.Migrate(ctx)==nil{t.Fatal("unapproved ordinary M013 admitted")}
		if e:=schema73.CheckMessenger(ctx,db,store.Scope);e!=nil{t.Fatal("refusal mutated M012",e)}
	}
	t.Setenv("PHARA_MESSENGER_M013_APPROVAL",schema13.CatalogPin)
	if err=store.Migrate(ctx);err!=nil{t.Fatal("actual ordinary 12 -> 13 migration",err)}
	t.Setenv("PHARA_MESSENGER_M013_APPROVAL","")
	if err=store.Migrate(ctx);err!=nil{t.Fatal("current idempotent rerun unexpectedly requires approval",err)}
	if store.discussionsReview{t.Fatal("migration automatically enabled discussions")}
	var measured schema13.Measurement
	if err=pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{
		var e error;measured,e=schema13.MeasureSuccessorTx(ctx,tx,store.Scope);return e
	});err!=nil{t.Fatal("actual M013 measurement",err)}
	t.Logf("MESSENGER_FULL_13=%s PREDECESSOR=%s QUIET=%s",measured.Successor,measured.Predecessor,measured.Quiet)
	if err=store.Ready(ctx);err!=nil{t.Fatal("ordinary M013 readiness refused",err)}
	if (Store{DB:db,Scope:platform.RandomID()}).Ready(ctx)==nil{t.Fatal("foreign ordinary M013 admitted")}
	if err=schema73.CheckMessenger(ctx,db,store.Scope);err==nil{t.Fatal("older exact M012 guard accepted M013")}
	if e:=pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{_,e:=schema13.MeasureSuccessorTx(ctx,tx,platform.RandomID());return e});e==nil{t.Fatal("wrong M013 scope accepted")}
	if err=schema13.Check(ctx,db,store.Scope);err!=nil{t.Fatal("exact reviewed M013 admission",err)}
	for _,bad:=range []string{
		"GRANT SELECT ON public.messenger_discussion_follows TO PUBLIC",
		"ALTER TABLE public.messenger_quiet_prospective_policy_fences ADD COLUMN unexpected integer",
		"ALTER TABLE public.messenger_discussion_follows ADD COLUMN unexpected integer",
	}{
		tx,e:=db.Begin(ctx);if e!=nil{t.Fatal(e)}
		if _,e=tx.Exec(ctx,bad);e!=nil{tx.Rollback(ctx);t.Fatal("synthetic tamper",e)}
		got,e:=schema13.MeasureSuccessorTx(ctx,tx,store.Scope)
		if e==nil&&got.Successor==measured.Successor{tx.Rollback(ctx);t.Fatal("tampered M013 catalogue or ACL kept measured digest")}
		if store.ready(ctx,tx)==nil{tx.Rollback(ctx);t.Fatal("tampered M013 admitted")}
		if e=tx.Rollback(ctx);e!=nil{t.Fatal(e)}
	}
	runtime.Store=store
	wrong:=runtime;wrong.Store.Scope=platform.RandomID();if e:=wrong.ConfigureOrdinaryDiscussions(ctx,"true");e==nil||wrong.Store.discussionsReview{t.Fatal("wrong scope activation admitted")}
	if e:=runtime.ConfigureOrdinaryDiscussions(ctx,"true");e!=nil||!runtime.ordinaryDiscussionsReady(ctx){t.Fatal("exact ordinary activation refused",e)}
	if e:=runtime.ConfigureOrdinaryDiscussions(ctx,"true");e==nil{t.Fatal("runtime reconfigured")}
	store=runtime.Store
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
	// Real current HTTP handler: the first-page validator is only minted after
	// signed current session, authorized projection and identity recheck.
	pub,priv,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)}
	signer:=platform.Signer{KeyID:"discussion-cache-test", Key:priv}
	verifier:=platform.Verifier{Scope:store.Scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{"discussion-cache-test":pub}}
	httpIdentity:=discussionCacheFixtureIdentity{&socialFixtureIdentity{tickets:map[string]bool{}}}
	ticket,e:=signer.Issue(member,time.Now(),store.Scope,time.Now().Add(time.Hour));if e!=nil{t.Fatal(e)};httpIdentity.add(ticket)
	handler:=(Server{Store:store,Identity:httpIdentity,Tickets:verifier,ReceiptKey:key,PublicOrigin:"http://127.0.0.1:8080",Hub:NewMessageHub()}).Handler()
	call:=func(account int64, tag string)*httptest.ResponseRecorder{r:=httptest.NewRequest(http.MethodGet,"/api/messenger/v1/discussions?unread=0&offset=0",nil);r.Header.Set("X-Phara-Capability",ticket);r.Header.Set("X-Phara-Account",fmt.Sprint(account));r.Header.Set("X-Phara-Discussion-Page-Cache","1");if tag!=""{r.Header.Set("If-None-Match",tag)};w:=httptest.NewRecorder();handler.ServeHTTP(w,r);return w}
	firstPage:=call(2,"");var firstBody DiscussionPage;tag:=firstPage.Header().Get("ETag");if firstPage.Code!=200||tag==""||json.Unmarshal(firstPage.Body.Bytes(),&firstBody)!=nil||len(firstBody.Rows)!=1||len(firstBody.People)==0{t.Fatal("current discussion preview",firstPage.Code,firstPage.Body.String())}
	if repeat:=call(2,tag);repeat.Code!=304||repeat.Body.Len()!=0{t.Fatal("current exact 304",repeat.Code)}
 ownerTicket,e:=signer.Issue(owner,time.Now(),store.Scope,time.Now().Add(time.Hour));if e!=nil{t.Fatal(e)};httpIdentity.add(ownerTicket)
 threadCall:=func(token string,account int64,rootID,validator string)*httptest.ResponseRecorder{r:=httptest.NewRequest(http.MethodGet,"/api/messenger/v1/channels/"+room.ID+"/threads/"+rootID+"/messages?limit=50",nil);r.Header.Set("X-Phara-Capability",token);r.Header.Set("X-Phara-Account",fmt.Sprint(account));r.Header.Set(threadCacheOpt,"1");if validator!=""{r.Header.Set("If-None-Match",validator)};w:=httptest.NewRecorder();handler.ServeHTTP(w,r);return w}
 threadFirst:=threadCall(ticket,2,root.ID,"");threadTag:=threadFirst.Header().Get("ETag");var threadPage ThreadPage;if threadFirst.Code!=200||threadTag==""||json.Unmarshal(threadFirst.Body.Bytes(),&threadPage)!=nil||threadPage.Root==nil||len(threadPage.Messages)!=2{t.Fatal("thread first",threadFirst.Code,threadFirst.Body.String())}
 if w:=threadCall(ticket,2,root.ID,threadTag);w.Code!=304||w.Body.Len()!=0{t.Fatal("thread conditional",w.Code)}
 if w:=threadCall(ticket,3,root.ID,threadTag);w.Code!=401||w.Header().Get("ETag")!=""{t.Fatal("thread wrong account",w.Code)}
 if w:=threadCall(ticket,2,first.ID,threadTag);w.Code==304||w.Code==200||w.Header().Get("ETag")!=""{t.Fatal("reply as root",w.Code)}
 ownerThread:=threadCall(ownerTicket,1,root.ID,"");ownerThreadTag:=ownerThread.Header().Get("ETag");if ownerThread.Code!=200||ownerThreadTag==""||ownerThreadTag==threadTag||json.Unmarshal(ownerThread.Body.Bytes(),&threadPage)!=nil||len(threadPage.Messages)!=1{t.Fatal("thread per-viewer hide",ownerThread.Code)}
	if wrong:=call(3,tag);wrong.Code!=401||wrong.Header().Get("ETag")!=""{t.Fatal("wrong account accepted",wrong.Code)}
	if e=store.ChangeMember(ctx,1,room.ID,2,false);e!=nil{t.Fatal(e)}
	check(member,false,0,0)
	if w:=threadCall(ticket,2,root.ID,threadTag);w.Code==200||w.Code==304||w.Header().Get("ETag")!=""{t.Fatal("revoked thread",w.Code)}
	removed:=call(2,tag);var removedBody DiscussionPage;removedTag:=removed.Header().Get("ETag");if removed.Code!=200||removedTag==tag||removedTag==""||json.Unmarshal(removed.Body.Bytes(),&removedBody)!=nil||len(removedBody.Rows)!=0||len(removedBody.People)!=0{t.Fatal("revoked membership reused",removed.Code,removed.Body.String())}
	httpIdentity.mu.Lock();httpIdentity.tickets[ticket]=false;httpIdentity.mu.Unlock()
	if revoked:=call(2,removedTag);revoked.Code!=401||revoked.Header().Get("ETag")!=""{t.Fatal("revoked session accepted",revoked.Code)}
	if e=store.ChangeMember(ctx,1,room.ID,2,true);e!=nil{t.Fatal(e)}
	check(member,false,0,0)
	if _,e=db.Exec(ctx,`UPDATE messenger_messages SET deleted_at=clock_timestamp(),deleted_by=1 WHERE id=$1::uuid`,root.ID);e!=nil{t.Fatal(e)}
	deletedThread:=threadCall(ownerTicket,1,root.ID,ownerThreadTag);threadPage=ThreadPage{};if deletedThread.Code!=200||deletedThread.Header().Get("ETag")==ownerThreadTag||json.Unmarshal(deletedThread.Body.Bytes(),&threadPage)!=nil||!threadPage.RootDeleted||threadPage.Root!=nil{t.Fatal("deleted root retained",deletedThread.Code)}
	page,e:=store.discussionPage(ctx,owner,false,0)
	if e!=nil||len(page.Rows)!=1||!page.Rows[0].RootDeleted||page.Rows[0].AuthorID!=0||page.Rows[0].RootAt!=nil||page.Rows[0].Text!=""{t.Fatal("deleted root leaked identity/body",page,e)}
	if _,e=db.Exec(ctx,`INSERT INTO messenger_message_hides(message_id,account_id) VALUES($1::uuid,1)`,root.ID);e!=nil{t.Fatal(e)}
	check(owner,false,0,0)
	if w:=threadCall(ownerTicket,1,root.ID,ownerThreadTag);w.Code==200||w.Code==304||w.Header().Get("ETag")!=""{t.Fatal("hidden root",w.Code)}
}
