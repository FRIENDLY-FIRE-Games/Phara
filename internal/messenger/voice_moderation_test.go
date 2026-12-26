package messenger

import (
	"context"
	"errors"
	"testing"
)

type fakeModeration struct {
	muted map[int64]bool
	audit int
}

func (f *fakeModeration) VoiceMuted(_ context.Context, _ string, account int64) (bool, error) {
	return f.muted[account], nil
}
func (f *fakeModeration) SetVoiceMuted(_ context.Context, actor int64, _ string, target int64, muted, admin bool) error {
	if (actor != 1 && !admin) || target == actor || target != 2 {
		return errVoiceDenied
	}
	if f.muted[target] != muted {
		f.audit++
	}
	f.muted[target] = muted
	return nil
}
func TestVoiceModerationActualControlAndStaleGrant(t *testing.T) {
	v, f, now, membership := voiceFixture(t)
	ctx := context.Background()
	mod := &fakeModeration{muted: map[int64]bool{}}
	v.SetModerationStore(mod)
	a := voiceCap(1, "44444444-4444-4444-8444-444444444444", *now)
	b := voiceCap(2, "55555555-5555-4555-8555-555555555555", *now)
	c := voiceCap(3, "66666666-6666-4666-8666-666666666666", *now)
	joined, e := v.Join(ctx, b, "ticket", voiceChannel, voiceTabB)
	if e != nil {
		t.Fatal(e)
	}
	signal, release, e := v.AuthorizeSignal(ctx, b, "ticket", joined.Token, voiceTabB, true)
	if e != nil {
		t.Fatal(e)
	}
	defer release()
	if e = v.Moderate(ctx, a, "ticket", voiceChannel, 2, true); !errors.Is(e, errVoiceDenied) {
		t.Fatal("pending target was moderated", e)
	}
	if _, e = v.CurrentVoiceParticipant(ctx, b, "ticket", joined.Session.ID, voiceTabB); !errors.Is(e, errVoiceDenied) {
		t.Fatal("pending voice participant treated active", e)
	}
	f.active[joined.Session.ParticipantID] = true
	if view, e := v.CurrentVoiceParticipant(ctx, b, "ticket", joined.Session.ID, voiceTabB); e != nil || !view.Connected {
		t.Fatal("actual active participant denied", e)
	}
	if e = v.Moderate(ctx, c, "ticket", voiceChannel, 2, true); !errors.Is(e, errVoiceDenied) {
		t.Fatal("noncreator moderation allowed", e)
	}
	c.Permissions = []string{"platform:admin"}
	membership[3] = false
	if e = v.Moderate(ctx, c, "ticket", voiceChannel, 2, true); !errors.Is(e, errVoiceDenied) {
		t.Fatal("revoked admin bypass", e)
	}
	membership[3] = true
	if e = v.Moderate(ctx, c, "ticket", voiceChannel, 2, true); e != nil {
		t.Fatal(e)
	}
	if len(f.moderated) != 1 || f.moderated[0] || mod.audit != 1 {
		t.Fatal("SFU mic permission not revoked", f.moderated, mod.audit)
	}
	select {
	case <-signal.Done():
		t.Fatal("successful moderation left voice room")
	default:
	}
	if _, _, e = v.AuthorizeSignal(ctx, b, "ticket", joined.Token, voiceTabB, false); !errors.Is(e, errVoiceDenied) {
		t.Fatal("stale mic grant replay", e)
	}
	state, e := v.Heartbeat(ctx, b, "ticket", joined.Session.ID, voiceTabB, false, false)
	if e != nil || !state.AdminMuted || !state.Muted {
		t.Fatal("muted state bypass", state, e)
	}
	if e = v.Moderate(ctx, a, "ticket", voiceChannel, 2, false); e != nil {
		t.Fatal(e)
	}
	if len(f.moderated) != 2 || !f.moderated[1] {
		t.Fatal("mic permission not restored")
	}
	state, e = v.Heartbeat(ctx, b, "ticket", joined.Session.ID, voiceTabB, true, false)
	if e != nil || state.AdminMuted || !state.Muted {
		t.Fatal("unmute forced local capture", state, e)
	}
	if e = v.Moderate(ctx, c, "ticket", voiceChannel, 2, true); e != nil {
		t.Fatal(e)
	}
	if e = v.Leave(ctx, b, joined.Session.ID, voiceTabB); e != nil {
		t.Fatal(e)
	}
	fresh, e := v.Join(ctx, b, "ticket", voiceChannel, voiceTabB)
	if e != nil {
		t.Fatal(e)
	}
	claims, e := v.parse(fresh.Token)
	if e != nil || !sameVoiceSources(claims.Video.CanPublishSources, []string{"camera", "screen_share"}) {
		t.Fatal("durable mute not in future grants", claims, e)
	}
	f.active[fresh.Session.ParticipantID] = true
	f.moderateErr = true
	if e = v.Moderate(ctx, a, "ticket", voiceChannel, 2, false); !errors.Is(e, errVoiceUnavailable) {
		t.Fatal("failed SFU update pretended success", e)
	}
	if _, _, e = v.AuthorizeSignal(ctx, b, "ticket", fresh.Token, voiceTabB, false); !errors.Is(e, errVoiceDenied) {
		t.Fatal("failed SFU update left replay", e)
	}
}
