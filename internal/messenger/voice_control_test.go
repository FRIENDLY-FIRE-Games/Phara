package messenger

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"phara/internal/platform"
)

const voiceScope = "11111111-1111-4111-8111-111111111111"
const voiceChannel = "22222222-2222-4222-8222-222222222222"
const voiceTabA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const voiceTabB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
const voiceTabC = "cccccccccccccccccccccccccccccccc"
const voiceOtherChannel = "33333333-3333-4333-8333-333333333333"

var voiceTestSecret = []byte("0123456789abcdef0123456789abcdef")

type fakeVoiceSFU struct {
	rooms       map[string]int
	removed     []string
	active      map[string]bool
	removeErr   bool
	ensureErr   bool
	moderateErr bool
	moderated   []bool
}

func (f *fakeVoiceSFU) EnsureRoom(_ context.Context, room string, max int) error {
	if f.ensureErr {
		return errors.New("unavailable")
	}
	f.rooms[room] = max
	return nil
}
func (f *fakeVoiceSFU) RemoveParticipant(_ context.Context, _ string, participant string) error {
	if f.removeErr {
		return errors.New("unavailable")
	}
	f.removed = append(f.removed, participant)
	delete(f.active, participant)
	return nil
}
func (f *fakeVoiceSFU) SetMicrophoneAllowed(_ context.Context, _, _ string, allowed bool) error {
	if f.moderateErr {
		return errors.New("unavailable")
	}
	f.moderated = append(f.moderated, allowed)
	return nil
}
func (f *fakeVoiceSFU) ActiveParticipants(_ context.Context, _ string) (map[string]bool, error) {
	return f.active, nil
}
func voiceCap(account int64, session string, now time.Time) platform.Capability {
	return platform.Capability{Subject: account, ServerScope: voiceScope, SessionID: session, SessionEpoch: 1, ExpiresAt: now.Add(time.Minute).Unix()}
}
func voiceFixture(t *testing.T) (*VoiceController, *fakeVoiceSFU, *time.Time, map[int64]bool) {
	t.Helper()
	now := time.Unix(1_800_000_000, 0)
	permissions := map[int64]bool{1: true, 2: true, 3: true}
	f := &fakeVoiceSFU{rooms: map[string]int{}, active: map[string]bool{}}
	v, e := NewVoiceController(voiceScope, "voice-key-1", voiceTestSecret, func(_ context.Context, cap platform.Capability, ticket, channel string) error {
		if !permissions[cap.Subject] || ticket != "ticket" || (channel != voiceChannel && channel != voiceOtherChannel) {
			return errVoiceDenied
		}
		return nil
	}, f, 1, 2)
	if e != nil {
		t.Fatal(e)
	}
	v.now = func() time.Time { return now }
	return v, f, &now, permissions
}
func TestVoiceScopedJoinAndSignal(t *testing.T) {
	v, f, now, allowed := voiceFixture(t)
	ctx := context.Background()
	a := voiceCap(1, "44444444-4444-4444-8444-444444444444", *now)
	b := voiceCap(2, "55555555-5555-4555-8555-555555555555", *now)
	joined, e := v.Join(ctx, a, "ticket", voiceChannel, voiceTabA)
	if e != nil {
		t.Fatal(e)
	}
	if joined.Session.Connected || !joined.Session.Muted || joined.Session.Deafened || !strings.HasPrefix(joined.Session.ParticipantID, "p-") {
		t.Fatalf("unsafe initial state: %+v", joined.Session)
	}
	claims, e := v.parse(joined.Token)
	if e != nil {
		t.Fatal(e)
	}
	if claims.Video.Room != v.room(voiceChannel) || claims.Video.CanPublishData || claims.Video.CanUpdateOwnMetadata || !sameVoiceSources(claims.Video.CanPublishSources, []string{"microphone", "camera", "screen_share"}) || joined.TokenExpiresAt.Unix() > a.ExpiresAt {
		t.Fatalf("unsafe grant: %+v", claims)
	}
	if len(f.rooms) != 1 || f.rooms[claims.Video.Room] != 2 {
		t.Fatal("wrong room capacity")
	}
	if _, _, e = v.AuthorizeSignal(ctx, b, "ticket", joined.Token, voiceTabA, true); !errors.Is(e, errVoiceDenied) {
		t.Fatal("foreign session token allowed", e)
	}
	if _, _, e = v.AuthorizeSignal(ctx, a, "ticket", joined.Token+"x", voiceTabA, true); !errors.Is(e, errVoiceDenied) {
		t.Fatal("tampered token allowed", e)
	}
	signal, release, e := v.AuthorizeSignal(ctx, a, "ticket", joined.Token, voiceTabA, true)
	if e != nil {
		t.Fatal(e)
	}
	defer release()
	if _, _, e = v.AuthorizeSignal(ctx, a, "ticket", joined.Token, voiceTabA, true); !errors.Is(e, errVoiceConflict) {
		t.Fatal("duplicate active signal permitted", e)
	}
	if _, e = v.Join(ctx, a, "ticket", voiceChannel, voiceTabB); !errors.Is(e, errVoiceConflict) {
		t.Fatal("second tab silently took active session", e)
	}
	if _, _, e = v.AuthorizeSignal(ctx, a, "ticket", joined.Token, voiceTabB, false); !errors.Is(e, errVoiceDenied) {
		t.Fatal("second tab replayed token", e)
	}
	if _, e = v.Heartbeat(ctx, a, "ticket", joined.Session.ID, voiceTabB, false, false); !errors.Is(e, errVoiceDenied) {
		t.Fatal("second tab muted active session", e)
	}
	if e = v.Leave(ctx, a, joined.Session.ID, voiceTabB); !errors.Is(e, errVoiceDenied) {
		t.Fatal("second tab left active session", e)
	}
	if _, e = v.Join(ctx, a, "ticket", voiceOtherChannel, voiceTabA); !errors.Is(e, errVoiceConflict) {
		t.Fatal("silent room switch", e)
	}
	presence, e := v.Presence(ctx, a, "ticket", voiceChannel)
	if e != nil || len(presence) != 1 || presence[0].Connected {
		t.Fatal("fabricated media presence", presence, e)
	}
	raw, _ := json.Marshal(presence)
	if strings.Contains(string(raw), joined.Session.ID) || strings.TrimPrefix(joined.Session.ParticipantID, "p-") == joined.Session.ID {
		t.Fatal("presence leaked/derived voice session ID")
	}
	f.active[joined.Session.ParticipantID] = true
	presence, e = v.Presence(ctx, a, "ticket", voiceChannel)
	if e != nil || !presence[0].Connected {
		t.Fatal("actual SFU active state not shown", presence, e)
	}
	allowed[1] = false
	v.Reconcile(ctx)
	select {
	case <-signal.Done():
	default:
		t.Fatal("revoked signal remained active")
	}
	if len(f.removed) != 1 || f.removed[0] != joined.Session.ParticipantID {
		t.Fatal("SFU remove not called", f.removed)
	}
	if _, _, e = v.AuthorizeSignal(ctx, a, "ticket", joined.Token, voiceTabA, false); !errors.Is(e, errVoiceDenied) {
		t.Fatal("revoked token replay accepted", e)
	}
}
func TestVoiceCapacityHeartbeatLeaveAndRevocationFailure(t *testing.T) {
	v, f, now, allowed := voiceFixture(t)
	ctx := context.Background()
	a := voiceCap(1, "44444444-4444-4444-8444-444444444444", *now)
	b := voiceCap(2, "55555555-5555-4555-8555-555555555555", *now)
	c := voiceCap(3, "66666666-6666-4666-8666-666666666666", *now)
	ja, e := v.Join(ctx, a, "ticket", voiceChannel, voiceTabA)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = v.Join(ctx, b, "ticket", voiceOtherChannel, voiceTabB); !errors.Is(e, errVoiceLimit) {
		t.Fatal("room limit ignored", e)
	}
	jb, e := v.Join(ctx, b, "ticket", voiceChannel, voiceTabB)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = v.Join(ctx, c, "ticket", voiceChannel, voiceTabC); !errors.Is(e, errVoiceLimit) {
		t.Fatal("capacity ignored", e)
	}
	*now = now.Add(20 * time.Second)
	a.ExpiresAt = now.Add(time.Minute).Unix()
	state, e := v.Heartbeat(ctx, a, "ticket", ja.Session.ID, voiceTabA, false, true)
	if e != nil || !state.Deafened || !state.Muted {
		t.Fatal("deafen must mute", state, e)
	}
	if _, e = v.Heartbeat(ctx, b, "ticket", ja.Session.ID, voiceTabB, false, false); !errors.Is(e, errVoiceDenied) {
		t.Fatal("foreign heartbeat allowed", e)
	}
	f.removeErr = true
	allowed[2] = false
	v.Reconcile(ctx)
	if _, _, e = v.AuthorizeSignal(ctx, b, "ticket", jb.Token, voiceTabB, false); !errors.Is(e, errVoiceDenied) {
		t.Fatal("failed removal granted access", e)
	}
	if _, e = v.Join(ctx, c, "ticket", voiceChannel, voiceTabC); !errors.Is(e, errVoiceUnavailable) {
		t.Fatal("new admission during unresolved removal", e)
	}
	f.removeErr = false
	v.Reconcile(ctx)
	if _, e = v.Join(ctx, c, "ticket", voiceChannel, voiceTabC); e != nil {
		t.Fatal("removal retry didn't unblock", e)
	}
	if e = v.Leave(ctx, b, ja.Session.ID, voiceTabB); !errors.Is(e, errVoiceDenied) {
		t.Fatal("foreign leave", e)
	}
	if e = v.Leave(ctx, a, ja.Session.ID, voiceTabA); e != nil {
		t.Fatal(e)
	}
	if _, _, e = v.AuthorizeSignal(ctx, a, "ticket", ja.Token, voiceTabA, false); !errors.Is(e, errVoiceDenied) {
		t.Fatal("left session replay", e)
	}
}
func TestVoiceStaleTabCannotRevokeNewCall(t *testing.T) {
	v, _, now, _ := voiceFixture(t)
	ctx := context.Background()
	cap := voiceCap(1, "44444444-4444-4444-8444-444444444444", *now)
	old, e := v.Join(ctx, cap, "ticket", voiceChannel, voiceTabA)
	if e != nil {
		t.Fatal(e)
	}
	if e = v.Leave(ctx, cap, old.Session.ID, voiceTabA); e != nil {
		t.Fatal(e)
	}
	fresh, e := v.Join(ctx, cap, "ticket", voiceChannel, voiceTabB)
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = v.AuthorizeSignal(ctx, cap, "ticket", old.Token, voiceTabA, true); !errors.Is(e, errVoiceDenied) {
		t.Fatal("stale tab replay", e)
	}
	if e = v.Leave(ctx, cap, fresh.Session.ID, voiceTabA); !errors.Is(e, errVoiceDenied) {
		t.Fatal("stale tab revoked fresh call", e)
	}
	if _, _, e = v.AuthorizeSignal(ctx, cap, "ticket", fresh.Token, voiceTabA, false); !errors.Is(e, errVoiceDenied) {
		t.Fatal("token alone replay", e)
	}
	if _, _, e = v.AuthorizeSignal(ctx, cap, "ticket", fresh.Token, voiceTabB, false); e != nil {
		t.Fatal("fresh tab not admitted", e)
	}
}
func TestVoiceExpiryAndFailedSFUDoNotGrant(t *testing.T) {
	v, f, now, _ := voiceFixture(t)
	ctx := context.Background()
	a := voiceCap(1, "44444444-4444-4444-8444-444444444444", *now)
	f.ensureErr = true
	if _, e := v.Join(ctx, a, "ticket", voiceChannel, voiceTabA); !errors.Is(e, errVoiceUnavailable) {
		t.Fatal("failed SFU granted token", e)
	}
	f.ensureErr = false
	joined, e := v.Join(ctx, a, "ticket", voiceChannel, voiceTabA)
	if e != nil {
		t.Fatal(e)
	}
	*now = now.Add(46 * time.Second)
	v.Reconcile(ctx)
	if _, _, e = v.AuthorizeSignal(ctx, a, "ticket", joined.Token, voiceTabA, false); !errors.Is(e, errVoiceDenied) {
		t.Fatal("expired heartbeat replay", e)
	}
	if len(f.removed) != 1 {
		t.Fatal("expired heartbeat was not removed")
	}
}
