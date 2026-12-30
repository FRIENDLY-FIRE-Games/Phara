package auth

import (
	"phara/internal/presence"
	"testing"
)

func TestPresenceMenuReviewRejectsClientPresenceAndForeignTarget(t *testing.T) {
	good := []string{`{"kind":"mode","expectedVersion":1,"mode":"dnd"}`, `{"kind":"label","expectedVersion":1,"expectedCatalogue":2,"labelId":""}`}
	for _, raw := range good {
		v, e := parsePresenceMenuReviewChange([]byte(raw))
		if e != nil || v.ExpectedVersion != 1 {
			t.Fatal(e)
		}
	}
	bad := []string{`{"kind":"mode","expectedVersion":1,"mode":"offline"}`, `{"kind":"mode","expectedVersion":1,"mode":"available","online":true}`, `{"kind":"mode","expectedVersion":1,"mode":"away","accountId":2}`, `{"kind":"mode","expectedVersion":1,"mode":"available","mode":"dnd"}`, `{"kind":"label","expectedVersion":1,"expectedCatalogue":2,"labelId":null}`, `{"kind":"label","expectedVersion":1,"labelId":""}`, `{"kind":"mode","expectedVersion":0,"mode":"available"}`}
	for _, raw := range bad {
		if _, e := parsePresenceMenuReviewChange([]byte(raw)); e != presence.ErrInvalid {
			t.Fatal("bad input accepted", e)
		}
	}
}
