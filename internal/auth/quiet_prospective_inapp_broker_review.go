package auth

import (
	"context"
	"net/http"
	"sync"
	"time"

	"phara/internal/platform"
	"phara/internal/quietdelivery"
)

// Review-only broker: bounded across all sessions, one slot per account,
// one fresh event per actual admitted socket, no old inbox scan, no global
// queue, no idle backlog. Optional overflow/contention drops rather than
// delay or modify successful ordinary notification transactions.
const workspaceAlertBrokerCapacityReview = 64
type workspaceAlertBrokerReview struct{
	mu sync.Mutex
	closed bool
	slots map[int64]*workspaceAlertSlotReview
}
type workspaceAlertSlotReview struct{
	account int64
	armed,offered,taking bool // protected by broker.mu
	deadline time.Time
	event chan workspaceAlertSourceReview
	done chan struct{}
	ctx context.Context
	cancel context.CancelFunc
}
func newWorkspaceAlertBrokerReview()*workspaceAlertBrokerReview{
	return &workspaceAlertBrokerReview{slots:make(map[int64]*workspaceAlertSlotReview)}
}
func(b *workspaceAlertBrokerReview) reserve(account int64)*workspaceAlertSlotReview{
	if b==nil||account<=0{return nil}
	b.mu.Lock();defer b.mu.Unlock()
	if b.closed||len(b.slots)>=workspaceAlertBrokerCapacityReview||b.slots[account]!=nil{return nil}
	ctx,cancel:=context.WithCancel(context.Background())
	s:=&workspaceAlertSlotReview{account:account,event:make(chan workspaceAlertSourceReview,1),done:make(chan struct{}),ctx:ctx,cancel:cancel}
	b.slots[account]=s;return s
}
func(b *workspaceAlertBrokerReview) arm(s *workspaceAlertSlotReview,r quietdelivery.ProspectiveInAppReceiver,expiry int64)bool{
	if b==nil||s==nil||s.account!=r.Recipient||!platform.ValidID(r.Scope)||!platform.ValidID(r.Incarnation)||!platform.ValidID(r.DeliveryEpoch)||!platform.ValidID(r.SessionID)||r.SessionEpoch<=0||!platform.ValidID(r.LeaseID)||!platform.ValidID(r.ConnectionID)||expiry>r.ExpiresAt{return false}
	deadline:=time.UnixMilli(expiry)
	b.mu.Lock();defer b.mu.Unlock()
	now:=time.Now()
	if b.closed||b.slots[s.account]!=s||s.armed||!deadline.After(now)||deadline.After(now.Add(workspaceAlertAdmittedTTLReview)){return false}
	s.armed=true;s.deadline=deadline
	return true
}
func(b *workspaceAlertBrokerReview) offer(event workspaceAlertSourceReview)bool{
	// Never wait for broker contention on the ordinary HTTP commit path.
	if b==nil||event.Source!="task"||event.AccountID<=0||event.NotificationID<=0||event.CreatedAt.IsZero()||!b.mu.TryLock(){return false}
	defer b.mu.Unlock()
	now:=time.Now()
	s:=b.slots[event.AccountID]
	if b.closed||s==nil||!s.armed||s.offered||!s.deadline.After(now)||event.CreatedAt.After(now)||!event.CreatedAt.Add(quietdelivery.ProspectiveInAppEventLifetime).After(now){return false}
	s.offered=true
	s.event<-event // sole producer under mutex; channel capacity exactly one
	return true
}
func(b *workspaceAlertBrokerReview) take(ctx context.Context,s *workspaceAlertSlotReview)(workspaceAlertSourceReview,error){
	var zero workspaceAlertSourceReview
	if b==nil||s==nil||ctx.Err()!=nil{return zero,errProspectivePolicy}
	b.mu.Lock()
	if b.closed||b.slots[s.account]!=s||!s.armed||s.taking||!s.deadline.After(time.Now()){b.mu.Unlock();return zero,errProspectivePolicy}
	s.taking=true;d:=s.deadline;b.mu.Unlock()
	wait,stop:=context.WithDeadline(ctx,d);defer stop()
	select{
	case <-wait.Done():return zero,errProspectivePolicy
	case <-s.done:return zero,errProspectivePolicy
	case event:=<-s.event:
		b.mu.Lock();defer b.mu.Unlock()
		if b.closed||b.slots[s.account]!=s||wait.Err()!=nil||event.AccountID!=s.account||!event.CreatedAt.Add(quietdelivery.ProspectiveInAppEventLifetime).After(time.Now()){return zero,errProspectivePolicy}
		return event,nil
	}
}
func(b *workspaceAlertBrokerReview) release(s *workspaceAlertSlotReview){
	if b==nil||s==nil{return}
	b.mu.Lock();defer b.mu.Unlock()
	if b.slots[s.account]!=s{return}
	delete(b.slots,s.account);s.cancel();close(s.done)
}
func(b *workspaceAlertBrokerReview) close(){
	if b==nil{return}
	b.mu.Lock();defer b.mu.Unlock()
	if b.closed{return};b.closed=true
	for account,s:=range b.slots{delete(b.slots,account);s.cancel();close(s.done)}
}

// Configuration ONLY before serving any HTTP requests, never called by
// ordinary constructors/startup. Returning a handler does not register it.
// Closing leaves a closed immutable broker pointer, no race with source
// publishers; no goroutines, source queues or route registration.
func(s *Service) prepareWorkspaceAlertBrokerReview(c prospectiveWorkspaceAlertConfig,verified func(workspaceAlertSocketAckReview))(http.Handler,func(),error){
	if s==nil||s.db==nil||s.workspaceAlertReviewBroker!=nil||!c.valid(){return nil,nil,errProspectivePolicy}
	b:=newWorkspaceAlertBrokerReview();s.workspaceAlertReviewBroker=b
	return s.workspaceAlertSocketHandlerReview(c,b,verified),b.close,nil
}
func publishWorkspaceAlertSourcesToBrokerReview(commitErr error,c *workspaceAlertSourceCollector,b *workspaceAlertBrokerReview){
	if c==nil{return}
	events:=c.events;c.events=nil
	if commitErr!=nil||b==nil{return}
	for _, event:=range events{b.offer(event)}
}
