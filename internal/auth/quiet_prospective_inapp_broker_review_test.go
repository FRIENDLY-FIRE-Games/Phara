package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"phara/internal/platform"
	"phara/internal/quietdelivery"
)

func brokerReceiverFixtureReview(account int64)quietdelivery.ProspectiveInAppReceiver{
	return quietdelivery.ProspectiveInAppReceiver{Scope:platform.RandomID(),Incarnation:platform.RandomID(),DeliveryEpoch:platform.RandomID(),Recipient:account,SessionID:platform.RandomID(),SessionEpoch:1,LeaseID:platform.RandomID(),ConnectionID:platform.RandomID(),ExpiresAt:time.Now().Add(2*time.Second).UnixMilli()}
}
func TestWorkspaceAlertBrokerBoundedSourceReview(t *testing.T){
	b:=newWorkspaceAlertBrokerReview();defer b.close()
	ctx:=t.Context()
	ev:=workspaceAlertSourceReview{Source:"task",AccountID:7,NotificationID:4,CreatedAt:time.Now()}
	if b.offer(ev){t.Fatal("unadmitted history offered")}
	s:=b.reserve(7);if s==nil||b.reserve(7)!=nil{t.Fatal("one account slot")}
	if b.offer(ev){t.Fatal("reserved not admitted")}
	r:=brokerReceiverFixtureReview(7)
	if b.arm(s,brokerReceiverFixtureReview(8),r.ExpiresAt)||!b.arm(s,r,r.ExpiresAt)||b.arm(s,r,r.ExpiresAt){t.Fatal("admission mismatch/replay")}
	foreign:=ev;foreign.AccountID=8
	stale:=ev;stale.CreatedAt=time.Now().Add(-3*time.Second)
	future:=ev;future.CreatedAt=time.Now().Add(time.Second)
	if b.offer(foreign)||b.offer(stale)||b.offer(future){t.Fatal("foreign or stale source offered")}
	_,collector:=collectWorkspaceAlertSourcesReview(ctx,true)
	collector.add(ev);publishWorkspaceAlertSourcesToBrokerReview(errors.New("rollback"),collector,b)
	if s.offered||len(s.event)!=0{t.Fatal("rollback escaped")}
	publishWorkspaceAlertSourcesToBrokerReview(nil,collector,b)
	if s.offered{t.Fatal("failed commit replay")}
	collector.add(ev);publishWorkspaceAlertSourcesToBrokerReview(nil,collector,b)
	if !s.offered||b.offer(ev){t.Fatal("missing or duplicate actual source")}
	got,e:=b.take(ctx,s);if e!=nil||got!=ev{t.Fatal("wrong event",e,got)}
	if _,e=b.take(ctx,s);e==nil{t.Fatal("second take accepted")}
	b.release(s)
	if s.ctx.Err()==nil{t.Fatal("released socket context still active")}
	other:=b.reserve(7);if other==nil||other==s{t.Fatal("no fresh slot")}
	b.release(s) // stale release cannot close replacement registration
	if b.slots[7]!=other{t.Fatal("ABA replacement released")}
	r=brokerReceiverFixtureReview(7)
	if !b.arm(other,r,r.ExpiresAt){t.Fatal("replacement rejected")}
	cancelled,cancel:=context.WithCancel(ctx);cancel()
	if _,e=b.take(cancelled,other);e==nil{t.Fatal("cancelled take accepted")}
	b.release(other)
	for i:=int64(1);i<=workspaceAlertBrokerCapacityReview;i++{if b.reserve(i)==nil{t.Fatal("capacity below bound")}}
	if b.reserve(100)!=nil{t.Fatal("capacity exceeded")}
	b.close()
	if b.reserve(7)!=nil||b.offer(ev){t.Fatal("closed broker reopened")}
}

func TestWorkspaceAlertBrokerReleaseCancelsWaitReview(t *testing.T){
	b:=newWorkspaceAlertBrokerReview();defer b.close()
	s:=b.reserve(7);r:=brokerReceiverFixtureReview(7)
	if !b.arm(s,r,r.ExpiresAt){t.Fatal("arm")}
	out:=make(chan error,1)
	go func(){_,e:=b.take(t.Context(),s);out<-e}()
	b.release(s)
	select{case e:=<-out:if e==nil{t.Fatal("wait escaped release")};case <-time.After(time.Second):t.Fatal("wait not cancelled")}
}
