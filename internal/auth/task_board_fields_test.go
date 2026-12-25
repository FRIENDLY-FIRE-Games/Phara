package auth

import (
	"slices"
	"strings"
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

func TestBoardFieldValueFilterAppliesToFieldRows(t *testing.T) {
	const where = " AND f.id=ANY($3::bigint[])"
	for _, typ := range []string{"date", "text", "number", "checkbox", "list", "employee"} {
		column := taskFieldValuesColumnWhere(typ, where)
		if typ == "list" || typ == "employee" {
			column = taskChoiceValuesColumnWhere(typ, where)
		}
		if strings.Count(column, where) != 1 || !strings.Contains(column, "WHERE f.space_id=t.space_id AND f.kind=t.kind AND NOT (f.hidden OR f.archived)"+where+" AND f.value_type='"+typ+"'") {
			t.Fatalf("field %s predicate must restrict the aggregate field rows, not their value joins: %s", typ, column)
		}
	}
}
