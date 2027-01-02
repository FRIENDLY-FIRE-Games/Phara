package auth

import (
	"slices"
	"testing"
)

func TestCalendarCategoryRights(t *testing.T) {
	owner := int64(7)
	for name, test := range map[string]struct {
		owner   *int64
		account browserSession
		editor  bool
		want    calendarRights
	}{
		"own personal":        {&owner, browserSession{ID: 7}, false, calendarRights{true, true, true}},
		"admin and another's": {&owner, browserSession{ID: 8, Admin: true}, false, calendarRights{}},
		"common reader":       {nil, browserSession{ID: 8}, false, calendarRights{view: true}},
		"common editor":       {nil, browserSession{ID: 8}, true, calendarRights{view: true, write: true}},
		"common admin":        {nil, browserSession{ID: 8, Admin: true}, false, calendarRights{view: true, manage: true}},
	} {
		if got := calendarCategoryRights(test.owner, test.account, test.editor); got != test.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestCalendarCategoryInput(t *testing.T) {
	input := calendarCategoryInput{Name: " Дом ", Color: "#1a2b3c", Editors: []string{"B@x.test", " a@x.test", "b@x.test"}}
	if err := input.validate(); err != nil || input.Name != "Дом" || !slices.Equal(input.Editors, []string{"a@x.test", "b@x.test"}) {
		t.Fatal(err, input)
	}
	for _, invalid := range []calendarCategoryInput{{Color: "#1a2b3c"}, {Name: "Дом", Color: "red"}} {
		if invalid.validate() == nil {
			t.Errorf("accepted %+v", invalid)
		}
	}
}
