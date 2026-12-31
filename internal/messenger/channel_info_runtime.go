package messenger

import (
	"context"
	"errors"
	"net/http"
)

type ordinaryChannelInfoRuntime struct{ favorite, metadata []byte }

// ConfigureOrdinaryChannelInfo is a trusted startup-only opt-in. The empty
// default never mounts routes; request input cannot enable this capability.
func (s *Server) ConfigureOrdinaryChannelInfo(ctx context.Context, serviceKey []byte, setting string) error {
	if s.ordinaryChannelInfo != nil {
		return errors.New("channel info startup already configured")
	}
	if setting == "" || setting == "false" {
		return nil
	}
	if setting != "true" || len(serviceKey) != 32 || s.Store.DB == nil || s.Store.Ready(ctx) != nil {
		return errors.New("channel info startup exact schema or configuration unavailable")
	}
	s.ordinaryChannelInfo = &ordinaryChannelInfoRuntime{channelPreferenceReviewKey(serviceKey), channelInfoMetadataReviewKey(serviceKey)}
	return nil
}

func (s Server) ordinaryChannelInfoReady(ctx context.Context) bool {
	return s.ordinaryChannelInfo != nil && s.Store.DB != nil && s.Store.Ready(ctx) == nil
}
func (s Server) registerOrdinaryChannelInfo(mux *http.ServeMux) {
	runtime := s.ordinaryChannelInfo
	if runtime == nil {
		return
	}
	const p = "/api/messenger/v1/channels/{id}/personal-preferences"
	const m = "/api/messenger/v1/channels/{id}/info-metadata"
	mux.HandleFunc("GET "+p, s.channelFavoriteHTTP(runtime.favorite, true, true))
	mux.HandleFunc("PUT "+p, s.channelFavoriteHTTP(runtime.favorite, true, true))
	mux.HandleFunc("GET "+m, s.channelInfoMetadataHTTP(runtime.metadata, true, true))
	mux.HandleFunc("PUT "+m, s.channelInfoMetadataHTTP(runtime.metadata, true, true))
}
