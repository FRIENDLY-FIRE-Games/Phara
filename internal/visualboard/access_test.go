package visualboard

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestWorkspacePermissionsNeverElevate(t *testing.T) {
	b := testBoard()
	p := Policy{Enabled: true, Allowed: View | Comment | Edit}
	base := Viewer{AccountID: 42, SpaceID: b.SpaceID, Active: true, Human: true, Role: Reader}
	cases := []struct {
		name   string
		change func(*Viewer, *Policy)
		want   Permission
	}{
		{"reader", func(*Viewer, *Policy) {}, View | Comment},
		{"editor", func(v *Viewer, _ *Policy) { v.Role = Editor }, View | Comment | Edit},
		{"reader comment off", func(_ *Viewer, p *Policy) { p.Allowed = View | Edit }, View},
		{"management no content", func(v *Viewer, _ *Policy) { v.Role = ""; v.CanManageSpace = true }, 0},
		{"space manager", func(v *Viewer, _ *Policy) { v.CanManageSpace = true }, View | Comment | Reset},
		{"ordinary editor no reset", func(v *Viewer, _ *Policy) { v.Role = Editor; v.CanManageSpace = false }, View | Comment | Edit},
		{"inactive", func(v *Viewer, _ *Policy) { v.Active = false; v.CanManageSpace = true }, 0},
		{"foreign space", func(v *Viewer, _ *Policy) { v.SpaceID++; v.CanManageSpace = true }, 0},
		{"missing account", func(v *Viewer, _ *Policy) { v.AccountID = 0 }, 0},
		{"unknown role", func(v *Viewer, _ *Policy) { v.Role = "admin" }, 0},
		{"disabled", func(_ *Viewer, p *Policy) { p.Enabled = false }, 0},
		{"policy cannot grant reset", func(_ *Viewer, p *Policy) { p.Allowed |= Reset }, 0},
		{"edit without view", func(v *Viewer, p *Policy) { v.Role = Editor; p.Allowed = Edit }, 0},
		{"no service grant", func(v *Viewer, _ *Policy) { v.Human = false; v.Role = Editor }, 0},
		{"service cannot reset", func(v *Viewer, _ *Policy) {
			v.Human = false
			v.Role = Editor
			v.CanManageSpace = true
			v.ServiceScope = View | Edit | Reset
		}, View | Edit},
		{"service cannot elevate reader", func(v *Viewer, _ *Policy) { v.Human = false; v.ServiceScope = View | Edit }, View},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v, policy := base, p
			c.change(&v, &policy)
			if actual := Permissions(b, v, policy); actual != c.want {
				t.Fatalf("got %d want %d", actual, c.want)
			}
		})
	}
	if got := Permissions(b, base, Policy{}); got != 0 {
		t.Fatal("default policy must be off")
	}
}

func TestReferenceProjectionAccessAndNoPrivateSerialization(t *testing.T) {
	b := testBoard()
	o := testObject(2, Reference, "")
	o.ReferenceSlot = testID(3)
	bind := ReferenceBinding{BoardID: b.ID, ObjectID: o.ID, Slot: o.ReferenceSlot, Source: SourceBinding{Kind: TaskSource, SpaceID: 777, TargetID: 888}}
	v := Viewer{AccountID: 42, SpaceID: b.SpaceID, Active: true, Human: true, Role: Editor}
	policy := Policy{Enabled: true, Allowed: View | Comment | Edit, AllowCrossSpaceReferences: true}
	calls := 0
	allow := SourceLookup(func(viewer Viewer, source SourceBinding) (AuthorizedSource, bool) {
		calls++
		if viewer.AccountID != v.AccountID || source != bind.Source {
			t.Fatal("wrong source lookup identity")
		}
		return AuthorizedSource{Source: source, Label: "PRIVATE-TEST-SOURCE", Version: 12, CanEdit: true}, true
	})
	// All shareable structural snapshots omit source kind, IDs and labels.
	raw, err := json.Marshal(struct {
		Object   Object
		Binding  ReferenceBinding
		Source   SourceBinding
		Resolved AuthorizedSource
	}{o, bind, bind.Source, AuthorizedSource{Source: bind.Source, Label: "PRIVATE-TEST-SOURCE", Version: 12, CanEdit: true}})
	wantErr(t, err, nil)
	for _, secret := range []string{"777", "888", "PRIVATE-TEST-SOURCE", "task"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("private source leaked: %s", raw)
		}
	}
	hidden := ReferenceView{Slot: o.ReferenceSlot}
	deny := SourceLookup(func(Viewer, SourceBinding) (AuthorizedSource, bool) {
		return AuthorizedSource{Source: bind.Source, Label: "PRIVATE-TEST-SOURCE", Version: 12, CanEdit: true}, false
	})
	denied, err := ProjectReference(b, o, bind, v, policy, deny)
	wantErr(t, err, nil)
	if !reflect.DeepEqual(denied, hidden) {
		t.Fatal("denied source not generic")
	}
	missing, err := ProjectReference(b, o, ReferenceBinding{}, v, policy, allow)
	wantErr(t, err, nil)
	if !reflect.DeepEqual(missing, hidden) || calls != 0 {
		t.Fatal("missing source differs or lookup ran")
	}
	encoded, err := json.Marshal(denied)
	wantErr(t, err, nil)
	if string(encoded) != fmtHidden(o.ReferenceSlot) {
		t.Fatalf("wrong wire placeholder: %s", encoded)
	}
	foreign := bind
	foreign.BoardID = testID(8)
	got, err := ProjectReference(b, o, foreign, v, policy, allow)
	wantErr(t, err, nil)
	if !reflect.DeepEqual(got, hidden) || calls != 0 {
		t.Fatal("foreign binding accepted")
	}
	restricted := policy
	restricted.AllowCrossSpaceReferences = false
	got, err = ProjectReference(b, o, bind, v, restricted, allow)
	wantErr(t, err, nil)
	if !reflect.DeepEqual(got, hidden) || calls != 0 {
		t.Fatal("cross-space binding ignored policy")
	}
	revoked := v
	revoked.Active = false
	_, err = ProjectReference(b, o, bind, revoked, policy, allow)
	wantErr(t, err, ErrForbidden)
	if calls != 0 {
		t.Fatal("board-denied viewer queried source")
	}
	result, err := ProjectReference(b, o, bind, v, policy, allow)
	wantErr(t, err, nil)
	if !result.Available || result.Target == nil || result.Target.TargetID != bind.Source.TargetID || !result.Target.CanEdit {
		t.Fatal("authorized projection missing")
	}
	reader := v
	reader.Role = Reader
	result, err = ProjectReference(b, o, bind, reader, policy, allow)
	wantErr(t, err, nil)
	if result.Target == nil || result.Target.CanEdit {
		t.Fatal("reader elevated")
	}
	wrong := SourceLookup(func(_ Viewer, source SourceBinding) (AuthorizedSource, bool) {
		source.TargetID++
		return AuthorizedSource{Source: source, Label: "WRONG", Version: 1}, true
	})
	got, err = ProjectReference(b, o, bind, v, policy, wrong)
	wantErr(t, err, nil)
	if !reflect.DeepEqual(got, hidden) {
		t.Fatal("wrong source projection accepted")
	}
	got, err = ProjectReference(b, o, bind, v, policy, deny)
	wantErr(t, err, nil)
	if !reflect.DeepEqual(got, hidden) {
		t.Fatal("revoked source remained cached by domain")
	}
}
func fmtHidden(slot ID) string { return `{"slot":"` + string(slot) + `","available":false}` }
