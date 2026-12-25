package auth

import (
	"slices"
	"testing"
)

func TestBoardFieldVisibility(t *testing.T) {
	fields := []taskField{{ID: 7, Name: "Приоритет", Type: "list"}, {ID: 8, Name: "Priority", Hidden: true}, {ID: 9, Name: "Priority", Archived: true}}
	allowed := boardFieldOptions(fields)
	if !allowed["field:7"] || allowed["field:8"] || allowed["field:9"] || !allowed["parent"] || !allowed["timelineStart"] {
		t.Fatal(allowed)
	}
	if !slices.Contains(defaultBoardFields(fields), "field:7") {
		t.Fatal("priority not default-visible")
	}
	for _, bad := range [][]string{nil, {"field:8"}, {"field:999"}, {"status", "status"}, {"javascript:bad"}} {
		if validBoardFields(bad, allowed) {
			t.Fatalf("accepted %v", bad)
		}
	}
	if !validBoardFields([]string{}, allowed) || !validBoardFields([]string{"parent", "field:7"}, allowed) {
		t.Fatal("valid layout rejected")
	}
}
