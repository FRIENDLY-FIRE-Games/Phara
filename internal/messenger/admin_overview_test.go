package messenger

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestAdminOverviewCounts(t *testing.T) {
	now := time.Now().UTC()
	exact := adminOverviewCounts(now, 3, 2, 6, 5, 1, 2, 3)
	if exact.ActiveChannels.State != "exact" || *exact.ActiveChannels.Value != 2 || exact.RetainedMessages.State != "exact" || *exact.RetainedMessages.Total != 5 || *exact.RetainedMessages.Days90 != 3 {
		t.Fatalf("incorrect aggregate: %+v", exact)
	}
	limited := adminOverviewCounts(now, 50001, 2, 50001, 3, 1, 2, 3)
	raw, _ := json.Marshal(limited)
	if limited.ActiveChannels.State != "limit" || limited.RetainedMessages.State != "limit" || strings.Contains(string(raw), "\"total\"") || strings.Contains(string(raw), "\"value\"") || strings.Contains(string(raw), "\"days7\"") {
		t.Fatalf("partial values leaked: %s", raw)
	}
	malformed := adminOverviewCounts(now, 2, 3, 2, 3, 2, 1, 3)
	if malformed.ActiveChannels.State != "unavailable" || malformed.RetainedMessages.State != "unavailable" {
		t.Fatal("invalid counters accepted")
	}
	empty := adminOverviewCounts(now, 0, 0, 0, 0, 0, 0, 0)
	if *empty.ActiveChannels.Value != 0 || *empty.RetainedMessages.Total != 0 || *empty.RetainedMessages.Days7 != 0 {
		t.Fatal("measured zero lost")
	}
}
