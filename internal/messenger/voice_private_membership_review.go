package messenger

import (
 "context"
 "crypto/ed25519"
 "time"
 "encoding/json"
 "phara/internal/platform"
 "phara/internal/voicepermitreview"
)

// Exact approved membership evidence for the installed pilot, not a user
// supplied string. Includes current private room version and durable active
// membership IDs; remove/rejoin, extra member, archive, visibility and version
// changes all invalidate it. Auth approval must bind this measured digest.
func(s Store) VoiceCanaryMembershipDigest(ctx context.Context,channel string,accounts [2]int64)(string,error){
 if s.DB==nil||!platform.ValidID(s.Scope)||!platform.ValidID(channel)||accounts[0]<=0||accounts[1]<=accounts[0]{return "",errVoiceUnavailable}
 rows,e:=s.DB.Query(ctx,"SELECT c.version,m.account_id,m.id FROM messenger_channels c JOIN messenger_channel_members m ON m.channel_id=c.id AND m.left_at IS NULL WHERE c.id=$1::uuid AND c.kind='voice' AND c.visibility='private' AND c.archived_at IS NULL ORDER BY m.account_id LIMIT 3",channel);if e!=nil{return "",errVoiceUnavailable};defer rows.Close()
 type member struct{Account,Membership int64};v:=struct{Scope,Channel string;Version int64;Members [2]member}{Scope:s.Scope,Channel:channel};n:=0
 for rows.Next(){if n>=2{return "",errVoiceUnavailable};var version int64;var m member;if e=rows.Scan(&version,&m.Account,&m.Membership);e!=nil||version<=0||m.Account!=accounts[n]||m.Membership<=0||(n>0&&version!=v.Version){return "",errVoiceUnavailable};v.Version=version;v.Members[n]=m;n++}
 if rows.Err()!=nil||n!=2{return "",errVoiceUnavailable};raw,e:=json.Marshal(v);if e!=nil{return "",errVoiceUnavailable};return voicepermitreview.Digest(append([]byte("phara.voice-canary.private-membership.v1\x00"),raw...)),nil
}

// Measure actual current private two-member room and return a purpose-bound
// receipt only after exact measured digest matches. Dedicated trusted signer
// from separately reviewed private wiring, not a platform/user bearer.
func(s Store) PrivateVoiceMembershipReceiptReview(ctx context.Context,intent voicepermitreview.Intent,signer ed25519.PrivateKey)(voicepermitreview.Signed,error){
 if len(signer)!=ed25519.PrivateKeySize||intent.Scope!=s.Scope||ctx.Err()!=nil{return voicepermitreview.Signed{},errVoiceUnavailable};if _,ok:=voicepermitreview.IntentDigest(intent);!ok{return voicepermitreview.Signed{},errVoiceUnavailable}
 digest,e:=s.VoiceCanaryMembershipDigest(ctx,intent.Channel,intent.Accounts);if e!=nil||ctx.Err()!=nil||digest!=intent.MembershipSHA256{return voicepermitreview.Signed{},errVoiceUnavailable}
 signed,ok:=voicepermitreview.Sign(voicepermitreview.PrivateMembershipReceiptDomain,signer,voicepermitreview.PrivateMembershipReceipt{Intent:intent,MeasuredUnix:time.Now().UTC().Unix()});if !ok{return voicepermitreview.Signed{},errVoiceUnavailable};return signed,nil
}
