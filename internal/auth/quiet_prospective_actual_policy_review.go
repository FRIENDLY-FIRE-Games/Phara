package auth

// Prospective actual quiet policy read. No ordinary route, writes, default
// generation or authorization claim. The caller must independently verify a
// current recipient session and receiver, then hold the same transaction
// while authorizing and recording a permit. Unknown maps deny.
import (
    "bytes"
    "context"
    "crypto/sha256"
    "encoding/json"
    "errors"
    "regexp"
    "time"

    "github.com/jackc/pgx/v5"
    "phara/internal/platform"
)

var errProspectivePolicy=errors.New("prospective quiet policy unavailable")
var prospectiveZone=regexp.MustCompile(`^(UTC|[A-Za-z][A-Za-z0-9_+-]*(/[A-Za-z][A-Za-z0-9_+-]*)+)$`)

type prospectiveSchedule struct {
    Enabled bool
    Zone string
    Start,End int
}
func(q prospectiveSchedule) valid()bool{
    if !q.Enabled{return q==(prospectiveSchedule{Zone:"UTC"})}
    if q.Start<0||q.Start>=1440||q.End<0||q.End>=1440||q.Start==q.End||len(q.Zone)>64||!prospectiveZone.MatchString(q.Zone){return false}
    _,e:=time.LoadLocation(q.Zone);return e==nil
}
func(q prospectiveSchedule) quietAt(now time.Time)(bool,error){
    if !q.valid()||now.IsZero(){return false,errProspectivePolicy}
    if !q.Enabled{return false,nil}
    loc,e:=time.LoadLocation(q.Zone);if e!=nil{return false,e}
    local:=now.In(loc);minute:=local.Hour()*60+local.Minute()
    if q.Start<q.End{return minute>=q.Start&&minute<q.End,nil}
    return minute>=q.Start||minute<q.End,nil
}
type prospectiveGlobalPolicy struct {
    Scope,Incarnation,DeliveryEpoch string
    Version int64
    Mandatory bool
    Schedule prospectiveSchedule
}
type prospectiveRecipientPolicy struct {
    Scope,Incarnation,DeliveryEpoch string
    Recipient int64
    PersonalVersion,AvailabilityRevision int64
    Overridden bool
    Schedule prospectiveSchedule
    Mode string
}
type prospectivePolicySnapshot struct {
    Global prospectiveGlobalPolicy
    Recipient prospectiveRecipientPolicy
    GlobalGeneration,RecipientGeneration int64
    GlobalDigest,RecipientDigest [32]byte
    ObservedAt time.Time
}
func prospectivePolicyDigest(domain string, value any)([32]byte,error){
    data,e:=json.Marshal(value);if e!=nil{return [32]byte{},e}
    return sha256.Sum256(append([]byte(domain+"\x00"),data...)),nil
}

func lockProspectiveEpochActual(ctx context.Context,tx pgx.Tx,scope,inc,epoch string)error{
    if tx==nil||!platform.ValidID(scope)||!platform.ValidID(inc)||!platform.ValidID(epoch)||epoch==inc{return errProspectivePolicy}
    var ledgerOK bool
    if e:=tx.QueryRow(ctx,`SELECT current_database()='phara' AND current_user='phara' AND current_user=session_user AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND oid<>10 AND rolcanlogin AND NOT (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls)) AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member=current_user::regrole OR roleid=current_user::regrole) AND (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)=ARRAY(SELECT generate_series(1,73))`).Scan(&ledgerOK);e!=nil||!ledgerOK{return errProspectivePolicy}
    var actualScope,actualInc,actualEpoch string
    if e:=tx.QueryRow(ctx,`SELECT p.server_scope::text,e.incarnation::text FROM phara_platform_config p CROSS JOIN phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND e.phase='open' FOR SHARE OF p,e`).Scan(&actualScope,&actualInc);e!=nil||actualScope!=scope||actualInc!=inc{return errProspectivePolicy}
    if e:=tx.QueryRow(ctx,`SELECT delivery_epoch::text FROM public.phara_quiet_prospective_epochs WHERE server_scope=$1::uuid AND presence_incarnation=$2::uuid AND delivery_epoch=$3::uuid AND committed_at IS NOT NULL AND writer_receipt_sha256 IS NOT NULL AND retired_at IS NULL FOR SHARE`,scope,inc,epoch).Scan(&actualEpoch);e!=nil||actualEpoch!=epoch{return errProspectivePolicy}
    return nil
}

