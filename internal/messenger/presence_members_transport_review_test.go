package messenger

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestMembersPresenceTransportPurposeAndBounds(t *testing.T) {
	sig := bytes.Repeat([]byte{7}, 32)
	mac := bytes.Repeat([]byte{8}, 32)
	for _, tc := range []struct {
		name, header, body string
		status             int
		want               bool
	}{{"members", "X-Phara-Members-Projection-Mac", "{}", 200, true}, {"direct-header", "X-Phara-Projection-Mac", "{}", 200, false}, {"redirect", "X-Phara-Members-Projection-Mac", "{}", 302, false}, {"oversize", "X-Phara-Members-Projection-Mac", strings.Repeat("x", 65537), 200, false}} {
		t.Run(tc.name, func(t *testing.T) {
			p := &directPresenceTransportReview{endpoint: "https://app:8443" + statusDirectPrivatePath, client: &http.Client{Transport: statusDirectRoundTrip(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() != "https://app:8443"+statusMembersPrivatePath || r.Header.Get("X-Phara-Members-Projection-MAC") != base64.RawStdEncoding.EncodeToString(mac) || r.Header.Get("X-Phara-Projection-MAC") != "" || r.Header.Get("Cookie") != "" {
					t.Fatal("wrong purpose request")
				}
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Cache-Control": {"no-store"}, "Content-Type": {"application/json"}, tc.header: {base64.RawStdEncoding.EncodeToString(sig)}}, Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
			})}}
			b, s, e := p.ProjectMembers(context.Background(), "fixture", []byte("{}"), mac)
			if tc.want {
				if e != nil || string(b) != "{}" || !bytes.Equal(s, sig) {
					t.Fatal(e)
				}
			} else if e == nil || len(b) != 0 || len(s) != 0 {
				t.Fatal("invalid group transport accepted")
			}
		})
	}
}
