package presence

import (
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"phara/internal/platform"
)

const MaxTemplates = 64 // provisional review bound.
// ServerAdmin is derived from the existing current HUMAN server-global admin
// and MFA session check; a workspace owner role is not the same authority.
// This review-only type is an internal contract, not an auth verifier.
type ServerAdmin struct {
	Session          HumanSession
	ServerAdmin, MFA bool
}
type Template struct {
	ID          string
	Name, Emoji string
	Enabled     bool
	Version     int64
}
type Catalog struct {
	scope, incarnation string
	version            int64
	templates          map[string]Template
}

func NewCatalog(scope, incarnation string) (*Catalog, error) {
	if !platform.ValidID(scope) || !platform.ValidID(incarnation) {
		return nil, ErrInvalid
	}
	return &Catalog{scope: scope, incarnation: incarnation, version: 1, templates: map[string]Template{}}, nil
}
func (c *Catalog) Version() int64 {
	if c == nil {
		return 0
	}
	return c.version
}
func (c *Catalog) admin(p ServerAdmin, now time.Time) bool {
	return c != nil && p.ServerAdmin && p.MFA && p.Session.Binding.Scope == c.scope && p.Session.Binding.Incarnation == c.incarnation && p.Session.valid(p.Session.Binding, now)
}
func validName(s string) bool {
	if !utf8.ValidString(s) || strings.TrimSpace(s) != s || utf8.RuneCountInString(s) < 1 || utf8.RuneCountInString(s) > 40 {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) || r == '<' || r == '>' {
			return false
		}
	}
	return true
}

// ValidTemplateText validates presentation text/size only; the owner must also
// validate the actual approved emoji/current custom emoji in its transaction.
func ValidTemplateText(name, emoji string) bool {
	return validName(name) && len(emoji) > 0 && len(emoji) <= 128
}

// Emoji validation must be the current server-owned existing approved emoji
// catalog/Unicode validator, not arbitrary strings or a browser assertion.
// Upsert is versioned admin CRUD without hard deletion or assigning anyone.
func (c *Catalog) Upsert(now time.Time, p ServerAdmin, expectedCatalog, expectedTemplate int64, id, name, emoji string, enabled bool, validEmoji func(string) bool) (Template, error) {
	if c == nil || !platform.ValidID(id) || !ValidTemplateText(name, emoji) || validEmoji == nil {
		return Template{}, ErrInvalid
	}
	if !c.admin(p, now) {
		return Template{}, ErrDenied
	}
	if !validEmoji(emoji) {
		return Template{}, ErrInvalid
	}
	if expectedCatalog != c.version || c.version == math.MaxInt64 {
		return Template{}, ErrConflict
	}
	old, ok := c.templates[id]
	if ok && old.Version != expectedTemplate || !ok && expectedTemplate != 0 {
		return Template{}, ErrConflict
	}
	if !ok && len(c.templates) >= MaxTemplates {
		return Template{}, ErrCapacity
	}
	if ok && old.Version == math.MaxInt64 {
		return Template{}, ErrConflict
	}
	if ok && old.Name == name && old.Emoji == emoji && old.Enabled == enabled {
		return old, nil
	}
	v := Template{ID: id, Name: name, Emoji: emoji, Enabled: enabled, Version: old.Version + 1}
	c.templates[id] = v
	c.version++
	return v, nil
}

// A disabled template is retained, no user selection cascade or misleading
// stale label. Readers obtain a minimal current valid display tuple only.
type Label struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Emoji string `json:"emoji"`
}

func (c *Catalog) label(scope, incarnation, id string) *Label {
	if c == nil || c.scope != scope || c.incarnation != incarnation || id == "" {
		return nil
	}
	v, ok := c.templates[id]
	if !ok || !v.Enabled {
		return nil
	}
	return &Label{ID: v.ID, Name: v.Name, Emoji: v.Emoji}
}

// Audience is a server-side already authorized view decision. Do not decode
// it from a request; actual membership/DM ACL must be checked each read or
// subscription. Person means an existing visible person DTO, not global users.
type Surface string

const (
	Self                Surface = "self"
	VisiblePerson       Surface = "person"
	DirectMessageHeader Surface = "direct-header"
)

type Audience struct {
	Scope, Incarnation string
	ViewerID, TargetID int64
	Surface            Surface
	Authorized         bool
}
type Projection struct {
	Status              BaseStatus `json:"status"`
	Label               *Label     `json:"label,omitempty"`
	LastConfirmedOnline *time.Time `json:"lastConfirmedOnline,omitempty"`
}

func (s *State) Project(now time.Time, a Audience, catalog *Catalog) (Projection, error) {
	if s == nil || now.IsZero() || a.Scope != s.binding.Scope || a.Incarnation != s.binding.Incarnation || a.TargetID != s.binding.AccountID || a.ViewerID <= 0 || !a.Authorized {
		return Projection{}, ErrDenied
	}
	if a.Surface != Self && a.Surface != VisiblePerson && a.Surface != DirectMessageHeader || a.Surface == Self && a.ViewerID != a.TargetID || a.Surface == DirectMessageHeader && a.ViewerID == a.TargetID {
		return Projection{}, ErrDenied
	}
	out := Projection{Status: s.status(now), Label: catalog.label(s.binding.Scope, s.binding.Incarnation, s.settings.LabelID)}
	// Only the authorized DM header of the other participant sees an exact last
	// confirmed online timestamp, only when offline and known. Unknown/future
	// recovery checkpoint stays absent. Formatting is a local client concern.
	if a.Surface == DirectMessageHeader && out.Status == Offline && !s.lastConfirmed.IsZero() && !s.lastConfirmed.After(now) && !now.Before(s.lastMutation) && !now.Before(s.blockedUntil) {
		v := s.lastConfirmed.UTC()
		out.LastConfirmedOnline = &v
	}
	return out, nil
}
