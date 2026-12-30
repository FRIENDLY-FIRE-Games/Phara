package voicepermitreview

import (
 "crypto/ed25519"
 "time"
)

// A distinct trusted Messenger-side current membership measurement; not a
// user assertion, owner approval, runtime observation or grant.
const PrivateMembershipReceiptDomain="phara.voice-canary.private-membership-receipt.v1\x00"
type PrivateMembershipReceipt struct {
 Intent Intent `json:"intent"`
 MeasuredUnix int64 `json:"measuredUnix"`
}
func VerifyPrivateMembershipReceipt(key ed25519.PublicKey,signed Signed,expected Intent,now time.Time)bool{
 var r PrivateMembershipReceipt;if _,ok:=IntentDigest(expected);!ok{return false};return VerifyCanonical(PrivateMembershipReceiptDomain,key,signed,&r)&&r.Intent==expected&&r.MeasuredUnix>0&&r.MeasuredUnix<=now.Unix()&&now.Before(time.Unix(r.MeasuredUnix,0).Add(StatusFreshness))
}
