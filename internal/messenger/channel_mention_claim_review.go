package messenger

// Review-only durable local dispatch admission. A claim is NOT permission to
// present a notification. No worker registers this code or sends any alert.
import (
	"context"
    "crypto/ed25519"
    "slices"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

const mentionReviewClaimTTL = 2 * time.Second
const mentionReviewIntentMaxAge = 5 * time.Second

type mentionReviewClaim struct {
	Binding    mentionReviewDispatchBinding
	LeaseID    string
	LeaseUntil time.Time
}

// readMentionReviewDispatchBinding accepts no caller-supplied recipient list.
// The caller is a future authenticated worker, not a browser or sender.
// Lock exact immutable intent and read DB clock; no re-enumeration.
func (s Store) readMentionReviewDispatchBinding(ctx context.Context, tx pgx.Tx, dispatchID, surface, currentIncarnation string) (mentionReviewDispatchBinding, time.Time, time.Time, error) {
	var d mentionReviewDispatchBinding
	var created, now time.Time
	d.DispatchID, d.Surface = dispatchID, surface
	if !platform.ValidID(dispatchID) || !platform.ValidID(currentIncarnation) || !platform.ValidID(s.Scope) || surface != "in-app" {
		return d, created, now, errMentionReviewUnavailable
	}
	k := &d.Key
	if e := tx.QueryRow(ctx, "SELECT scope::text,incarnation::text,channel_id::text,message_id::text,message_version,sender_id,recipient_id,membership_id,reasons,created_at,clock_timestamp() FROM messenger_channel_mention_review_intent WHERE dispatch_id=$1::uuid AND scope=$2::uuid AND incarnation=$3::uuid FOR UPDATE", dispatchID, s.Scope, currentIncarnation).Scan(&k.Scope, &k.Incarnation, &k.Channel, &k.Message, &k.MessageVersion, &k.Sender, &k.Recipient, &k.Membership, &d.Reasons, &created, &now); e != nil {
		return d, created, now, errMentionReviewUnavailable
	}
	if !mentionReviewAckMatches(d, d) {
		return d, created, now, errMentionReviewUnavailable
	}
	return d, created, now, nil
}

func mentionReviewFreshIntent(created, now time.Time) bool {
	return !created.IsZero() && !now.IsZero() && !created.After(now) && now.Sub(created) < mentionReviewIntentMaxAge
}

func mentionReviewClaimCurrent(claim mentionReviewClaim, expected mentionReviewDispatchBinding, now time.Time) bool {
	return mentionReviewAckMatches(expected, claim.Binding) && platform.ValidID(claim.LeaseID) && !now.IsZero() && now.Before(claim.LeaseUntil) && claim.LeaseUntil.Sub(now) <= mentionReviewClaimTTL
}

// Creates exactly one immutable lease for one existing intent+surface. If
// visibility is unknown/denied/expired, records terminal suppressed instead.
// False,nil means suppressed/already claimed, never a successful notification.
// Caller must COMMIT a nil result, INCLUDING false, in one transaction. No
// lease renewal/retry/catch-up; later owner denial must terminally suppress.
func (s Store) claimMentionReviewDispatch(ctx context.Context, tx pgx.Tx, dispatchID, surface, currentIncarnation string) (mentionReviewClaim, bool, error) {
	d, created, now, e := s.readMentionReviewDispatchBinding(ctx, tx, dispatchID, surface, currentIncarnation)
	if e != nil {
		return mentionReviewClaim{}, false, e
	}
	state := "pending"
	if !mentionReviewFreshIntent(created, now) || s.validateMentionReviewDispatchVisibility(ctx, tx, d.Key, currentIncarnation) != nil {
		state = "suppressed"
	}
	var fresh time.Time
	if e = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&fresh); e != nil {
		return mentionReviewClaim{}, false, e
	}
	if !mentionReviewFreshIntent(created, fresh) {
		state = "suppressed"
	}
	if state == "suppressed" {
		// Existing pending claims are cancelled on a repeated denied check; never
		// resurrect terminal suppression or a consumed/app-accepted state.
		_, e = tx.Exec(ctx, "INSERT INTO messenger_channel_mention_review_dispatch(dispatch_id,surface,state) VALUES($1::uuid,$2,'suppressed') ON CONFLICT(dispatch_id,surface) DO UPDATE SET state='suppressed' WHERE messenger_channel_mention_review_dispatch.state='pending'", dispatchID, surface)
		return mentionReviewClaim{}, false, e
	}
	// No renewable lease. A stalled worker loses its only attempt, even if a
	// later worker arrives while audience/Quiet/DND have since changed.
	claim := mentionReviewClaim{Binding: d, LeaseID: platform.RandomID(), LeaseUntil: fresh.Add(mentionReviewClaimTTL)}
	tag, e := tx.Exec(ctx, "INSERT INTO messenger_channel_mention_review_dispatch(dispatch_id,surface,state,lease_id,lease_until) VALUES($1::uuid,$2,'pending',$3::uuid,$4) ON CONFLICT(dispatch_id,surface) DO NOTHING", dispatchID, surface, claim.LeaseID, claim.LeaseUntil)
	if e != nil {
		return mentionReviewClaim{}, false, e
	}
	if tag.RowsAffected() != 1 {
		// Expiry is terminal; no new offer on a delayed or crashed worker retry.
		_, e = tx.Exec(ctx, "UPDATE messenger_channel_mention_review_dispatch SET state='suppressed' WHERE dispatch_id=$1::uuid AND surface=$2 AND state='pending' AND (lease_until IS NULL OR lease_until<=$3)", dispatchID, surface, fresh)
		return mentionReviewClaim{}, false, e
	}
	return claim, true, nil
}

