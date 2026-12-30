package main
import (
 "context"
 "crypto/ed25519"
 "encoding/json"
 "os"
 "phara/internal/messenger"
 "phara/internal/voicepermitreview"
)
// Explicit separate command under the existing Messenger DB runtime role.
// Output is a current signed nonsecret membership receipt; no voice grant.
func voiceDirectMembership(ctx context.Context,s messenger.Store)error{
 f,e:=voicepermitreview.OpenDirectInstalledFiles("membership");if e!=nil{return e};defer f.Close();var intent voicepermitreview.Intent;if e=f.JSON(ctx,"intent.json",&intent);e!=nil{return e};key,e:=f.Read(ctx,"membership.key",true,ed25519.PrivateKeySize);if e!=nil||len(key)!=ed25519.PrivateKeySize{return voicepermitreview.ErrReviewTransport};defer clear(key);out,e:=s.PrivateVoiceMembershipReceiptReview(ctx,intent,ed25519.PrivateKey(key));if e!=nil{return voicepermitreview.ErrReviewTransport};raw,e:=json.Marshal(out);if e!=nil{return voicepermitreview.ErrReviewTransport};_,e=os.Stdout.Write(raw);return e
}
