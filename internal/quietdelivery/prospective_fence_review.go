package quietdelivery

// Review-only prospective fence transition classification. No DB, private
// transport, runtime caller, authorization decision or ordinary route. The
// inputs must eventually originate from current locked DB state and a verified
// directional signed event; classification cannot establish those facts.
import "phara/internal/platform"

type prospectiveFencePosition struct {
	Epoch       string
	Recipient   int64 // 0 is global
	Generation  int64
	Current     bool
	EventID     string
	EventDigest [32]byte
}

type prospectiveFenceEvent struct {
	Epoch       string
	Recipient   int64
	Generation  int64
	EventID     string
	EventDigest [32]byte
}

type prospectiveFenceDisposition uint8

const (
	prospectiveReject      prospectiveFenceDisposition = iota
	prospectiveDuplicate                               // authenticated exact immutable event; never a new write
	prospectiveApplyNext                               // eligible for locked CAS, not permission to deliver
	prospectiveMarkUnknown                             // gap/conflict; no history reconstruction or reopen
)

func classifyProspectiveFence(current prospectiveFencePosition, incoming prospectiveFenceEvent) prospectiveFenceDisposition {
	if !platform.ValidID(current.Epoch) || !platform.ValidID(incoming.Epoch) || current.Epoch != incoming.Epoch || current.Recipient < 0 || current.Recipient != incoming.Recipient || current.Generation <= 0 || incoming.Generation <= 0 || !platform.ValidID(current.EventID) || !platform.ValidID(incoming.EventID) || current.EventDigest == ([32]byte{}) || incoming.EventDigest == ([32]byte{}) {
		return prospectiveReject
	}
	if !current.Current {
		return prospectiveReject // unknown is sticky, even for an exact retry
	}
	if incoming.Generation < current.Generation {
		return prospectiveReject
	}
	if incoming.Generation == current.Generation {
		if incoming.EventID == current.EventID && incoming.EventDigest == current.EventDigest {
			return prospectiveDuplicate
		}
		return prospectiveMarkUnknown
	}
	if incoming.Generation-current.Generation != 1 || incoming.EventID == current.EventID || incoming.EventDigest == current.EventDigest {
		return prospectiveMarkUnknown
	}
	return prospectiveApplyNext
}