// Exact active lease and fresh recipient ACL are necessary but NOT sufficient
// for owner reserve/consume. No bool supplied by caller grants permission.
// A trusted owner oracle and authenticated final recipient ACK are still
// mandatory before adding any positive consumed/app-accepted transition.
func (s Store) recheckMentionReviewClaim(ctx context.Context, tx pgx.Tx, claim mentionReviewClaim, currentIncarnation string) (time.Time, error) {
    return s.recheckMentionReviewClaimState(ctx,tx,claim,currentIncarnation,"pending",nil)
}
func (s Store) recheckMentionReviewClaimState(ctx context.Context, tx pgx.Tx, claim mentionReviewClaim, currentIncarnation,state string,digest []byte) (time.Time, error) {
    if (state!="pending"||digest!=nil)&&(state!="consumed"||len(digest)!=32){return time.Time{},errMentionReviewUnavailable}
	d, created, now, e := s.readMentionReviewDispatchBinding(ctx, tx, claim.Binding.DispatchID, claim.Binding.Surface, currentIncarnation)
	if e != nil || !mentionReviewClaimCurrent(claim, d, now) || !mentionReviewFreshIntent(created, now) {
		return time.Time{}, errMentionReviewUnavailable
	}
	var lease string
	var until time.Time
	if e = tx.QueryRow(ctx, "SELECT lease_id::text,lease_until FROM messenger_channel_mention_review_dispatch WHERE dispatch_id=$1::uuid AND surface=$2 AND state=$4 AND permit_digest IS NOT DISTINCT FROM $5::bytea AND lease_id=$3::uuid AND lease_until>clock_timestamp() FOR UPDATE", d.DispatchID, d.Surface, claim.LeaseID,state,digest).Scan(&lease, &until); e != nil || lease != claim.LeaseID || !until.Equal(claim.LeaseUntil) {
		return time.Time{}, errMentionReviewUnavailable
	}
	if e = s.validateMentionReviewDispatchVisibility(ctx, tx, d.Key, currentIncarnation); e != nil {
		return time.Time{}, errMentionReviewUnavailable
	}
	if e = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); e != nil || !mentionReviewClaimCurrent(claim, d, now) || !mentionReviewFreshIntent(created, now) {
		return time.Time{}, errMentionReviewUnavailable
	}
	return now, nil
}

// Suppress only the exact existing lease, never caller-asserted permission or
// a different recipient/surface. Must commit independently if owner unknown,
// unreachable, denies, or receipt/current ACL fails. Cannot reopen later.
func (s Store) suppressMentionReviewClaim(ctx context.Context, tx pgx.Tx, claim mentionReviewClaim, currentIncarnation string) error {
	d, _, _, e := s.readMentionReviewDispatchBinding(ctx, tx, claim.Binding.DispatchID, claim.Binding.Surface, currentIncarnation)
	if e != nil || !mentionReviewAckMatches(d, claim.Binding) || !platform.ValidID(claim.LeaseID) {
		return errMentionReviewUnavailable
	}
	tag, e := tx.Exec(ctx, "UPDATE messenger_channel_mention_review_dispatch SET state='suppressed' WHERE dispatch_id=$1::uuid AND surface=$2 AND lease_id=$3::uuid AND lease_until=$4 AND state='pending'", d.DispatchID, d.Surface, claim.LeaseID, claim.LeaseUntil)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return errMentionReviewUnavailable
	}
	return nil
}

// Deliberately fail closed until the real independently authenticated owner
// reserve+consume receipt and final presentation protocol are integrated.
var errMentionReviewOwnerOracleRequired = errors.New("channel mention owner oracle required")

