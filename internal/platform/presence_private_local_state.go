package platform

import (
	"context"
	"net/http"
	"time"
)

// Fixed loopback endpoint, no redirects/proxy, credential or arbitrary URL.
// OFF requires actual HTTP404, not generic failure/timeout.
func CheckPresenceLocalState(ctx context.Context, state string) error {
	want := http.StatusNotFound
	if state == "enabled" {
		want = http.StatusOK
	} else if state != "disabled" {
		return errPresenceMetadata
	}
	tr := &http.Transport{Proxy: nil, DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	c := &http.Client{Transport: tr, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:8080/internal/presence-review/local-readyz", nil)
	if e != nil {
		return errPresenceMetadata
	}
	res, e := c.Do(req)
	if e != nil {
		return errPresenceMetadata
	}
	defer res.Body.Close()
	if res.StatusCode != want {
		return errPresenceMetadata
	}
	return nil
}
