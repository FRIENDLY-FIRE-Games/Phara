package messenger

import (
	"context"
	"errors"
	"testing"
)

func TestNavigationReconcile(t *testing.T) {
	text := "aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb"
	voice := "cccccccc-1111-2222-3333-dddddddddddd"
	dm := "eeeeeeee-1111-2222-3333-ffffffffffff"
	hidden := "11111111-2222-3333-4444-555555555555"
	allowed := []placement{{text, "text"}, {voice, "voice"}, {dm, "direct"}}
	p := Preferences{Version: 5, Categories: []Category{{ID: "personal", Name: "Team", ChannelIDs: []string{hidden, voice}}}, DirectOrder: []string{text, dm}}
	out, err := reconcilePreferences(p, allowed, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Categories) != 3 || len(out.Categories[0].ChannelIDs) != 1 || out.Categories[0].ChannelIDs[0] != voice || out.Categories[1].ChannelIDs[0] != text || len(out.DirectOrder) != 1 || out.DirectOrder[0] != dm {
		t.Fatal("wrong reconciliation", out)
	}
	for _, bad := range []Preferences{{Categories: []Category{{ID: "custom", Name: "x", ChannelIDs: []string{hidden}}}}, {Categories: []Category{{ID: "custom", Name: "x", ChannelIDs: []string{dm}}}}, {Categories: []Category{{ID: "custom", Name: "x", ChannelIDs: []string{text, text}}}}, {DirectOrder: []string{text}}, {Categories: []Category{{ID: "../", Name: "x"}}}, {Categories: []Category{{ID: "custom", Name: "x"}, {ID: "custom", Name: "y"}}}} {
		if _, err = reconcilePreferences(bad, allowed, true); !errors.Is(err, errChannelInput) {
			t.Fatal("unsafe preference accepted", bad, err)
		}
	}
	out, err = reconcilePreferences(Preferences{Version: 7, Categories: []Category{{ID: "custom", Name: "My channels", Collapsed: true, ChannelIDs: []string{voice, text}}}}, allowed, true)
	if err != nil || out.Version != 7 || out.Categories[0].ChannelIDs[0] != voice || out.Categories[0].ChannelIDs[1] != text || !out.Categories[0].Collapsed || out.DirectOrder[0] != dm {
		t.Fatal("valid reorder changed", out, err)
	}
}

type fakeChannelIdentity struct {
	exists bool
	err    error
}

func (f fakeChannelIdentity) People(context.Context, string, string, []int64) ([]Person, error) {
	return nil, f.err
}
func (f fakeChannelIdentity) EmojiAvailable(context.Context, string) (bool, error) {
	return f.exists, f.err
}
func TestChannelEmoji(t *testing.T) {
	ctx := context.Background()
	for _, value := range []string{"", "🍕", "👨‍👩‍👧‍👦", "🇳🇱", "1️⃣", ":emoji:abcdefghijklmnopqrstuv:"} {
		if err := validateChannelEmoji(ctx, fakeChannelIdentity{exists: true}, value); err != nil {
			t.Fatalf("valid emoji %q rejected: %v", value, err)
		}
	}
	for _, value := range []string{"http://invalid", "<img>", "abc", "🍕🍕", ":emoji:bad:", ":emoji:abcdefghijklmnopqrstuv:"} {
		if err := validateChannelEmoji(ctx, fakeChannelIdentity{}, value); !errors.Is(err, errChannelInput) {
			t.Fatalf("invalid emoji %q accepted: %v", value, err)
		}
	}
	sentinel := errors.New("offline")
	if err := validateChannelEmoji(ctx, fakeChannelIdentity{err: sentinel}, ":emoji:abcdefghijklmnopqrstuv:"); !errors.Is(err, sentinel) {
		t.Fatal("identity outage accepted")
	}
}
