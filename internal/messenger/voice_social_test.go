package messenger

import (
	"context"
	"errors"
	"testing"
	"time"

	"phara/internal/platform"
)

func TestVoiceSocialRequiresExactConnectedCurrentParticipant(t *testing.T) {
	v, f, now, allowed := voiceFixture(t)
	v.maxRooms = 2
	v.maxParticipants = 4
	ctx := context.Background()
	a := voiceCap(1, platform.RandomID(), *now)
	b := voiceCap(2, platform.RandomID(), *now)
	c := voiceCap(3, platform.RandomID(), *now)
	ja, err := v.Join(ctx, a, "ticket", voiceChannel, voiceTabA)
	if err != nil {
		t.Fatal(err)
	}
	jb, err := v.Join(ctx, b, "ticket", voiceChannel, voiceTabB)
	if err != nil {
		t.Fatal(err)
	}
	jc, err := v.Join(ctx, c, "ticket", voiceOtherChannel, voiceTabC)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = v.socialCurrent(ctx, a, "ticket", ja.Session.ID, voiceTabA); !errors.Is(err, errVoiceDenied) {
		t.Fatal("pending media grant accepted", err)
	}
	for _, join := range []VoiceJoinResult{ja, jb, jc} {
		f.active[join.Session.ParticipantID] = true
	}
	if _, err = v.socialCurrent(ctx, a, "ticket", ja.Session.ID, voiceTabB); !errors.Is(err, errVoiceDenied) {
		t.Fatal("cross-tab session accepted", err)
	}
	if _, err = v.socialCurrent(ctx, b, "ticket", ja.Session.ID, voiceTabA); !errors.Is(err, errVoiceDenied) {
		t.Fatal("cross-account session accepted", err)
	}
	source, err := v.socialCurrent(ctx, a, "ticket", ja.Session.ID, voiceTabA)
	if err != nil || source.participant != ja.Session.ParticipantID {
		t.Fatal("active source denied", err)
	}
	if _, err = v.socialTarget(ctx, source, a.Subject, ja.Session.ParticipantID); !errors.Is(err, errVoiceDenied) {
		t.Fatal("self ring accepted", err)
	}
	if _, err = v.socialTarget(ctx, source, c.Subject, jc.Session.ParticipantID); !errors.Is(err, errVoiceDenied) {
		t.Fatal("cross-room identity accepted", err)
	}
	if _, err = v.socialTarget(ctx, source, b.Subject, jc.Session.ParticipantID); !errors.Is(err, errVoiceDenied) {
		t.Fatal("wrong participant accepted", err)
	}
	target, err := v.socialTarget(ctx, source, b.Subject, jb.Session.ParticipantID)
	if err != nil || target.id != jb.Session.ID {
		t.Fatal("actual target denied", err)
	}
	allowed[b.Subject] = false
	if _, err = v.socialTarget(ctx, source, b.Subject, jb.Session.ParticipantID); !errors.Is(err, errVoiceDenied) {
		t.Fatal("revoked target accepted", err)
	}
	allowed[b.Subject] = true
	delete(f.active, jb.Session.ParticipantID)
	if _, err = v.socialTarget(ctx, source, b.Subject, jb.Session.ParticipantID); !errors.Is(err, errVoiceDenied) {
		t.Fatal("disconnected target accepted", err)
	}
}
func TestVoiceSocialTransientLatestAndNoReplay(t *testing.T) {
	h := NewVoiceSocialHub()
	now := time.Unix(1800000000, 0)
	a := socialParticipant{"a", voiceChannel, "tile-a", 1}
	b := socialParticipant{"b", voiceChannel, "tile-b", 2}
	c := socialParticipant{"c", voiceOtherChannel, "tile-c", 3}
	sa, next, e := h.subscribe(a)
	if e != nil || next != 1 {
		t.Fatal(e, next)
	}
	sb, _, e := h.subscribe(b)
	if e != nil {
		t.Fatal(e)
	}
	sc, _, e := h.subscribe(c)
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = h.subscribe(a); !errors.Is(e, errVoiceConflict) {
		t.Fatal("duplicate socket accepted")
	}
	first, second := platform.RandomID(), platform.RandomID()
	if e = h.reaction(a, first, 1, "🍉", now); e != nil {
		t.Fatal(e)
	}
	if len(sc.queue) != 0 {
		t.Fatal("cross-room reaction")
	}
	old := <-sb.queue
	if !h.deliverable(sb, old, now) || !old.event.ExpiresAt.Equal(now.Add(time.Second)) || old.event.ParticipantID != a.participant {
		t.Fatal("bad first emoji")
	}
	<-sa.queue
	newer := now.Add(100 * time.Millisecond)
	if e = h.reaction(a, second, 2, "🍕", newer); e != nil {
		t.Fatal(e)
	}
	latest := <-sb.queue
	<-sa.queue
	if h.deliverable(sb, old, newer) || !h.deliverable(sb, latest, newer) || latest.event.Sequence <= old.event.Sequence || latest.event.Emoji != "🍕" {
		t.Fatal("new emoji did not supersede")
	}
	if h.deliverable(sb, latest, newer.Add(time.Second)) {
		t.Fatal("expired emoji still deliverable")
	}
	if e = h.reaction(a, second, 2, "🍕", newer.Add(2*time.Second)); e != nil || len(sb.queue) != 0 {
		t.Fatal("expired retry resurrected emoji", e)
	}
	if e = h.reaction(a, first, 1, "🍉", newer.Add(2*time.Second)); e != nil || len(sb.queue) != 0 {
		t.Fatal("older request resurrected emoji", e)
	}
	if e = h.reaction(a, second, 2, "🥬", newer); !errors.Is(e, errVoiceConflict) {
		t.Fatal("changed same sequence accepted", e)
	}
	h.unsubscribe(sa)
	h.unsubscribe(sb)
	sa, next, e = h.subscribe(a)
	if e != nil || next != 3 || len(sa.queue) != 0 {
		t.Fatal("reconnect replay or watermark lost", e, next)
	}
	sb, _, e = h.subscribe(b)
	if e != nil || len(sb.queue) != 0 {
		t.Fatal("room replay on reconnect", e)
	}
	ring := platform.RandomID()
	h.ring(a, b, ring, 0, now.Add(voiceRingTTL), now)
	if len(sa.queue) != 0 || len(sc.queue) != 0 || len(sb.queue) != 1 {
		t.Fatal("ring leaked beyond target")
	}
	event := <-sb.queue
	if event.event.RingID != ring || event.event.PolicyVersion == nil || *event.event.PolicyVersion != 0 || event.event.Type != "voice.ring" || !h.deliverable(sb, event, now) || h.deliverable(sb, event, now.Add(voiceRingTTL)) {
		t.Fatal("ring expiry/target")
	}
	h.prune(map[string]int64{a.id: a.account, c.id: c.account})
	select {
	case <-sb.done:
	default:
		t.Fatal("stale subscription not terminated")
	}
	if h.deliverable(sb, event, now) {
		t.Fatal("removed recipient still deliverable")
	}
}
func TestVoiceSocialRateAndPreferences(t *testing.T) {
	h := NewVoiceSocialHub()
	now := time.Unix(1800000000, 0)
	a := socialParticipant{"a", voiceChannel, "tile-a", 1}
	b := socialParticipant{"b", voiceChannel, "tile-b", 1}
	for i := int64(1); i <= 4; i++ {
		if e := h.reaction(a, platform.RandomID(), i, "🍕", now); e != nil {
			t.Fatal("burst rejected", e)
		}
	}
	if e := h.reaction(b, platform.RandomID(), 1, "🍕", now); !errors.Is(e, errVoiceSocialRate) {
		t.Fatal("multi-device rate bypass", e)
	}
	if e := h.reaction(b, platform.RandomID(), 1, "🍕", now.Add(time.Second)); e != nil {
		t.Fatal("rate not refilled", e)
	}
	p := defaultVoiceSocialPreferences()
	if !p.permits(2) {
		t.Fatal("default ring disabled")
	}
	p.RingEnabled = false
	if p.permits(2) {
		t.Fatal("opt-out ignored")
	}
	p.RingEnabled = true
	p.DoNotDisturb = true
	if p.permits(2) {
		t.Fatal("DND ignored")
	}
	p.DoNotDisturb = false
	p.IgnoredAccountIDs = []int64{2}
	if p.permits(2) || !p.permits(3) {
		t.Fatal("ignore policy wrong")
	}
}

func TestVoiceRingPolicyVersionFence(t *testing.T) {
	p := defaultVoiceSocialPreferences()
	if !voiceRingPolicyMatches(p, 8, 0) {
		t.Fatal("known default revision denied")
	}
	p.Version = 1
	p.DoNotDisturb = true
	if voiceRingPolicyMatches(p, 8, 1) || voiceRingPolicyMatches(p, 8, 0) {
		t.Fatal("DND admitted")
	}
	p.Version = 2
	p.DoNotDisturb = false
	if voiceRingPolicyMatches(p, 8, 0) || voiceRingPolicyMatches(p, 8, 1) || !voiceRingPolicyMatches(p, 8, 2) {
		t.Fatal("stale ring revived after DND toggle")
	}
	p.IgnoredAccountIDs = []int64{8}
	if voiceRingPolicyMatches(p, 8, 2) || voiceRingPolicyMatches(p, 9, -1) {
		t.Fatal("ignore or unknown admitted")
	}
}
