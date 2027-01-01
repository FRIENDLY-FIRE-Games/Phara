package messenger

import (
	"phara/internal/platform"
	"testing"
	"time"
)

func TestMentionReviewClaimFreshness(t *testing.T) {
	now := time.Now().UTC()
	d := mentionReviewDispatchBinding{Key: mentionReviewIntentKey{Scope: platform.RandomID(), Incarnation: platform.RandomID(), Channel: platform.RandomID(), Message: platform.RandomID(), MessageVersion: 1, Sender: 1, Recipient: 2, Membership: 3}, DispatchID: platform.RandomID(), Surface: "in-app", Reasons: 3}
	claim := mentionReviewClaim{Binding: d, LeaseID: platform.RandomID(), LeaseUntil: now.Add(mentionReviewClaimTTL)}
	if !mentionReviewClaimCurrent(claim, d, now) || !mentionReviewFreshIntent(now, now) {
		t.Fatal("valid local claim boundary")
	}
	if mentionReviewClaimCurrent(claim, d, claim.LeaseUntil) || mentionReviewClaimCurrent(claim, d, now.Add(-time.Millisecond)) || mentionReviewFreshIntent(now.Add(time.Millisecond), now) || mentionReviewFreshIntent(now.Add(-mentionReviewIntentMaxAge), now) {
		t.Fatal("expired/future/overlong claim accepted")
	}
	other := d
	other.Surface = "push"
	if mentionReviewClaimCurrent(claim, other, now) || mentionReviewAckMatches(other, other) {
		t.Fatal("foreign surface accepted")
	}
	other = d
	other.Key.Membership++
	if mentionReviewClaimCurrent(claim, other, now) {
		t.Fatal("foreign membership accepted")
	}
}

func TestMentionReviewCurrentAudienceMayOnlyNarrow(t *testing.T){
    d:=mentionReviewDispatchBinding{Key:mentionReviewIntentKey{Scope:platform.RandomID(),Incarnation:platform.RandomID(),Channel:platform.RandomID(),Message:platform.RandomID(),MessageVersion:1,Sender:1,Recipient:2,Membership:3},DispatchID:platform.RandomID(),Surface:"in-app",Reasons:mentionReviewAll|mentionReviewHere}
    k:=d.Key
    event:=MessageBody{scope:k.Scope,channelMentionReview:true,ChannelMentions:[]ChannelMentionRef{{"all",k.Scope},{"here",k.Scope},{"here",k.Scope}}}
    owner:=mentionReviewVerifiedOwner{payload:mentionReviewOwnerPayload{Scope:k.Scope,Incarnation:k.Incarnation,Channel:k.Channel,Viewer:k.Sender,Entries:[]mentionReviewOwnerEntry{{Account:k.Recipient,Membership:k.Membership,ActiveHuman:true,Status:"online"}}}}
    want:=func(reasons int16){t.Helper();got,e:=mentionReviewCurrentReasons(d,event,owner);if e!=nil||got!=reasons{t.Fatalf("current reasons got %d want %d: %v",got,reasons,e)}}
    deny:=func(){t.Helper();if _,e:=mentionReviewCurrentReasons(d,event,owner);e==nil{t.Fatal("stale or foreign recipient admitted")}}
    want(mentionReviewAll|mentionReviewHere)
    for _,status:=range []string{"away","dnd","offline"}{owner.payload.Entries[0].Status=status;want(mentionReviewAll)}
    d.Reasons=mentionReviewHere;deny();owner.payload.Entries[0].Status="online";want(mentionReviewHere)
    // Fresh proof may not add @all merely because the same message included it.
    d.Reasons=mentionReviewHere;want(mentionReviewHere)
    owner.payload.Entries[0].Membership++;deny();owner.payload.Entries[0].Membership--
    owner.payload.Entries[0].ActiveHuman=false;deny();owner.payload.Entries[0].ActiveHuman=true
    owner.payload.Entries[0].Account++;deny();owner.payload.Entries[0].Account--
    event.ChannelMentions=[]ChannelMentionRef{{"all",k.Scope}};deny()
}