package auth

import (
	"testing"
)

func TestTeamCapturePreviewStrict(t *testing.T) {
	base := "boardId=" + string(fixtureBoardID) + "&frameId=" + string(fixtureObjectID) + "&generation=1&revision=2&teamId=1"
	q, ok := parseTeamCapturePreview(base)
	if !ok || q.IncludeText {
		t.Fatal("text must default off")
	}
	q, ok = parseTeamCapturePreview(base + "&includeText=true")
	if !ok || !q.IncludeText {
		t.Fatal("explicit opt-in rejected")
	}
	for _, bad := range []string{base + "&includeText=1", base + "&includeText=true&includeText=false", base + "&sourceId=7", base + "&revision=3"} {
		if _, ok := parseTeamCapturePreview(bad); ok {
			t.Fatal("bad preview accepted")
		}
	}
}
