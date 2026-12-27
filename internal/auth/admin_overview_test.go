package auth

import "testing"

func TestOverviewBoundsAndTruthfulHistory(t *testing.T) {
	if m := overviewBounded(0, 0); m.State != "exact" || m.Value == nil || *m.Value != 0 {
		t.Fatal(m)
	}
	if m := overviewBounded(overviewRowLimit+1, overviewRowLimit+1); m.State != "limit" || m.Value != nil {
		t.Fatal(m)
	}
	for _, value := range []int64{-1, overviewMaxSafeInteger + 1} {
		if m := overviewExact(value); m.State != "unavailable" || m.Value != nil {
			t.Fatal(m)
		}
	}
	for _, h := range []overviewHistory{overviewHistoryResult(3, 2, 1, 2, 3), overviewHistoryResult(3, 3, 2, 1, 3), overviewHistoryResult(3, 3, 1, 2, 4)} {
		if h.State != "unavailable" || h.Days7 != nil {
			t.Fatal(h)
		}
	}
	if h := overviewHistoryResult(overviewHistoryLimit+1, overviewHistoryLimit+1, 0, 0, 0); h.State != "limit" || h.Days7 != nil {
		t.Fatal(h)
	}
	if h := overviewHistoryResult(3, 3, 1, 2, 3); h.State != "exact" || h.Days7 == nil || *h.Days7 != 1 || *h.Days30 != 2 || *h.Days90 != 3 {
		t.Fatal(h)
	}
}
