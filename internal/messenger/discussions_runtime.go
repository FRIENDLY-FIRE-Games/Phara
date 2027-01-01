package messenger

import (
	"context"
	"errors"
)

// ConfigureOrdinaryDiscussions is a startup-only, default-OFF capability.
// A migration pin alone never enables it. A true flag requires the exact
// independently measured, already installed M013 catalogue; this method
// performs only read-side admission and cannot run a migration.
func (s *Server) ConfigureOrdinaryDiscussions(ctx context.Context, setting string) error {
	if s == nil || s.Store.discussionsReview {
		return errors.New("discussion startup already configured or unavailable")
	}
	if setting == "" || setting == "false" {
		return nil
	}
	if setting != "true" || s.Hub == nil || s.channelIdentity() == nil || s.Store.DB == nil || s.Store.Ready(ctx) != nil {
		return errors.New("discussion startup exact M013 schema or configuration unavailable")
	}
	s.Store.discussionsReview = true
	return nil
}

func (s Server) ordinaryDiscussionsReady(ctx context.Context) bool {
	return s.Store.discussionsReview && s.Store.DB != nil && s.Store.Ready(ctx) == nil
}
