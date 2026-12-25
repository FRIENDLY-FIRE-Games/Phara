package auth

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// SetServerName sets a public, human-readable instance label before handlers are registered.
// A blank name falls back to the configured origin's hostname, never the incoming Host.
func (s *Service) SetServerName(name string) error {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > 100 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return errors.New("PHARA_SERVER_NAME must be at most 100 characters without control characters")
	}
	s.serverName = name
	return nil
}

func (s *Service) clientInfo(w http.ResponseWriter, _ *http.Request) {
	name := s.serverName
	if name == "" {
		origin, _ := url.Parse(s.origin)
		name = origin.Hostname()
	}
	respond(w, http.StatusOK, struct {
		Product         string   `json:"product"`
		ProtocolVersion int      `json:"protocolVersion"`
		ServerName      string   `json:"serverName"`
		Capabilities    []string `json:"capabilities"`
	}{"phara", 1, name, []string{"native-tabs-v1", "native-prepare-leave-v1", "native-session-v1"}})
}
