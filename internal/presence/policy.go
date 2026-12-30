package presence

// Review-only optional presentation contract. Actual message persistence,
// unread/read state, current conversation/media and mandatory security records
// are outside this policy; nothing here grants access or interrupts them.
type Decision uint8

const (
	Unknown Decision = iota
	Allow
	Deny
)

type OptionalKind uint8

const (
	OptionalNotification OptionalKind = iota + 1
	IncomingCall
)

type EffectiveInput struct {
	Mode                 Mode // persisted owner voluntary state; not derived offline/away indicator.
	ModeKnown            bool
	Quiet                Decision // actual owner effective quiet hours evaluation.
	Access               Decision // existing current recipient/sender/service ACL always required.
	ExistingNotification Decision // existing notification preferences, for this operation.
	ExistingRing         Decision // existing ring toggle, legacy DND and ignore, for calls only.
}

// Deny always wins across applicable restrictions; unknown cannot grant.
// DND persists offline, manual/auto-away are unrelated to optional delivery.
// An unrecognized action is not permitted, not a way to control existing chats.
// Keep this decision owner-side; sender-facing response must remain opaque.
func EffectiveOptional(kind OptionalKind, in EffectiveInput) Decision {
	if kind != OptionalNotification && kind != IncomingCall {
		return Unknown
	}
	mode := Unknown
	if in.ModeKnown && in.Mode.valid() {
		mode = Allow
		if in.Mode == DoNotDisturb {
			mode = Deny
		}
	}
	existing := in.ExistingNotification
	if kind == IncomingCall {
		existing = in.ExistingRing
	}
	result := Allow
	for _, x := range []Decision{mode, in.Quiet, in.Access, existing} {
		if x == Deny {
			return Deny
		}
		if x != Allow {
			result = Unknown
		}
	}
	return result
}
func PermitsOptional(kind OptionalKind, in EffectiveInput) bool {
	return EffectiveOptional(kind, in) == Allow
}
