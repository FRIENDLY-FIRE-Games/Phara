package messenger

import "errors"

// Exact ordinary startup guard retained from 7e3feae while the optional
// mention sender, worker and capability remain outside this release.
func ChannelMentionReviewStartupGuard(raw string) error {
	switch raw {
	case "", "0":
		return nil
	case "1":
		return errors.New("messenger mention review activation unavailable: durable owner/schema/worker release gate not approved")
	default:
		return errors.New("invalid messenger mention review flag; expected 0")
	}
}