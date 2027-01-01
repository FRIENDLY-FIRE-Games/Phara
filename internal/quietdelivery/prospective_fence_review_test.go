package quietdelivery

import "testing"

func TestProspectiveFenceRejectsHistoryAndUnknown(t *testing.T) {
	const epoch = "11111111-1111-4111-8111-111111111111"
	const foreign = "22222222-2222-4222-8222-222222222222"
	const last = "33333333-3333-4333-8333-333333333333"
	const next = "44444444-4444-4444-8444-444444444444"
	state := prospectiveFencePosition{epoch, 9, 2, true, last, [32]byte{1}}
	event := prospectiveFenceEvent{epoch, 9, 3, next, [32]byte{2}}
	cases := []struct {
		name  string
		state prospectiveFencePosition
		event prospectiveFenceEvent
		want  prospectiveFenceDisposition
	}{
		{"next", state, event, prospectiveApplyNext},
		{"foreign epoch", state, prospectiveFenceEvent{foreign, 9, 3, next, [32]byte{2}}, prospectiveReject},
		{"foreign recipient", state, prospectiveFenceEvent{epoch, 10, 3, next, [32]byte{2}}, prospectiveReject},
		{"prior generation", state, prospectiveFenceEvent{epoch, 9, 1, next, [32]byte{2}}, prospectiveReject},
		{"exact retry", state, prospectiveFenceEvent{epoch, 9, 2, last, [32]byte{1}}, prospectiveDuplicate},
		{"same generation conflict", state, prospectiveFenceEvent{epoch, 9, 2, next, [32]byte{2}}, prospectiveMarkUnknown},
		{"reused identity", state, prospectiveFenceEvent{epoch, 9, 3, last, [32]byte{2}}, prospectiveMarkUnknown},
		{"gap", state, prospectiveFenceEvent{epoch, 9, 4, next, [32]byte{2}}, prospectiveMarkUnknown},
		{"zero digest", state, prospectiveFenceEvent{epoch, 9, 3, next, [32]byte{}}, prospectiveReject},
		{"missing state", prospectiveFencePosition{}, event, prospectiveReject},
		{"unknown next", prospectiveFencePosition{epoch, 9, 2, false, last, [32]byte{1}}, event, prospectiveReject},
		{"unknown retry", prospectiveFencePosition{epoch, 9, 2, false, last, [32]byte{1}}, prospectiveFenceEvent{epoch, 9, 2, last, [32]byte{1}}, prospectiveReject},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := classifyProspectiveFence(c.state, c.event); got != c.want {
				t.Fatalf("got %d want %d", got, c.want)
			}
		})
	}
}
