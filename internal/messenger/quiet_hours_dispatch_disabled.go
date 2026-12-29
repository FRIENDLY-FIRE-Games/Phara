//go:build !phara_quiet_hours_fixture

package messenger

import "context"

// Normal builds contain no provider, callback, option, secret or route. This
// no-op leaves existing delivery semantics identical, and cannot be configured.
type draftQuietRingGuard struct{}

func (draftQuietRingGuard) permits(context.Context, Server, socialParticipant, socialParticipant) bool {
	return true
}
