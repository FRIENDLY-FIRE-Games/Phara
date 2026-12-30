package messenger

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"phara/internal/platform"
	"strings"
	"testing"
)

type statusDirectRoundTrip func(*http.Request) (*http.Response, error)

func (f statusDirectRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestDirectPresenceTransportReviewStrict(t *testing.T) {
	for _, origin := range []string{"http://app:8443", "https://127.0.0.1:8443", "https://app:8443/other", "https://app:8443?x=1", "https://app:8443"} {
		if p, e := newDirectPresenceTransportReview(origin, platform.PrivateMTLSConfigReview{}); e == nil || p != nil {
			t.Fatal("unapproved origin/key", origin)
		}
	}
	sig := bytes.Repeat([]byte{255}, 32)
	requestMAC := bytes.Repeat([]byte{254}, 32)
	for _, test := range []struct {
		name, mac, cache, body string
		status                 int
		want                   bool
	}{
		{"exact", base64.RawStdEncoding.EncodeToString(sig), "no-store", "{}", 200, true},
		{"wrong alphabet", base64.RawURLEncoding.EncodeToString(sig), "no-store", "{}", 200, false},
		{"cache allowed", base64.RawStdEncoding.EncodeToString(sig), "public", "{}", 200, false},
		{"redirect", base64.RawStdEncoding.EncodeToString(sig), "no-store", "{}", 302, false},
		{"large", base64.RawStdEncoding.EncodeToString(sig), "no-store", strings.Repeat("x", 2049), 200, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := &directPresenceTransportReview{endpoint: "https://app:8443" + statusDirectPrivatePath, client: &http.Client{Transport: statusDirectRoundTrip(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() != "https://app:8443"+statusDirectPrivatePath || r.Method != "POST" || r.Header.Get("X-Phara-Capability") != "synthetic-ticket" || r.Header.Get("X-Phara-Projection-MAC") != base64.RawStdEncoding.EncodeToString(requestMAC) || r.Header.Get("Cookie") != "" {
					t.Fatal("private direct request mismatch")
				}
				return &http.Response{StatusCode: test.status, Header: http.Header{"Cache-Control": []string{test.cache}, "Content-Type": []string{"application/json"}, "X-Phara-Projection-Mac": []string{test.mac}}, Body: io.NopCloser(strings.NewReader(test.body)), Request: r}, nil
			}), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
			b, m, e := p.Project(context.Background(), "synthetic-ticket", []byte("{}"), requestMAC)
			if test.want {
				if e != nil || string(b) != "{}" || !bytes.Equal(m, sig) {
					t.Fatal("exact response denied", e)
				}
			} else if e == nil || len(b) != 0 || len(m) != 0 {
				t.Fatal("invalid transport response accepted")
			}
		})
	}
}
