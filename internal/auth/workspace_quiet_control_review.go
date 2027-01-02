package auth

// Account-wide schedule persistence, with truthful current surface disclosure:
// only optional Workspace foreground alerts are wired. Not global DND, calls,
// all Messenger notifications or inbox/unread suppression.
import (
 "bytes"
 "context"
 "encoding/json"
 "errors"
 "net/http"
 "time"

 "github.com/jackc/pgx/v5"
 "phara/internal/platform"
 "phara/internal/presence"
)
const ordinaryWorkspaceQuietRoute="/api/auth/personal/workspace-quiet-review"
const ordinaryWorkspaceQuietSurface="workspace-optional-alerts"
var errWorkspaceQuietPending=errors.New("signed writer policy receipt pending")
var errWorkspaceQuietMandatory=errors.New("mandatory quiet policy")
var errWorkspaceQuietInvalid=errors.New("invalid quiet policy request")
type ordinaryWorkspaceQuietCapability struct{
 Version int `json:"version"`
 Account int64 `json:"accountId"`
 Scope string `json:"scope"`
 Surface string `json:"surface"`
}
type workspaceQuietSchedule struct{
 Enabled bool `json:"enabled"`
 Zone string `json:"zone"`
 Start int `json:"startMinute"`
 End int `json:"endMinute"`
}
func(w workspaceQuietSchedule) actual()prospectiveSchedule{return prospectiveSchedule{Enabled:w.Enabled,Zone:w.Zone,Start:w.Start,End:w.End}}
func workspaceQuietWire(s prospectiveSchedule)workspaceQuietSchedule{return workspaceQuietSchedule{Enabled:s.Enabled,Zone:s.Zone,Start:s.Start,End:s.End}}
type workspaceQuietChange struct{
 GlobalGeneration int64 `json:"globalGeneration"`
 RecipientGeneration int64 `json:"recipientGeneration"`
 GlobalVersion int64 `json:"globalVersion"`
 PersonalVersion int64 `json:"personalVersion"`
 AvailabilityRevision int64 `json:"availabilityRevision"`
 Overridden bool `json:"overridden"`
 Schedule workspaceQuietSchedule `json:"schedule"`
}
type workspaceQuietSnapshot struct{
 Scope string `json:"serverScope"`
 Account int64 `json:"accountId"`
 Surface string `json:"surface"`
 workspaceQuietChange
 Mandatory bool `json:"mandatory"`
 GlobalSchedule workspaceQuietSchedule `json:"globalSchedule"`
 Pending bool `json:"pendingWriterReceipt"`
}
func parseWorkspaceQuietChange(raw []byte)(workspaceQuietChange,error){
 var out workspaceQuietChange;var fields map[string]json.RawMessage
 if !platform.DecodeStrictJSON(raw,&fields)||len(fields)!=7{return out,errWorkspaceQuietInvalid}
 exact:=func(m map[string]json.RawMessage,keys ...string)bool{if len(m)!=len(keys){return false};for _,k:=range keys{v,ok:=m[k];if !ok||bytes.Equal(bytes.TrimSpace(v),[]byte("null")){return false}};return true}
 if !exact(fields,"globalGeneration","recipientGeneration","globalVersion","personalVersion","availabilityRevision","overridden","schedule"){return out,errWorkspaceQuietInvalid}
 var schedule map[string]json.RawMessage
 if !platform.DecodeStrictJSON(fields["schedule"],&schedule)||!exact(schedule,"enabled","zone","startMinute","endMinute")||json.Unmarshal(raw,&out)!=nil{return workspaceQuietChange{},errWorkspaceQuietInvalid}
 const max=9007199254740991
 if out.GlobalGeneration<1||out.GlobalGeneration>=max||out.RecipientGeneration<1||out.RecipientGeneration>=max||out.GlobalVersion<1||out.GlobalVersion>=max||out.PersonalVersion<0||out.PersonalVersion>=max||out.AvailabilityRevision<1||out.AvailabilityRevision>=max||!out.Schedule.actual().valid()||!out.Overridden&&out.Schedule.Enabled{return workspaceQuietChange{},errWorkspaceQuietInvalid}
 return out,nil
}
func (s *Service) ConfigureOrdinaryWorkspaceQuietControl(flag string)error{
 if flag==""||flag=="0"{return nil}
 if flag!="1"||s==nil||s.workspaceAlertReviewConfig==nil||!s.quietFenceRuntimeActive.Load(){return errOrdinaryFenceRuntime}
 s.workspaceQuietControlEnabled=true;return nil
}
func(s *Service) workspaceQuietAvailable()bool{return s!=nil&&s.workspaceQuietControlEnabled&&s.quietFenceRuntimeActive.Load()&&s.workspaceAlertReviewConfig!=nil}
func(s *Service) currentWorkspaceQuietCapability(alert *ordinaryWorkspaceAlertCapability)*ordinaryWorkspaceQuietCapability{
 if !s.workspaceQuietAvailable()||alert==nil{return nil}
 return &ordinaryWorkspaceQuietCapability{Version:1,Account:alert.Account,Scope:alert.Scope,Surface:ordinaryWorkspaceQuietSurface}
}
func(s *Service) registerOrdinaryWorkspaceQuietControl(mux *http.ServeMux){if s.workspaceQuietAvailable(){mux.HandleFunc(ordinaryWorkspaceQuietRoute,s.ownWorkspaceQuietControlHTTP)}}
func workspaceQuietReceiptPending(ctx context.Context,tx pgx.Tx,c prospectiveFenceOwnerConfig,recipient,generation int64,digest [32]byte)(bool,error){
 if generation==1{expected,ok:=c.Seed.Initial(recipient);if !ok||expected!=digest{return false,errProspectivePolicy};return false,nil}
 r,e:=readProspectiveOwnerEvent(ctx,tx,c.Seed.Binding,recipient,generation,false)
 if e!=nil||r.Event.PolicyDigest!=digest{return false,errProspectivePolicy}
 // Every earlier generation must be attached before current success. No
 // half receipt and no inference from HTTP delivery or current owner map.
 var invalid,pending bool
 if e=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM public.phara_quiet_prospective_fence_events WHERE delivery_epoch=$1::uuid AND recipient_id=$2 AND (writer_receipt_sha256 IS NULL)<>(received_at IS NULL)),EXISTS(SELECT 1 FROM public.phara_quiet_prospective_fence_events WHERE delivery_epoch=$1::uuid AND recipient_id=$2 AND writer_receipt_sha256 IS NULL)`,c.Seed.Binding.DeliveryEpoch,recipient).Scan(&invalid,&pending);e!=nil||invalid{return false,errProspectivePolicy}
 return pending,nil
}
func(s *Service) lockWorkspaceQuietSnapshot(ctx context.Context,tx pgx.Tx,c prospectiveFenceOwnerConfig,account int64,sessionHash []byte,scope string)(workspaceQuietSnapshot,error){
 var out workspaceQuietSnapshot;b:=c.Seed.Binding
 if scope!=b.Scope||account<=0||account>9007199254740991{return out,presence.ErrDenied}
 if _,e:=lockProspectiveOwnerDeliveryMap(ctx,tx,c,account);e!=nil{return out,e}
 p,e:=lockProspectivePolicyCurrent(ctx,tx,b.Scope,b.Incarnation,b.DeliveryEpoch,account);if e!=nil{return out,e}
 f,e:=lockPresenceReviewIdentity(ctx,tx,account,sessionHash);if e!=nil||f.proof.Binding.Scope!=b.Scope||f.proof.Binding.Incarnation!=b.Incarnation{return out,presence.ErrDenied}
 // Manual DND and persisted quiet schedule are independent; DND precedence is evaluated in the permit decision.
 g,e:=workspaceQuietReceiptPending(ctx,tx,c,0,p.GlobalGeneration,p.GlobalDigest);if e!=nil{return out,e}
 r,e:=workspaceQuietReceiptPending(ctx,tx,c,account,p.RecipientGeneration,p.RecipientDigest);if e!=nil{return out,e}
 const max=9007199254740991
 if p.GlobalGeneration>=max||p.RecipientGeneration>=max||p.Global.Version>=max||p.Recipient.PersonalVersion<0||p.Recipient.PersonalVersion>=max||p.Recipient.AvailabilityRevision>=max{return out,errProspectivePolicy}
 out=workspaceQuietSnapshot{Scope:scope,Account:account,Surface:ordinaryWorkspaceQuietSurface,workspaceQuietChange:workspaceQuietChange{GlobalGeneration:p.GlobalGeneration,RecipientGeneration:p.RecipientGeneration,GlobalVersion:p.Global.Version,PersonalVersion:p.Recipient.PersonalVersion,AvailabilityRevision:p.Recipient.AvailabilityRevision,Overridden:p.Recipient.Overridden,Schedule:workspaceQuietWire(p.Recipient.Schedule)},Mandatory:p.Global.Mandatory,GlobalSchedule:workspaceQuietWire(p.Global.Schedule),Pending:g||r}
 return out,presenceReviewIdentityStillCurrent(ctx,tx,f)
}
func(s *Service) workspaceQuietControl(parent context.Context,account int64,sessionHash []byte,scope string,change *workspaceQuietChange)(workspaceQuietSnapshot,error){
 var out workspaceQuietSnapshot
 if !s.workspaceQuietAvailable(){return out,errOrdinaryFenceRuntime}
 ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
 c:=s.workspaceAlertReviewConfig.Fence;b:=c.Seed.Binding
 e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
  prior,e:=s.lockWorkspaceQuietSnapshot(ctx,tx,c,account,sessionHash,scope);if e!=nil{return e}
  if change==nil{out=prior;return nil}
  if prior.Mandatory{return errWorkspaceQuietMandatory}
  if prior.Pending{return errWorkspaceQuietPending}
  if prior.GlobalGeneration!=change.GlobalGeneration||prior.RecipientGeneration!=change.RecipientGeneration||prior.GlobalVersion!=change.GlobalVersion||prior.PersonalVersion!=change.PersonalVersion||prior.AvailabilityRevision!=change.AvailabilityRevision{return presence.ErrConflict}
  want:=prospectiveRecipientExpectation{GlobalGeneration:change.GlobalGeneration,RecipientGeneration:change.RecipientGeneration,GlobalVersion:change.GlobalVersion,PersonalVersion:change.PersonalVersion,AvailabilityRevision:change.AvailabilityRevision}
  if e=mutateProspectiveRecipientPolicyTx(ctx,tx,prospectiveMutationBinding{Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch},account,sessionHash,want,change.Overridden,change.Schedule.actual());e!=nil{return e}
  out,e=s.lockWorkspaceQuietSnapshot(ctx,tx,c,account,sessionHash,scope);return e
 })
 if e!=nil{return workspaceQuietSnapshot{},e}
 return out,nil
}
func(s *Service) ownWorkspaceQuietControlHTTP(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Cache-Control","no-store")
 if !s.workspaceQuietAvailable(){http.Error(w,"unavailable",http.StatusServiceUnavailable);return}
 if r.Method!=http.MethodGet&&r.Method!=http.MethodPut{http.Error(w,"method",http.StatusMethodNotAllowed);return}
 if r.URL.RawPath!=""||r.URL.RawQuery!=""||r.URL.ForceQuery{http.Error(w,"request",400);return}
 if r.Method==http.MethodPut{if v:=r.Header.Values("Origin");len(v)!=1||v[0]!=s.origin{http.Error(w,"origin",403);return}}
 scopes:=r.Header.Values("X-Phara-Presence-Scope");actor:=ownCurrentSessionActor(r.Header.Values("X-Phara-Account"))
 if len(scopes)!=1||!platform.ValidID(scopes[0])||actor==0{invalidCredentials(w);return}
 ctx,cancel:=context.WithTimeout(r.Context(),2*time.Second);defer cancel();r=r.WithContext(ctx)
 a,ok:=s.requireAccount(w,r);if !ok{return};if a.ID!=actor{invalidCredentials(w);return}
 var change *workspaceQuietChange
 if r.Method==http.MethodPut{var raw json.RawMessage;if !readJSON(w,r,&raw,1024){return};parsed,e:=parseWorkspaceQuietChange(raw);if e!=nil{respond(w,400,map[string]string{"error":"quiet-invalid"});return};change=&parsed}
 value,e:=s.workspaceQuietControl(ctx,actor,hashToken(s.cookieToken(r,"phara_session")),scopes[0],change)
 if e!=nil{
  switch{case errors.Is(e,errWorkspaceQuietMandatory):respond(w,409,map[string]string{"error":"quiet-mandatory"})
  case errors.Is(e,errWorkspaceQuietPending):respond(w,409,map[string]string{"error":"quiet-pending"})
  case errors.Is(e,presence.ErrConflict):respond(w,409,map[string]string{"error":"quiet-conflict"})
  case presenceReviewDenied(e):invalidCredentials(w)
  default:respond(w,503,map[string]string{"error":"quiet-unavailable"})};return
 }
 code:=http.StatusOK;if change!=nil&&value.Pending{code=http.StatusAccepted};respond(w,code,value)
}
