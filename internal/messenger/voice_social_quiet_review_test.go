package messenger

import (
	"bytes"
	"encoding/json"
	"phara/internal/platform"
	"testing"
	"time"
)

func TestReviewBoundRingCannotRetargetReplacementSubscription(t *testing.T) {
	h := NewVoiceSocialHub()
	source := socialParticipant{id: "sender", channel: platform.RandomID(), participant: "p-source", account: 1}
	target := socialParticipant{id: "recipient", channel: source.channel, participant: "p-target", account: 2}
	now := time.Now()
	old, _, e := h.subscribe(target)
	if e != nil {
		t.Fatal(e)
	}
	h.unsubscribe(old)
	fresh, _, e := h.subscribe(target)
	if e != nil {
		t.Fatal(e)
	}
	defer h.unsubscribe(fresh)
	dispatch := platform.RandomID()
	h.ringBound(source, target, platform.RandomID(), now.Add(time.Second), now, old, dispatch)
	select {
	case <-fresh.queue:
		t.Fatal("stale bound dispatch retargeted replacement")
	default:
	}
	h.ringBound(source, target, platform.RandomID(), now.Add(time.Second), now, nil, dispatch)
	select {
	case <-fresh.queue:
		t.Fatal("unbound private dispatch admitted")
	default:
	}
	h.ringBound(source, target, platform.RandomID(), now.Add(time.Second), now, fresh, dispatch)
	select {
	case event := <-fresh.queue:
		if event.quietDispatch != dispatch {
			t.Fatal("wrong server dispatch")
		}
		raw, e := json.Marshal(event.event)
		if e != nil || bytes.Contains(raw, []byte(dispatch)) || bytes.Contains(raw, []byte("quietGlobalGeneration")) {
			t.Fatal("private dispatch or unnegotiated generation leaked")
		}
	default:
		t.Fatal("exact bound queue not admitted")
	}
	h.ring(source, target, platform.RandomID(), now.Add(time.Second), now)
	select {
	case ordinary := <-fresh.queue:
		if ordinary.quietDispatch != "" || ordinary.event.QuietGlobalGeneration != nil || ordinary.event.QuietOwnGeneration != nil {
			t.Fatal("ordinary ring changed")
		}
	default:
		t.Fatal("ordinary ring lost")
	}
}
