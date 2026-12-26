package platform

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The first architecture runs on a private Compose network. Only these
// fixed service DNS aliases (and loopback test fixtures) are destinations.
// No user/configured integration URL or redirect is accepted.
func InternalEndpoint(origin, service, path string) (string, error) {
	parsed, err := url.Parse(origin)
	if err != nil || parsed == nil || parsed.User != nil || parsed.Fragment != "" || parsed.RawQuery != "" || parsed.ForceQuery || (parsed.Path != "" && parsed.Path != "/") || parsed.RawPath != "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.Port() == "" || !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#") {
		return "", errors.New("invalid internal service origin")
	}
	port, portErr := strconv.Atoi(parsed.Port())
	if portErr != nil || port < 1 || port > 65535 {
		return "", errors.New("invalid internal service port")
	}
	paths := map[string]map[string]bool{"messenger": {"/internal/webhooks/v1/events": true, "/readyz": true}, "platform": {"/internal/platform/introspect": true, "/internal/platform/people": true, "/readyz": true}, "app": {"/readyz": true}}
	if !paths[service][path] && !(service == "platform" && validSnapshotPath(path)) {
		return "", errors.New("unknown internal service path")
	}
	host := parsed.Hostname()
	if service != "messenger" && service != "platform" && service != "app" {
		return "", errors.New("unknown internal service")
	}
	if host != service && !(net.ParseIP(host) != nil && net.ParseIP(host).IsLoopback()) {
		return "", errors.New("internal service origin not allowed")
	}
	parsed.Path = path
	return parsed.String(), nil
}
func InternalClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{
		Proxy: nil, DialContext: (&net.Dialer{Timeout: 2 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns: 8, MaxIdleConnsPerHost: 4, IdleConnTimeout: 30 * time.Second, ResponseHeaderTimeout: timeout,
	}}
}

// Only canonical stable identity identifiers are accepted in snapshot paths.
func SnapshotPath(aggregate string) (string, error) {
	kind, id, ok := strings.Cut(aggregate, ":")
	if !ok {
		return "", ErrEvent
	}
	path := "/internal/platform/snapshot/" + kind + "/" + id
	if !validSnapshotPath(path) {
		return "", ErrEvent
	}
	return path, nil
}
func validSnapshotPath(path string) bool {
	const prefix = "/internal/platform/snapshot/"
	if !strings.HasPrefix(path, prefix) {
		return false
	}
	kind, id, ok := strings.Cut(strings.TrimPrefix(path, prefix), "/")
	if !ok {
		return false
	}
	switch kind {
	case "account", "team":
		number, err := strconv.ParseInt(id, 10, 64)
		return err == nil && number > 0 && strconv.FormatInt(number, 10) == id
	case "emoji":
		return len(id) == 22 && ValidKeyID(id)
	default:
		return false
	}
}

// Browser origin for the independent service, with the same HTTPS/loopback
// boundary as the existing auth backend. No path, query, userinfo, fragment.
func PublicOrigin(raw string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed == nil || parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" || parsed.RawQuery != "" || parsed.ForceQuery || (parsed.Path != "" && parsed.Path != "/") || parsed.RawPath != "" {
		return "", errors.New("invalid public origin")
	}
	host := strings.ToLower(parsed.Hostname())
	if parsed.Scheme != "https" && (parsed.Scheme != "http" || host != "localhost" && !(net.ParseIP(host) != nil && net.ParseIP(host).IsLoopback())) {
		return "", errors.New("public origin requires HTTPS")
	}
	port := parsed.Port()
	if port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 {
			return "", errors.New("invalid public origin port")
		}
	}
	if port != "" && !(parsed.Scheme == "http" && port == "80" || parsed.Scheme == "https" && port == "443") {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return parsed.Scheme + "://" + host, nil
}