// Actual immutable account choice and personal/global schedules are locked
// before the current projections; callers must preserve this lock order.
// Inheritance is explicit: mandatory global wins; otherwise a personal
// override (including disabled) wins; otherwise global is inherited.
func lockProspectivePolicyActual(ctx context.Context,tx pgx.Tx,scope,inc,epoch string,recipient int64)(prospectivePolicySnapshot,error){
    var out prospectivePolicySnapshot
    if recipient<=0{return out,errProspectivePolicy}
    if e:=lockProspectiveEpochActual(ctx,tx,scope,inc,epoch);e!=nil{return out,e}
    var account int64
    // Exclusive account lock also serializes creation of a first personal row.
    if e:=tx.QueryRow(ctx,`SELECT a.id FROM phara_accounts a WHERE a.id=$1 AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) FOR UPDATE OF a`,recipient).Scan(&account);e!=nil||account!=recipient{return out,errProspectivePolicy}
    g:=prospectiveGlobalPolicy{Scope:scope,Incarnation:inc,DeliveryEpoch:epoch}
    if e:=tx.QueryRow(ctx,`SELECT version,mandatory,enabled,zone,start_minute,end_minute FROM phara_draft_notification_quiet_policy WHERE singleton FOR SHARE`).Scan(&g.Version,&g.Mandatory,&g.Schedule.Enabled,&g.Schedule.Zone,&g.Schedule.Start,&g.Schedule.End);e!=nil||g.Version<=0||!g.Schedule.valid(){return out,errProspectivePolicy}
    r:=prospectiveRecipientPolicy{Scope:scope,Incarnation:inc,DeliveryEpoch:epoch,Recipient:recipient,Schedule:prospectiveSchedule{Zone:"UTC"}}
    e:=tx.QueryRow(ctx,`SELECT version,overridden,enabled,zone,start_minute,end_minute FROM phara_draft_notification_quiet_preferences WHERE account_id=$1 FOR SHARE`,recipient).Scan(&r.PersonalVersion,&r.Overridden,&r.Schedule.Enabled,&r.Schedule.Zone,&r.Schedule.Start,&r.Schedule.End)
    if e!=nil&&!errors.Is(e,pgx.ErrNoRows){return out,errProspectivePolicy}
    if e==nil&&r.PersonalVersion<=0||!r.Schedule.valid()||!r.Overridden&&r.Schedule.Enabled{return out,errProspectivePolicy}
    if e=tx.QueryRow(ctx,`SELECT mode,availability_revision FROM phara_presence_review_choices WHERE account_id=$1 FOR SHARE`,recipient).Scan(&r.Mode,&r.AvailabilityRevision);e!=nil||r.AvailabilityRevision<=0||(r.Mode!="available"&&r.Mode!="away"&&r.Mode!="dnd"){return out,errProspectivePolicy}
    gd,e:=prospectivePolicyDigest("phara-prospective-quiet-global-v1",g);if e!=nil{return out,e}
    rd,e:=prospectivePolicyDigest("phara-prospective-quiet-recipient-v1",r);if e!=nil{return out,e}
    out.Global,out.Recipient,out.GlobalDigest,out.RecipientDigest=g,r,gd,rd
    return out,nil
}
func lockProspectivePolicyCurrent(ctx context.Context,tx pgx.Tx,scope,inc,epoch string,recipient int64)(prospectivePolicySnapshot,error){
    out,e:=lockProspectivePolicyActual(ctx,tx,scope,inc,epoch,recipient);if e!=nil{return prospectivePolicySnapshot{},e}
    var a,b []byte
    if e=tx.QueryRow(ctx,`SELECT generation,policy_binding_sha256 FROM public.phara_quiet_prospective_policy_fences WHERE delivery_epoch=$1::uuid AND recipient_id=0 FOR SHARE`,epoch).Scan(&out.GlobalGeneration,&a);e!=nil||out.GlobalGeneration<=0||!bytes.Equal(a,out.GlobalDigest[:]){return prospectivePolicySnapshot{},errProspectivePolicy}
    if e=tx.QueryRow(ctx,`SELECT generation,policy_binding_sha256 FROM public.phara_quiet_prospective_policy_fences WHERE delivery_epoch=$1::uuid AND recipient_id=$2 FOR SHARE`,epoch,recipient).Scan(&out.RecipientGeneration,&b);e!=nil||out.RecipientGeneration<=0||!bytes.Equal(b,out.RecipientDigest[:]){return prospectivePolicySnapshot{},errProspectivePolicy}
    if e=tx.QueryRow(ctx,`SELECT clock_timestamp()`).Scan(&out.ObservedAt);e!=nil{return prospectivePolicySnapshot{},e}
    return out,nil
}
func(p prospectivePolicySnapshot) permitsOptional(expires time.Time)(bool,error){
    if p.GlobalGeneration<=0||p.RecipientGeneration<=0||p.ObservedAt.IsZero()||!expires.After(p.ObservedAt)||expires.Sub(p.ObservedAt)>time.Second{return false,errProspectivePolicy}
    if p.Recipient.Mode=="dnd"{return false,nil}
    if p.Recipient.Mode!="available"&&p.Recipient.Mode!="away"{return false,errProspectivePolicy}
    schedule:=p.Global.Schedule
    if !p.Global.Mandatory&&p.Recipient.Overridden{schedule=p.Recipient.Schedule}
    a,e:=schedule.quietAt(p.ObservedAt);if e!=nil{return false,e}
    b,e:=schedule.quietAt(expires);if e!=nil{return false,e}
    return !a&&!b,nil
}
