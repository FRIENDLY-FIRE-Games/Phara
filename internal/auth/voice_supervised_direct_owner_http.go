package auth

import (
 "context"
 "net/http"
 "strconv"
 "phara/internal/voicepermitreview"
)

// Register only with a reviewed fixed target and trusted current membership,
// recovery, operational and actual ordinary M069 schema authority. The caller
// may not derive these from browser fields. No registration from Service.Register.
type VoiceDirectOwnerHTTPInputs struct {
 Intent voicepermitreview.Intent
 Maintenance voicepermitreview.DirectMaintenance
 Current func(context.Context)(PrivateVoiceMaintenanceReviewInputs,error)

}

func(s *Service) RegisterVoiceDirectOwnerHTTP(ctx context.Context,mux *http.ServeMux,in VoiceDirectOwnerHTTPInputs)error{
 if s==nil||s.db==nil||mux==nil||in.Current==nil||!voicepermitreview.DirectMaintenanceMatches(in.Maintenance,in.Intent)||in.Maintenance.SchemaSHA256!=rankVoiceM069CatalogPin{return errVoiceClaimReview}
 check,cancel:=context.WithTimeout(ctx,freshOwnerWorkTimeout);defer cancel();if e:=s.CheckVoiceDirectOwnerSchema(check,rankVoiceM069CatalogPin);e!=nil||check.Err()!=nil{return errVoiceClaimReview}
 identity:=func(w http.ResponseWriter,r *http.Request)(browserSession,[]byte,bool){a,ok:=s.requireAccount(w,r);if !ok{return browserSession{},nil,false};h:=r.Header.Values("X-Phara-Account");token:=s.cookieToken(r,"phara_session");if !a.Admin||!a.MFA||len(h)!=1||h[0]!=strconv.FormatInt(a.ID,10)||token==""{respond(w,403,map[string]string{"error":"owner"});return browserSession{},nil,false};return a,hashToken(token),true}
 current:=func(r *http.Request)(PrivateVoiceMaintenanceReviewInputs,error){p,e:=in.Current(r.Context());if e!=nil||p.Intent!=in.Intent||p.ExpectedSchemaSHA256!=in.Maintenance.SchemaSHA256||p.RecoverySHA256!=in.Maintenance.RecoverySHA256||p.VerifyOperational==nil{return PrivateVoiceMaintenanceReviewInputs{},errVoiceClaimReview};old:=p.VerifyOperational;p.VerifyOperational=func(ctx context.Context,spec voicepermitreview.PrivateAuthoritySpec,intent voicepermitreview.Intent,schema,recovery,observer string)error{if e:=s.CheckVoiceDirectOwnerSchema(ctx,schema);e!=nil{return e};return old(ctx,spec,intent,schema,recovery,observer)};return p,nil}
 mux.HandleFunc("POST /api/auth/admin/voice-supervised-direct/prepare",s.sameOrigin(func(w http.ResponseWriter,r *http.Request){a,session,ok:=identity(w,r);if !ok{return};var body struct{};if !readJSON(w,r,&body,64){return};p,e:=current(r);if e!=nil{respond(w,503,map[string]string{"error":"unavailable"});return};prepared,e:=s.preparePrivateVoiceMaintenanceReview(r.Context(),a.ID,session,p);if e!=nil{respond(w,409,map[string]string{"error":"unavailable"});return};respond(w,200,struct{Handle string `json:"handle"`;Permit string `json:"permit"`;Intent voicepermitreview.Intent `json:"intent"`;Maintenance voicepermitreview.DirectMaintenance `json:"maintenance"`}{prepared.Handle,prepared.PermitID,prepared.Intent,in.Maintenance})
 }))
 mux.HandleFunc("POST /api/auth/admin/voice-supervised-direct/approve",s.sameOrigin(func(w http.ResponseWriter,r *http.Request){a,session,ok:=identity(w,r);if !ok{return};var req struct{Handle string `json:"handle"`;Password string `json:"password"`;Code string `json:"code"`};if !readJSON(w,r,&req,2048){return};p,e:=current(r);if e!=nil||!voicepermitreview.VerifyPrivateMembershipReceipt(p.MembershipKey,p.Membership,p.Intent,s.now().UTC()){respond(w,503,map[string]string{"error":"unavailable"});return};if e=p.VerifyOperational(r.Context(),p.Spec,p.Intent,p.ExpectedSchemaSHA256,p.RecoverySHA256,p.ExpectedObserverSHA256);e!=nil{respond(w,503,map[string]string{"error":"unavailable"});return};result,e:=s.approveVoiceCanaryIntentReview(r.Context(),a.ID,session,req.Handle,req.Password,req.Code,&in.Intent);if e!=nil{respond(w,409,map[string]string{"error":"unavailable"});return};switch result{case freshOwnerCommitted:respond(w,200,map[string]bool{"approved":true});case freshOwnerRateLimited:limited(w);case freshOwnerDenied:invalidCredentials(w);default:respond(w,409,map[string]string{"error":"unavailable"})}
 }))
 return nil
}
