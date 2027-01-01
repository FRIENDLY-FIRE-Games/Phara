package messenger

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"testing"
	"time"

	"phara/internal/platform"
)

func TestMentionReviewSignedOwnerAndRecipientExpansion(t *testing.T) {
	now := time.Unix(1800000000, 0).UTC()
	b := mentionReviewAudienceBinding{
		Scope: platform.RandomID(), Incarnation: platform.RandomID(), Channel: platform.RandomID(), Session: platform.RandomID(),
		Challenge: platform.RandomID(), ClientMessageID: platform.RandomID(), ChannelVersion: 4, Viewer: 1, SessionEpoch: 2, Kinds: 3,
		Members: []mentionReviewMember{{Account: 1, Membership: 11}, {Account: 2, Membership: 12}, {Account: 3, Membership: 13}, {Account: 4, Membership: 14}, {Account: 5, Membership: 15}, {Account: 6, Membership: 16}},
	}
	p := mentionReviewOwnerPayload{
		Domain: "phara-channel-mention-audience-review-v1", KeyID: "fixture", Scope: b.Scope, Incarnation: b.Incarnation,
		Channel: b.Channel, ChannelVersion: b.ChannelVersion, Viewer: b.Viewer, Session: b.Session, SessionEpoch: b.SessionEpoch,
		Challenge: b.Challenge, ClientMessageID: b.ClientMessageID, Kinds: b.Kinds, IssuedAtMs: now.Add(-500 * time.Millisecond).UnixMilli(), ExpiresAtMs: now.Add(500 * time.Millisecond).UnixMilli(),
		Entries: []mentionReviewOwnerEntry{{Account: 1, Membership: 11, ActiveHuman: true, Status: "online"}, {Account: 2, Membership: 12, ActiveHuman: true, Status: "online"}, {Account: 3, Membership: 13, ActiveHuman: true, Status: "away"}, {Account: 4, Membership: 14, ActiveHuman: true, Status: "dnd"}, {Account: 5, Membership: 15, ActiveHuman: false, Status: "offline"}, {Account: 6, Membership: 16, ActiveHuman: true, Status: "offline"}},
	}
	pub, key, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	keys := map[string]ed25519.PublicKey{"fixture": pub}
	sign := func(q mentionReviewOwnerPayload) mentionReviewSignedOwner {
		raw, e := json.Marshal(q)
		if e != nil {
			t.Fatal(e)
		}
		return mentionReviewSignedOwner{Body: raw, Signature: ed25519.Sign(key, raw)}
	}
	proof := sign(p)
	owner, e := verifyMentionReviewOwner(b, proof, keys, now, true)
	if e != nil {
		t.Fatal("valid signed proof refused")
	}
	body := MessageBody{scope: b.Scope, channelMentionReview: true, ChannelMentions: []ChannelMentionRef{{"all", b.Scope}, {"here", b.Scope}, {"all", b.Scope}}, Mentions: []MentionRef{{2, "person", b.Scope}}}
	message := Message{ID: platform.RandomID(), ChannelID: b.Channel, AuthorID: 1, Version: 1, ClientMessageID: b.ClientMessageID}
	// 6 is invisible in destination/thread; 5 inactive; sender never alerts.
	rows, e := buildMentionReviewIntents(body, owner, message, b.Members[:5])
	if e != nil || len(rows) != 3 || rows[0].Key.Recipient != 2 || rows[0].Key.Membership != 12 || rows[0].Reasons != 7 || rows[1].Key.Recipient != 3 || rows[1].Reasons != 1 || rows[2].Key.Recipient != 4 || rows[2].Reasons != 1 {
		t.Fatal("exact visible recipient union mismatch")
	}
	for _, row := range rows {
		if !platform.ValidID(row.DispatchID) || row.Key.Scope != b.Scope || row.Key.Channel != b.Channel || row.Key.Message != message.ID || row.Key.Sender != message.AuthorID {
			t.Fatal("intent binding missing")
		}
	}
	for _, change := range []func(*mentionReviewAudienceBinding){
		func(x *mentionReviewAudienceBinding) { x.Scope = platform.RandomID() },
		func(x *mentionReviewAudienceBinding) { x.Incarnation = platform.RandomID() },
		func(x *mentionReviewAudienceBinding) { x.Challenge = platform.RandomID() },
		func(x *mentionReviewAudienceBinding) { x.ClientMessageID = platform.RandomID() },
		func(x *mentionReviewAudienceBinding) { x.SessionEpoch++ },
		func(x *mentionReviewAudienceBinding) { x.ChannelVersion++ },
		func(x *mentionReviewAudienceBinding) {
			x.Members = append([]mentionReviewMember(nil), x.Members...)
			x.Members[1].Membership++
		},
	} {
		wrong := b
		change(&wrong)
		if _, e = verifyMentionReviewOwner(wrong, proof, keys, now, true); e == nil {
			t.Fatal("changed binding accepted")
		}
	}
	if _, e = verifyMentionReviewOwner(b, proof, keys, now.Add(time.Second), true); e == nil {
		t.Fatal("expired accepted")
	}
	badSig := append([]byte(nil), proof.Signature...)
	badSig[0] ^= 1
	if _, e = verifyMentionReviewOwner(b, mentionReviewSignedOwner{Body: proof.Body, Signature: badSig}, keys, now, true); e == nil {
		t.Fatal("bad signature accepted")
	}
	wrong := p
	wrong.Entries = append([]mentionReviewOwnerEntry(nil), p.Entries...)
	wrong.Entries[1].Status = "unknown"
	if _, e = verifyMentionReviewOwner(b, proof, map[string]ed25519.PublicKey{}, now, true); e == nil {
		t.Fatal("untrusted signing key accepted")
	}
	noncanonical := append([]byte(" "), proof.Body...)
	if _, e = verifyMentionReviewOwner(b, mentionReviewSignedOwner{Body: noncanonical, Signature: ed25519.Sign(key, noncanonical)}, keys, now, true); e == nil {
		t.Fatal("noncanonical signed proof accepted")
	}
	reordered := p
	reordered.Entries = append([]mentionReviewOwnerEntry(nil), p.Entries...)
	reordered.Entries[1], reordered.Entries[2] = reordered.Entries[2], reordered.Entries[1]
	if _, e = verifyMentionReviewOwner(b, sign(reordered), keys, now, true); e == nil {
		t.Fatal("reordered audience accepted")
	}
	if _, e = verifyMentionReviewOwner(b, sign(wrong), keys, now, true); e == nil {
		t.Fatal("unknown @here accepted")
	}
	if _, e = buildMentionReviewIntents(body, owner, message, []mentionReviewMember{{Account: 2, Membership: 999}}); e == nil {
		t.Fatal("rejoined recipient accepted")
	}
	// @here alone admits only exact Online, even when away/dnd currently connected.
	b.Kinds, p.Kinds = 2, 2
	owner, e = verifyMentionReviewOwner(b, sign(p), keys, now, true)
	if e != nil {
		t.Fatal(e)
	}
	body.ChannelMentions = []ChannelMentionRef{{"here", b.Scope}}
	body.Mentions = nil
	rows, e = buildMentionReviewIntents(body, owner, message, b.Members)
	if e != nil || len(rows) != 1 || rows[0].Key.Recipient != 2 || rows[0].Reasons != 2 {
		t.Fatal("@here online-only mismatch")
	}
	dispatch := mentionReviewDispatchBinding{Key: rows[0].Key, DispatchID: rows[0].DispatchID, Surface: "in-app", Reasons: rows[0].Reasons}
	if !mentionReviewAckMatches(dispatch, dispatch) {
		t.Fatal("exact ACK binding mismatch")
	}
	for _, change := range []func(*mentionReviewDispatchBinding){func(d *mentionReviewDispatchBinding) { d.Key.Membership++ }, func(d *mentionReviewDispatchBinding) { d.Key.Sender++ }, func(d *mentionReviewDispatchBinding) { d.DispatchID = platform.RandomID() }, func(d *mentionReviewDispatchBinding) { d.Surface = "push" }, func(d *mentionReviewDispatchBinding) { d.Reasons = 1 }} {
		bad := dispatch
		change(&bad)
		if mentionReviewAckMatches(dispatch, bad) {
			t.Fatal("mismatched ACK binding accepted")
		}
	}
}
