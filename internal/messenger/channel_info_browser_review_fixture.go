//go:build channelpreferencesreview

package messenger

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
)

// Explicitly isolated current fixed normal Messenger11 browser fixture.
// Both OFF and ON use the ordinary Server.Handler and trusted startup path.
// The only interception is delaying the exact HTTP response after execution.
type ChannelInfoBrowserReview struct {
	Room, Direct Channel
	Handler      http.Handler
	enabled      atomic.Bool
	mu           sync.Mutex
	release      chan struct{}
	armed, held  bool
}

func NewChannelInfoBrowserReview(ctx context.Context, s Server, serviceKey []byte, owner, peer int64) (*ChannelInfoBrowserReview, error) {
	nonce := os.Getenv("PHARA_FIXED_MESSENGER_FIXTURE_NONCE")
	routes, e := os.ReadFile("/proc/net/route")
	if os.Getenv("PHARA_CHANNEL_INFO_BROWSER_FIXTURE") != "1" || e != nil || len(strings.Split(strings.TrimSpace(string(routes)), "\n")) != 1 || !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(nonce) || len(serviceKey) != 32 {
		return nil, errors.New("explicit isolated fixed browser review required")
	}
	var ok bool
	e = s.Store.DB.QueryRow(ctx, `SELECT current_database()='messenger' AND current_schema()='public' AND current_user='phara_messenger' AND current_user=session_user AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba='phara_messenger_bootstrap'::regrole AND shobj_description(oid,'pg_database')=$1) AND (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations)=ARRAY(SELECT generate_series(1,12)) AND NOT EXISTS(SELECT 1 FROM public.messenger_channels) AND NOT EXISTS(SELECT 1 FROM public.messenger_messages) AND NOT EXISTS(SELECT 1 FROM public.messenger_channel_personal_preferences) AND NOT EXISTS(SELECT 1 FROM public.messenger_channel_info_metadata)`, "phara-fixed-messenger-fixture:"+nonce+":channel_info_browser").Scan(&ok)
	if e != nil || !ok {
		return nil, errors.New("wrong fixed Messenger browser fixture")
	}
	room, e := s.Store.CreateChannel(ctx, owner, channelInput{Kind: "text", Visibility: "private", Name: "Synthetic channel info", Description: "Synthetic actual purpose"})
	if e != nil {
		return nil, e
	}
	if e = s.Store.ChangeMember(ctx, owner, room.ID, peer, true); e != nil {
		return nil, e
	}
	room, e = s.Store.Channel(ctx, owner, room.ID)
	if e != nil {
		return nil, e
	}
	direct, e := s.Store.Direct(ctx, owner, peer)
	if e != nil {
		return nil, e
	}
	v := &ChannelInfoBrowserReview{Room: room, Direct: direct}
	normal := s.Handler()
	on := s
	if e = on.ConfigureOrdinaryChannelInfo(ctx, serviceKey, "true"); e != nil {
		return nil, e
	}
	enabled := on.Handler()
	copyResponse := func(w http.ResponseWriter, r *httptest.ResponseRecorder) {
		for k, vs := range r.Header() {
			for _, x := range vs {
				w.Header().Add(k, x)
			}
		}
		w.WriteHeader(r.Code)
		_, _ = w.Write(r.Body.Bytes())
	}
	v.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !v.enabled.Load() {
			normal.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/messenger/v1/channels/") && (strings.HasSuffix(r.URL.Path, "/personal-preferences") || strings.HasSuffix(r.URL.Path, "/info-metadata")) {
			var wait chan struct{}
			v.mu.Lock()
			if v.armed && r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/info-metadata") {
				v.armed = false
				wait = v.release
			}
			v.mu.Unlock()
			if wait == nil {
				enabled.ServeHTTP(w, r)
				return
			}
			rec := httptest.NewRecorder()
			enabled.ServeHTTP(rec, r)
			v.mu.Lock()
			v.held = true
			v.mu.Unlock()
			select {
			case <-wait:
				copyResponse(w, rec)
			case <-r.Context().Done():
			case <-ctx.Done():
			}
			return
		}
		enabled.ServeHTTP(w, r)
	})
	return v, nil
}
func (v *ChannelInfoBrowserReview) Enable() { v.enabled.Store(true) }
func (v *ChannelInfoBrowserReview) Hold() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.release != nil {
		return false
	}
	v.release = make(chan struct{})
	v.armed = true
	v.held = false
	return true
}
func (v *ChannelInfoBrowserReview) Held() bool { v.mu.Lock(); defer v.mu.Unlock(); return v.held }
func (v *ChannelInfoBrowserReview) Release() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.held || v.release == nil {
		return false
	}
	close(v.release)
	v.release = nil
	v.held = false
	return true
}
