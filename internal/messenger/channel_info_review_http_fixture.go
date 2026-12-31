//go:build channelpreferencesreview

package messenger

// Deliberately tagged synthetic adapters; ordinary build has no exported route.
import (
	"net/http"
	"strconv"
)

// Favorite-only write shape: mute, account or channel in JSON are rejected by
// existing strict readChannelJSON. This review handler is never registered in
// Server.Handler or advertised in session capabilities.
type channelFavoriteReviewInput struct {
	MembershipProof string `json:"membershipProof"`
	Version         *int64 `json:"version"`
	Favorite        *bool  `json:"favorite"`
}

func (s Server) channelFavoriteReviewHTTP(key []byte, enabled bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !enabled || len(key) != 32 {
			http.NotFound(w, r)
			return
		}
		cap, ok := s.channelRequest(w, r)
		if !ok {
			return
		}
		// Only the explicitly enabled disposable review schema may exercise this
		// handler. Future production enable requires registered migration and
		// verified capability bootstrap, not just a table name or a client flag.
		var available bool
		if err := s.Store.DB.QueryRow(r.Context(), `SELECT to_regclass('messenger_channel_personal_preferences') IS NOT NULL`).Scan(&available); err != nil || !available {
			unavailable(w)
			return
		}
		var input *channelPreferenceReviewInput
		switch r.Method {
		case http.MethodGet:
		case http.MethodPut:
			var body channelFavoriteReviewInput
			if !readChannelJSON(w, r, &body, 1024) {
				return
			}
			if body.Favorite == nil || body.Version == nil {
				channelError(w, errChannelInput)
				return
			}
			input = &channelPreferenceReviewInput{MembershipProof: body.MembershipProof, Version: body.Version, Favorite: body.Favorite}
		default:
			w.Header().Set("Allow", "GET, PUT")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		value, err := s.Store.channelPreferenceReview(r.Context(), key, cap, r.PathValue("id"), input)
		if err != nil {
			channelError(w, err)
			return
		}
		response(w, http.StatusOK, value)
	}
}

// Only a disposable tagged fixture may mount this handler. No active route or
// capability is registered, even if a table happens to exist.
func (s Server) channelInfoMetadataReviewHTTP(key []byte, enabled bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !enabled || len(key) != 32 {
			http.NotFound(w, r)
			return
		}
		cap, ok := s.channelRequest(w, r)
		if !ok {
			return
		}
		var available bool
		if err := s.Store.DB.QueryRow(r.Context(), `SELECT to_regclass('messenger_channel_info_metadata') IS NOT NULL`).Scan(&available); err != nil || !available {
			unavailable(w)
			return
		}
		var input *channelInfoMetadataReviewInput
		var version int64
		switch r.Method {
		case http.MethodGet:
			q := r.URL.Query()
			values := q["version"]
			if len(q) != 1 || len(values) != 1 {
				channelError(w, errChannelInput)
				return
			}
			v, e := strconv.ParseInt(values[0], 10, 64)
			if e != nil || strconv.FormatInt(v, 10) != values[0] {
				channelError(w, errChannelInput)
				return
			}
			version = v
		case http.MethodPut:
			var body channelInfoMetadataReviewInput
			if r.URL.RawQuery != "" {
				channelError(w, errChannelInput)
				return
			}
			if !readChannelJSON(w, r, &body, 8192) {
				return
			}
			if body.ChannelVersion == nil {
				channelError(w, errChannelInput)
				return
			}
			version = *body.ChannelVersion
			input = &body
		default:
			w.Header().Set("Allow", "GET, PUT")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		value, err := s.Store.channelInfoMetadataReview(r.Context(), key, cap, r.PathValue("id"), version, input)
		if err != nil {
			channelError(w, err)
			return
		}
		response(w, http.StatusOK, value)
	}
}
