package quietdelivery

// Distinct fixed mTLS paths for optional mention source policy. No ordinary
// socket or user-facing route; actual source/recipient ACL remains writer DB.
import (
 "bytes"
 "context"
 "crypto/ed25519"
 "encoding/base64"
 "encoding/json"
 "io"
 "net/http"
 "net/url"
 "time"

 "phara/internal/platform"
 "phara/internal/presence"
)
const MentionPermitIssuePath="/internal/quiet-review/v2/mention-permit"
const MentionPermitRevalidatePath="/internal/quiet-review/v2/mention-revalidate"
const MentionAudiencePath="/internal/presence-review/v1/audience"
type MentionPermitWireRequest struct{
 Source ProspectiveMentionSource
 Nonce string
 Witness RingReceiverV2OwnerProof
 WitnessSignature []byte
 Permit ProspectiveMentionPermit
 PermitSignature []byte
}
type MentionPermitWireResponse struct{
 Permit ProspectiveMentionPermit
 Confirmation ProspectiveMentionRevalidation
 Signature []byte
}
func(c *RingReceiverV2ClientReview) mentionEndpoint(path string)(string,error){
 if c==nil||c.client==nil||(path!=MentionPermitIssuePath&&path!=MentionPermitRevalidatePath&&path!=MentionAudiencePath){return "",ErrRingReceiverProof}
 u,e:=url.Parse(c.endpoint);if e!=nil||u.Hostname()!="app"||u.Scheme!="https"||u.Path!=RingReceiverV2Path{return "",ErrRingReceiverProof};u.Path=path;return u.String(),nil
}
func validMentionHTTPResponse(res *http.Response)bool{return res!=nil&&res.StatusCode==http.StatusOK&&len(res.Header.Values("Cache-Control"))==1&&res.Header.Get("Cache-Control")=="no-store"&&len(res.Header.Values("Content-Type"))==1&&res.Header.Get("Content-Type")=="application/json"&&len(res.Header.Values("Content-Encoding"))==0}
func(c *RingReceiverV2ClientReview) mentionPermitCall(ctx context.Context,ticket,path string,q MentionPermitWireRequest)(MentionPermitWireResponse,error){
 var zero MentionPermitWireResponse
 endpoint,e:=c.mentionEndpoint(path);if e!=nil||path==MentionAudiencePath||len(ticket)==0||len(ticket)>2048||!VerifyRingReceiverV2Signature(c.proofKey,q.Witness,q.WitnessSignature){return zero,ErrRingReceiverProof}
 raw,e:=json.Marshal(q);if e!=nil||len(raw)>8192{return zero,ErrRingReceiverProof}
 req,e:=http.NewRequestWithContext(ctx,http.MethodPost,endpoint,bytes.NewReader(raw));if e!=nil{return zero,ErrRingReceiverProof}
 req.Header.Set("Content-Type","application/json");req.Header.Set("Cache-Control","no-store");req.Header.Set("X-Phara-Capability",ticket)
 res,e:=c.client.Do(req);if e!=nil{return zero,ErrRingReceiverProof};defer res.Body.Close()
 if !validMentionHTTPResponse(res){return zero,ErrRingReceiverProof}
 b,e:=io.ReadAll(io.LimitReader(res.Body,8193));var out MentionPermitWireResponse
 if e!=nil||len(b)==0||len(b)>8192||!platform.DecodeStrictJSON(b,&out)||len(out.Signature)!=ed25519.SignatureSize{return zero,ErrRingReceiverProof}
 canonical,e:=json.Marshal(out);if e!=nil||!bytes.Equal(canonical,b){return zero,ErrRingReceiverProof};return out,nil
}
func(c *RingReceiverV2ClientReview) IssueMentionPermit(ctx context.Context,key ed25519.PublicKey,ticket string,w RingReceiverV2OwnerProof,ws []byte,source ProspectiveMentionSource)(ProspectiveMentionPermit,[]byte,error){
 if !source.ValidAt(time.Now()){return ProspectiveMentionPermit{},nil,ErrRingReceiverProof}
 out,e:=c.mentionPermitCall(ctx,ticket,MentionPermitIssuePath,MentionPermitWireRequest{Source:source,Witness:w,WitnessSignature:ws})
 if e!=nil||out.Confirmation!=(ProspectiveMentionRevalidation{})||!VerifyProspectiveMentionPermit(key,time.Now(),out.Permit,out.Signature,w,source){return ProspectiveMentionPermit{},nil,ErrRingReceiverProof}
 return out.Permit,out.Signature,nil
}
func(c *RingReceiverV2ClientReview) RevalidateMentionPermit(ctx context.Context,key ed25519.PublicKey,ticket,nonce string,w RingReceiverV2OwnerProof,ws []byte,p ProspectiveMentionPermit,ps []byte)(ProspectiveMentionRevalidation,[]byte,error){
 if !VerifyProspectiveMentionPermit(key,time.Now(),p,ps,w,p.Source)||!platform.ValidID(nonce)||nonce==p.Source.Dispatch{return ProspectiveMentionRevalidation{},nil,ErrRingReceiverProof}
 out,e:=c.mentionPermitCall(ctx,ticket,MentionPermitRevalidatePath,MentionPermitWireRequest{Source:p.Source,Nonce:nonce,Witness:w,WitnessSignature:ws,Permit:p,PermitSignature:ps})
 if e!=nil||out.Permit!=(ProspectiveMentionPermit{})||!VerifyProspectiveMentionRevalidation(key,time.Now(),p,nonce,out.Confirmation,out.Signature){return ProspectiveMentionRevalidation{},nil,ErrRingReceiverProof};return out.Confirmation,out.Signature,nil
}
// The receiver witness uses the recipient ticket; the audience query uses the
// actual sender ticket and exact channel membership snapshot. Keep the two
// authority contexts separate. Writer independently verifies the signed
// owner proof against that expected membership binding and its pinned keys.
func(c *RingReceiverV2ClientReview) FetchMentionAudience(ctx context.Context,key []byte,verifier platform.Verifier,ticket string,b presence.ChannelMentionAudienceBinding)(presence.ChannelMentionAudienceProof,error){
 var out presence.ChannelMentionAudienceProof
 endpoint,e:=c.mentionEndpoint(MentionAudiencePath);if e!=nil{return out,e}
 return fetchMentionAudienceSource(ctx,c.client,endpoint,key,verifier,ticket,b)
}
func fetchMentionAudienceSource(ctx context.Context,client *http.Client,endpoint string,key []byte,verifier platform.Verifier,ticket string,b presence.ChannelMentionAudienceBinding)(presence.ChannelMentionAudienceProof,error){
 var out presence.ChannelMentionAudienceProof
 if client==nil{return out,ErrRingReceiverProof}
 now:=time.Now();cap,e:=verifier.Verify(ticket,now);if e!=nil{return out,e}
 _,body,mac,e:=presence.SignChannelMentionAudienceRequest(key,now,cap,ticket,b);if e!=nil{return out,e}
 req,e:=http.NewRequestWithContext(ctx,http.MethodPost,endpoint,bytes.NewReader(body));if e!=nil{return out,e}
 req.Header.Set("Content-Type","application/json");req.Header.Set("Cache-Control","no-store");req.Header.Set("X-Phara-Capability",ticket);req.Header.Set("X-Phara-Audience-MAC",base64.RawURLEncoding.EncodeToString(mac))
 res,e:=client.Do(req);if e!=nil{return out,e};defer res.Body.Close()
 if !validMentionHTTPResponse(res){return out,ErrRingReceiverProof}
 sigs:=res.Header.Values("X-Phara-Audience-Signature");if len(sigs)!=1{return out,ErrRingReceiverProof}
 sig,e:=base64.RawURLEncoding.Strict().DecodeString(sigs[0]);if e!=nil||len(sig)!=ed25519.SignatureSize||base64.RawURLEncoding.EncodeToString(sig)!=sigs[0]{return out,ErrRingReceiverProof}
 raw,e:=io.ReadAll(io.LimitReader(res.Body,presence.ChannelMentionAudienceMaxBytes+1));if e!=nil||len(raw)==0||len(raw)>presence.ChannelMentionAudienceMaxBytes{return out,ErrRingReceiverProof}
 return presence.ChannelMentionAudienceProof{Body:raw,Signature:sig},nil
}