// A fresh owner audience can only narrow the immutable send-time selection.
// This is an eligibility observation, not an owner notification permit or ACK.
func mentionReviewCurrentReasons(d mentionReviewDispatchBinding, event MessageBody, current mentionReviewVerifiedOwner) (int16,error) {
    if !mentionReviewAckMatches(d,d)||event.scope!=d.Key.Scope||current.payload.Channel!=d.Key.Channel||current.payload.Scope!=d.Key.Scope||current.payload.Incarnation!=d.Key.Incarnation||current.payload.Viewer!=d.Key.Sender{return 0,errMentionReviewUnavailable}
    all,here,err:=mentionReviewKinds(event);if err!=nil{return 0,err}
    explicitlyMentioned:=false
    for _,m:=range event.Mentions{if m.Scope!=d.Key.Scope{return 0,errMentionReviewUnavailable};if m.AccountID==d.Key.Recipient{explicitlyMentioned=true}}
    if d.Reasons&mentionReviewAll!=0&&!all||d.Reasons&mentionReviewHere!=0&&!here||d.Reasons&mentionReviewPerson!=0&&!explicitlyMentioned{return 0,errMentionReviewUnavailable}
    for _,entry:=range current.payload.Entries{
        if entry.Account!=d.Key.Recipient{continue}
        if entry.Membership!=d.Key.Membership||!entry.ActiveHuman{return 0,errMentionReviewUnavailable}
        // @all and an actual explicit mention remain independent reasons. A
        // formerly-online recipient can never retain an @here-only alert.
        reasons:=d.Reasons
        if entry.Status!="online"{reasons &^= mentionReviewHere}
        if reasons==0{return 0,errMentionReviewUnavailable}
        return reasons,nil
    }
    return 0,errMentionReviewUnavailable
}

// Re-read the committed event and its exact current recipient membership,
// then independently verify a new owner audience proof for the complete
// current member snapshot. No new intents, no delivery, and no caller-supplied
// online state; a later consumer must still bind a current authenticated
// recipient and deny-first global DND/quiet policy at the one bounded write.
// If reason mask narrows, either bind that reduced mask into a separately
// authenticated permit or suppress; never acknowledge the original stale mask.
func(s Store) recheckMentionReviewClaimWithAudience(ctx context.Context,tx pgx.Tx,claim mentionReviewClaim,currentIncarnation string,expected mentionReviewAudienceBinding,proof mentionReviewSignedOwner,keys map[string]ed25519.PublicKey)(int16,error){
    return s.recheckMentionReviewClaimAudienceState(ctx,tx,claim,currentIncarnation,expected,proof,keys,"pending",nil)
}
func(s Store) recheckMentionReviewClaimAudienceState(ctx context.Context,tx pgx.Tx,claim mentionReviewClaim,currentIncarnation string,expected mentionReviewAudienceBinding,proof mentionReviewSignedOwner,keys map[string]ed25519.PublicKey,state string,digest []byte)(int16,error){
    if _,e:=s.recheckMentionReviewClaimState(ctx,tx,claim,currentIncarnation,state,digest);e!=nil{return 0,e}
    d:=claim.Binding;k:=d.Key
    access,e:=messageChannelAccess(ctx,tx,k.Sender,k.Channel,false);if e!=nil{return 0,errMentionReviewUnavailable}
    c,e:=memberChannel(ctx,tx,k.Sender,k.Channel);if e!=nil||c.Version!=access.ChannelVersion{return 0,errMentionReviewUnavailable}
    actual,e:=actionVisible(ctx,tx,k.Sender,k.Channel,k.Message,access,false);if e!=nil||actual.AuthorID!=k.Sender||actual.Version!=k.MessageVersion{return 0,errMentionReviewUnavailable}
    body,e:=normalizeChannelMentionReviewBody(actual.Body,s.Scope);if e!=nil||!channelMentionReviewEligible(body,c,s.Scope,true,true){return 0,errMentionReviewUnavailable}
    all,here,e:=mentionReviewKinds(body);if e!=nil{return 0,e}
    var kinds int16;if all{kinds|=mentionReviewAll};if here{kinds|=mentionReviewHere}
    if expected.Scope!=k.Scope||expected.Incarnation!=currentIncarnation||expected.Channel!=k.Channel||expected.ChannelVersion!=c.Version||expected.Viewer!=k.Sender||expected.ClientMessageID!=actual.ClientMessageID||expected.Kinds!=kinds{return 0,errMentionReviewUnavailable}
    members,e:=readMentionReviewMembers(ctx,tx,k.Channel,"");if e!=nil||!slices.Equal(members,expected.Members){return 0,errMentionReviewUnavailable}
    var now time.Time;if e=tx.QueryRow(ctx,"SELECT clock_timestamp()").Scan(&now);e!=nil{return 0,e}
    owner,e:=verifyMentionReviewOwner(expected,proof,keys,now,here);if e!=nil{return 0,e}
    reasons,e:=mentionReviewCurrentReasons(d,body,owner);if e!=nil{return 0,e}
    // Do not renew a claim, replay a message, or return eligibility after the
    // original immutable lease expires while repeating the actual ACL check.
    checked,e:=s.recheckMentionReviewClaimState(ctx,tx,claim,currentIncarnation,state,digest);if e!=nil{return 0,e}
    if _,e=verifyMentionReviewOwner(expected,proof,keys,checked,here);e!=nil{return 0,e}
    return reasons,nil
}