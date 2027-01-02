//go:build phara_quiet_pair_fixture

package quietdelivery

import (
	"context"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"time"
)

// Synthetic test-only loopback transport. Exact app:8445 origin, TLS chain and
// SPKI verification remain unchanged; only the dial destination is replaced.
func (c *MentionAudienceSourceClient) BindMentionSourceLoopbackFixture(address string) error {
	if os.Getenv("PHARA_MENTION_SOURCE_LOCAL_PAIR") != "1" || !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(os.Getenv("PHARA_MENTION_SOURCE_LOCAL_NONCE")) || c == nil || c.client == nil {
		return ErrRingReceiverProof
	}
	host, port, e := net.SplitHostPort(address)
	n, parse := strconv.Atoi(port)
	if e != nil || parse != nil || host != "127.0.0.1" || n < 1024 || n > 65535 || port != strconv.Itoa(n) {
		return ErrRingReceiverProof
	}
	tr, ok := c.client.Transport.(*http.Transport)
	if !ok {
		return ErrRingReceiverProof
	}
	dialer := net.Dialer{Timeout: time.Second}
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if network != "tcp" || addr != "app:8445" {
			return nil, ErrRingReceiverProof
		}
		return dialer.DialContext(ctx, "tcp4", address)
	}
	return nil
}
