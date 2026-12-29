package visualboard

import "unicode/utf8"

// Role is derived from the current workspace membership, never from a board
// request. Management-only (the empty role) is not content access.
type Role string

const (
	Reader Role = "reader"
	Editor Role = "editor"
)

type Permission uint8

const (
	View Permission = 1 << iota
	Comment
	Edit
	Reset
)

type Policy struct {
	Enabled                   bool
	AllowCrossSpaceReferences bool
	Allowed                   Permission // only View, Comment, Edit may be configured
}

type Viewer struct {
	AccountID      int64
	SpaceID        int64
	Active         bool
	Role           Role
	Human          bool
	ServiceScope   Permission // explicit existing workspace service-token grants
	CanManageSpace bool       // existing workspace management decision, not a board grant
}

// Permissions intersects current workspace rights, board policy and explicit
// service scope. Default zero Policy is OFF. Reset is management, not a grant
// that an ordinary editor or a service token can acquire.
func Permissions(board Board, viewer Viewer, policy Policy) Permission {
	if board.Validate() != nil || viewer.AccountID <= 0 || viewer.SpaceID != board.SpaceID || !viewer.Active || !policy.Enabled || policy.Allowed & ^(View|Comment|Edit) != 0 {
		return 0
	}
	var result Permission
	switch viewer.Role {
	case Reader:
		result = View | Comment
	case Editor:
		result = View | Comment | Edit
	default:
		return 0
	}
	result &= policy.Allowed
	if !viewer.Human {
		result &= viewer.ServiceScope & (View | Comment | Edit)
	}
	if result&View == 0 {
		return 0
	}
	if viewer.Human && viewer.CanManageSpace {
		result |= Reset
	}
	return result
}

type SourceKind string

const (
	TaskSource     SourceKind = "task"
	DocumentSource SourceKind = "document"
)

// SourceBinding is a server-private target locator, not a board event DTO.
// Even accidental JSON serialization cannot disclose its source IDs or kind.
type SourceBinding struct {
	Kind     SourceKind `json:"-"`
	SpaceID  int64      `json:"-"`
	TargetID int64      `json:"-"`
}

func (s SourceBinding) valid() bool {
	return (s.Kind == TaskSource || s.Kind == DocumentSource) && s.SpaceID > 0 && s.TargetID > 0
}

type ReferenceBinding struct {
	BoardID  ID            `json:"-"`
	ObjectID ID            `json:"-"`
	Slot     ID            `json:"-"`
	Source   SourceBinding `json:"-"`
}

// AuthorizedSource describes a fresh source-ACL-filtered result. The eventual
// workspace adapter must resolve with current viewer account and actual
// task/document policy (including drafts and field-level permissions).
type AuthorizedSource struct {
	Source  SourceBinding `json:"-"`
	Label   string        `json:"-"`
	Version int64         `json:"-"`
	CanEdit bool          `json:"-"`
}

type SourceLookup func(viewer Viewer, source SourceBinding) (AuthorizedSource, bool)

type ReferenceView struct {
	Slot      ID               `json:"slot"`
	Available bool             `json:"available"`
	Target    *ReferenceTarget `json:"target,omitempty"`
}

type ReferenceTarget struct {
	Kind     SourceKind `json:"kind"`
	SpaceID  int64      `json:"spaceId"`
	TargetID int64      `json:"targetId"`
	Label    string     `json:"label"`
	Version  int64      `json:"version"`
	CanEdit  bool       `json:"canEdit"`
}

// ProjectReference returns the same generic placeholder for a missing or
// inaccessible source. It never consults source ACL for a board-denied caller.
// Source data exists only in this separately authorized projection, not in
// Object, snapshot, operation or template data. Do not retain it in history.
func ProjectReference(board Board, object Object, binding ReferenceBinding, viewer Viewer, policy Policy, lookup SourceLookup) (ReferenceView, error) {
	permissions := Permissions(board, viewer, policy)
	if permissions&View == 0 {
		return ReferenceView{}, ErrForbidden
	}
	if object.BoardID != board.ID || object.Kind != Reference || !object.ID.Valid() || !object.ReferenceSlot.Valid() {
		return ReferenceView{}, ErrInvalid
	}
	view := ReferenceView{Slot: object.ReferenceSlot}
	if binding.BoardID != board.ID || binding.ObjectID != object.ID || binding.Slot != object.ReferenceSlot || !binding.Source.valid() || (!policy.AllowCrossSpaceReferences && binding.Source.SpaceID != board.SpaceID) || lookup == nil {
		return view, nil
	}
	found, allowed := lookup(viewer, binding.Source)
	if !allowed || found.Source != binding.Source || len(found.Label) > 1024 || !utf8.ValidString(found.Label) || found.Version <= 0 {
		return view, nil
	}
	view.Available = true
	view.Target = &ReferenceTarget{Kind: found.Source.Kind, SpaceID: found.Source.SpaceID, TargetID: found.Source.TargetID, Label: found.Label, Version: found.Version, CanEdit: found.Source.Kind == TaskSource && found.CanEdit && permissions&Edit != 0}
	return view, nil
}
