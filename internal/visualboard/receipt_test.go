package visualboard

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestReplayStructuralReceipt(t *testing.T) {
	board := testBoard()
	v := Viewer{AccountID: 42, SpaceID: board.SpaceID, Active: true, Human: true, Role: Editor}
	p := Policy{Enabled: true, Allowed: View | Edit}
	op := OperationIdentity{Protocol: SchemaVersion, BoardID: board.ID, Generation: board.Generation, ClientID: testID(2), OpID: testID(3), BaseSeq: 4}
	digest, err := ParseRequestHash(strings.Repeat("a", 64))
	wantErr(t, err, nil)
	receipt := StructuralReceipt{Key: OperationKey{AccountID: v.AccountID, BoardID: board.ID, Generation: board.Generation, OpID: op.OpID}, RequestHash: digest, Seq: 6, Targets: []TargetResult{{ID: testID(4), Revision: 2, Action: Updated}}}
	got, err := ReplayStructuralReceipt(board, v, p, op, digest, receipt)
	wantErr(t, err, nil)
	want := StructuralAck{OpID: op.OpID, Generation: board.Generation, Seq: 6, Targets: receipt.Targets}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("receipt differs: %+v", got)
	}
	got.Targets[0].Revision = 999
	if receipt.Targets[0].Revision != 2 {
		t.Fatal("ack aliased durable result")
	}
	raw, err := json.Marshal(receipt)
	wantErr(t, err, nil)
	if string(raw) != "{}" {
		t.Fatalf("private receipt serialized: %s", raw)
	}
	// Revision subsequently advances; retry is still the exact prior result.
	board.Revision++
	got, err = ReplayStructuralReceipt(board, v, p, op, digest, receipt)
	wantErr(t, err, nil)
	if !reflect.DeepEqual(got, want) {
		t.Fatal("retry changed accepted result")
	}
	for name, change := range map[string]func(*Viewer, *Policy){
		"inactive":        func(v *Viewer, _ *Policy) { v.Active = false },
		"reader":          func(v *Viewer, _ *Policy) { v.Role = Reader },
		"foreign space":   func(v *Viewer, _ *Policy) { v.SpaceID++ },
		"policy revoked":  func(_ *Viewer, p *Policy) { p.Allowed = View },
		"service revoked": func(v *Viewer, _ *Policy) { v.Human = false; v.ServiceScope = View },
	} {
		t.Run(name, func(t *testing.T) {
			viewer, policy := v, p
			change(&viewer, &policy)
			ack, err := ReplayStructuralReceipt(board, viewer, policy, op, digest, receipt)
			wantErr(t, err, ErrForbidden)
			if !reflect.DeepEqual(ack, StructuralAck{}) {
				t.Fatal("denied returned receipt")
			}
		})
	}
	other := v
	other.AccountID++
	_, err = ReplayStructuralReceipt(board, other, p, op, digest, receipt)
	wantErr(t, err, ErrConflict)
	wrongDigest, err := ParseRequestHash(strings.Repeat("b", 64))
	wantErr(t, err, nil)
	_, err = ReplayStructuralReceipt(board, v, p, op, wrongDigest, receipt)
	wantErr(t, err, ErrConflict)
	reset := board
	reset.Generation++
	_, err = ReplayStructuralReceipt(reset, v, p, op, digest, receipt)
	wantErr(t, err, ErrConflict)
	for name, change := range map[string]func(*StructuralReceipt){
		"before base":       func(r *StructuralReceipt) { r.Seq = op.BaseSeq },
		"future seq":        func(r *StructuralReceipt) { r.Seq = board.Revision + 1 },
		"empty targets":     func(r *StructuralReceipt) { r.Targets = nil },
		"duplicate targets": func(r *StructuralReceipt) { r.Targets = append(r.Targets, r.Targets[0]) },
		"invalid revision":  func(r *StructuralReceipt) { r.Targets[0].Revision = 0 },
		"invalid action":    func(r *StructuralReceipt) { r.Targets[0].Action = "secret" },
	} {
		t.Run(name, func(t *testing.T) {
			r := receipt
			r.Targets = append([]TargetResult(nil), receipt.Targets...)
			change(&r)
			ack, err := ReplayStructuralReceipt(board, v, p, op, digest, r)
			wantErr(t, err, ErrInvalid)
			if !reflect.DeepEqual(ack, StructuralAck{}) {
				t.Fatal("corrupt receipt returned ack")
			}
		})
	}
}
