package messenger

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"phara/internal/platform"
)

func channelError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errIdentityDenied):
		denied(w)
	case errors.Is(err, errChannelNotFound):
		response(w, http.StatusNotFound, map[string]string{"error": "channel-not-found"})
	case errors.Is(err, errChannelForbidden):
		response(w, http.StatusForbidden, map[string]string{"error": "channel-forbidden"})
	case errors.Is(err, errChannelConflict):
		response(w, http.StatusConflict, map[string]string{"error": "channel-conflict"})
	case errors.Is(err, errChannelInput):
		response(w, http.StatusBadRequest, map[string]string{"error": "channel-input"})
	default:
		unavailable(w)
	}
}
func readChannelJSON(w http.ResponseWriter, r *http.Request, target any, max int64) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, max))
	d.DisallowUnknownFields()
	if d.Decode(target) != nil || d.Decode(new(any)) != io.EOF {
		channelError(w, errChannelInput)
		return false
	}
	return true
}
func (s Server) channelRequest(w http.ResponseWriter, r *http.Request) (platform.Capability, bool) {
	cap, ok := s.authorize(w, r)
	if !ok {
		return cap, false
	}
	bound := r.Header.Values("X-Phara-Account")
	if len(bound) != 1 || bound[0] != strconv.FormatInt(cap.Subject, 10) {
		denied(w)
		return cap, false
	}
	return cap, true
}
func (s Server) channelIdentity() ChannelIdentity { p, _ := s.Identity.(ChannelIdentity); return p }
func (s Server) registerChannels(mux *http.ServeMux) {
	const base = "/api/messenger/v1"
	mux.HandleFunc("GET "+base+"/channels", s.listChannels)
	mux.HandleFunc("GET "+base+"/channels/directory", s.listChannels)
	mux.HandleFunc("POST "+base+"/channels", s.createChannel)
	mux.HandleFunc("PUT "+base+"/channels/{id}", s.updateChannel)
	mux.HandleFunc("POST "+base+"/channels/{id}/join", s.joinChannel)
	mux.HandleFunc("GET "+base+"/channels/{id}/members", s.channelMembers)
	mux.HandleFunc("PUT "+base+"/channels/{id}/members/{accountId}", s.changeChannelMember)
	mux.HandleFunc("DELETE "+base+"/channels/{id}/members/{accountId}", s.changeChannelMember)
	mux.HandleFunc("GET "+base+"/people", s.people)
	mux.HandleFunc("POST "+base+"/direct/{accountId}", s.openDirect)
	mux.HandleFunc("GET "+base+"/navigation/preferences", s.navigation)
	mux.HandleFunc("PUT "+base+"/navigation/preferences", s.navigation)
}
func (s Server) listChannels(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	directory := q.Get("directory") == "public" || strings.HasSuffix(r.URL.Path, "/directory")
	if q.Get("directory") != "" && q.Get("directory") != "public" {
		channelError(w, errChannelInput)
		return
	}
	channels, err := s.Store.Channels(r.Context(), cap.Subject, directory, q.Get("q"))
	if err != nil {
		channelError(w, err)
		return
	}
	ids := make([]int64, 0)
	for _, c := range channels {
		if c.Kind == "direct" {
			ids = append(ids, c.peerID)
		}
	}
	people, err := resolvePeople(r.Context(), s.channelIdentity(), r.Header.Get("X-Phara-Capability"), ids)
	if err != nil {
		channelError(w, err)
		return
	}
	for i := range channels {
		if channels[i].Kind == "direct" {
			if p, exists := people[channels[i].peerID]; exists {
				channels[i].Peer = &p
				channels[i].Name = p.DisplayName
				if channels[i].Name == "" {
					channels[i].Name = p.Handle
				}
			} else {
				channels[i].Name = "Личный диалог"
			}
		}
	}
	if !directory {
		counts, err := s.Store.UnreadCounts(r.Context(), cap.Subject)
		if err != nil {
			channelError(w, err)
			return
		}
		byID := map[string]int64{}
		for _, u := range counts.Channels {
			byID[u.ChannelID] = u.Unread
		}
		visible := channels[:0]
		for _, c := range channels {
			if n, ok := byID[c.ID]; ok {
				c.Unread = &n
				visible = append(visible, c)
			}
		}
		channels = visible
	}
	if r.Method == http.MethodGet && r.URL.Path == "/api/messenger/v1/channels" && r.URL.RawQuery == "" {
		s.writeCurrentChannelList(w, r, cap, channels)
		return
	}
	response(w, http.StatusOK, map[string]any{"channels": channels})
}
func (s Server) createChannel(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	var in channelInput
	if !readChannelJSON(w, r, &in, 8192) {
		return
	}
	in, err := normalizeChannel(in)
	if err == nil {
		err = validateChannelEmoji(r.Context(), s.channelIdentity(), in.Emoji)
	}
	if err != nil {
		channelError(w, err)
		return
	}
	c, err := s.Store.CreateChannel(r.Context(), cap.Subject, in)
	if err != nil {
		channelError(w, err)
		return
	}
	response(w, http.StatusCreated, c)
}
func (s Server) updateChannel(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	var in updateChannelInput
	if !readChannelJSON(w, r, &in, 8192) {
		return
	}
	id := r.PathValue("id")
	c, err := s.Store.Channel(r.Context(), cap.Subject, id)
	if err != nil {
		channelError(w, err)
		return
	}
	if !c.Member || !c.CanManage {
		channelError(w, errChannelForbidden)
		return
	}
	if c.Emoji != strings.TrimSpace(in.Emoji) {
		if err = validateChannelEmoji(r.Context(), s.channelIdentity(), in.Emoji); err != nil {
			channelError(w, err)
			return
		}
	}
	c, err = s.Store.UpdateChannel(r.Context(), cap.Subject, id, in)
	if err != nil {
		channelError(w, err)
		return
	}
	response(w, http.StatusOK, c)
}
func (s Server) joinChannel(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	var in struct{}
	if !readChannelJSON(w, r, &in, 256) {
		return
	}
	c, err := s.Store.JoinChannel(r.Context(), cap.Subject, r.PathValue("id"))
	if err != nil {
		channelError(w, err)
		return
	}
	response(w, http.StatusOK, c)
}
func (s Server) channelMembers(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	ids, err := s.Store.MemberIDs(r.Context(), cap.Subject, r.PathValue("id"))
	if err != nil {
		channelError(w, err)
		return
	}
	people, err := resolvePeople(r.Context(), s.channelIdentity(), r.Header.Get("X-Phara-Capability"), ids)
	if err != nil {
		channelError(w, err)
		return
	}
	// The identity round-trip can overlap an eviction; recheck current membership
	// before returning the private member list.
	channel, err := s.Store.Channel(r.Context(), cap.Subject, r.PathValue("id"))
	if err != nil {
		channelError(w, err)
		return
	}
	if !channel.Member {
		channelError(w, errChannelNotFound)
		return
	}
	out := make([]Person, 0, len(people))
	for _, id := range ids {
		if p, exists := people[id]; exists {
			out = append(out, p)
		}
	}
	response(w, http.StatusOK, map[string]any{"people": out})
}
func accountPath(r *http.Request) (int64, bool) {
	raw := r.PathValue("accountId")
	id, err := strconv.ParseInt(raw, 10, 64)
	return id, err == nil && id > 0 && strconv.FormatInt(id, 10) == raw
}
func (s Server) changeChannelMember(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	target, ok := accountPath(r)
	if !ok {
		channelError(w, errChannelInput)
		return
	}
	add := r.Method == http.MethodPut
	id := r.PathValue("id")
	if add {
		var in struct{}
		if !readChannelJSON(w, r, &in, 256) {
			return
		}
		c, err := s.Store.Channel(r.Context(), cap.Subject, id)
		if err != nil {
			channelError(w, err)
			return
		}
		if !c.Member || !c.CanManage || c.Visibility != "private" {
			channelError(w, errChannelForbidden)
			return
		}
		people, err := resolvePeople(r.Context(), s.channelIdentity(), r.Header.Get("X-Phara-Capability"), []int64{target})
		if err != nil {
			channelError(w, err)
			return
		}
		if _, exists := people[target]; !exists {
			channelError(w, errChannelNotFound)
			return
		}
	}
	if err := s.Store.ChangeMember(r.Context(), cap.Subject, id, target, add); err != nil {
		channelError(w, err)
		return
	}
	if !add && s.Voice != nil {
		s.Voice.Invalidate(target, id, "", 0)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}
func (s Server) people(w http.ResponseWriter, r *http.Request) {
	_, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if !plainText(query, 100, true) {
		channelError(w, errChannelInput)
		return
	}
	identity := s.channelIdentity()
	if identity == nil {
		unavailable(w)
		return
	}
	people, err := identity.People(r.Context(), r.Header.Get("X-Phara-Capability"), query, nil)
	if err != nil {
		channelError(w, err)
		return
	}
	if people == nil {
		people = []Person{}
	}
	response(w, http.StatusOK, map[string]any{"people": people})
}
func (s Server) openDirect(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	target, ok := accountPath(r)
	if !ok || target == cap.Subject {
		channelError(w, errChannelInput)
		return
	}
	var in struct{}
	if !readChannelJSON(w, r, &in, 256) {
		return
	}
	people, err := resolvePeople(r.Context(), s.channelIdentity(), r.Header.Get("X-Phara-Capability"), []int64{target})
	if err != nil {
		channelError(w, err)
		return
	}
	p, exists := people[target]
	if !exists {
		channelError(w, errChannelNotFound)
		return
	}
	c, err := s.Store.Direct(r.Context(), cap.Subject, target)
	if err != nil {
		channelError(w, err)
		return
	}
	c.Peer = &p
	c.Name = p.DisplayName
	if c.Name == "" {
		c.Name = p.Handle
	}
	response(w, http.StatusOK, c)
}
func (s Server) navigation(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	var p Preferences
	var err error
	if r.Method == http.MethodPut {
		var in Preferences
		if !readChannelJSON(w, r, &in, 256*1024) {
			return
		}
		p, err = s.Store.PutNavigation(r.Context(), cap.Subject, in)
	} else {
		p, err = s.Store.Navigation(r.Context(), cap.Subject)
	}
	if err != nil {
		channelError(w, err)
		return
	}
	response(w, http.StatusOK, p)
}
