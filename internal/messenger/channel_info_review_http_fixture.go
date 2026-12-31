//go:build channelpreferencesreview

package messenger

import (
	"context"
	"net/http"
	"phara/internal/platform"
)

// Historical isolated review tables are not an ordinary capability.
func (s Server) channelFavoriteReviewHTTP(key []byte, enabled bool) http.HandlerFunc {
	return s.channelFavoriteHTTP(key, enabled, false)
}
func (s Server) channelInfoMetadataReviewHTTP(key []byte, enabled bool) http.HandlerFunc {
	return s.channelInfoMetadataHTTP(key, enabled, false)
}

func (s Store) channelPreferenceReview(ctx context.Context, key []byte, cap platform.Capability, channel string, in *channelPreferenceReviewInput) (channelPreferenceReviewValue, error) {
	return s.channelPreferenceReviewWithSchema(ctx, key, cap, channel, in, false)
}

func (s Store) channelInfoMetadataReview(ctx context.Context, key []byte, cap platform.Capability, id string, expectedChannelVersion int64, in *channelInfoMetadataReviewInput) (channelInfoMetadataReviewValue, error) {
	return s.channelInfoMetadataReviewWithSchema(ctx, key, cap, id, expectedChannelVersion, in, false)
}
