package messenger

import (
	"net"
	"net/http"
)

// Loopback-only operator health, no account, token, identity or configurable
// URL. Ordinary public readiness stays independent of optional presence.
const ordinaryMembersLocalReadyPath = "/internal/presence-review/local-readyz"

func localPresenceReadyRequest(r *http.Request) bool {
	host, port, e := net.SplitHostPort(r.RemoteAddr)
	return e == nil && host == "127.0.0.1" && port != "" &&
		r.Method == http.MethodGet && r.Host == "127.0.0.1:8080" &&
		r.URL.Path == ordinaryMembersLocalReadyPath && r.URL.RawPath == "" && r.URL.RawQuery == "" &&
		len(r.Header.Values("Forwarded")) == 0 && len(r.Header.Values("X-Forwarded-For")) == 0 &&
		len(r.Header.Values("X-Forwarded-Host")) == 0 && len(r.Header.Values("X-Forwarded-Proto")) == 0
}

func (s Server) ordinaryMembersLocalReadyHTTP(w http.ResponseWriter, r *http.Request) {
	if !localPresenceReadyRequest(r) || s.ordinaryDirectPresence == nil || !s.ordinaryDirectPresence.members {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if !s.ordinaryDirectPresenceReady(r.Context()) || !s.ordinaryMembersPresenceReady(r.Context()) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ready\n"))
}
