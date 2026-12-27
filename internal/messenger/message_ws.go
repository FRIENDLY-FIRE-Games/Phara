package messenger

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
	"phara/internal/platform"
)

const (
	wsRenew      = 4001
	wsRevoked    = 4003
	wsMembership = 4004
	wsResync     = 4009
)

type wsCommand struct {
	Type      string `json:"type"`
	Version   int    `json:"version,omitempty"`
	ChannelID string `json:"channelId,omitempty"`
	AccountID int64  `json:"accountId,omitempty"`
	After     int64  `json:"after,omitempty"`
	Cursor    int64  `json:"cursor,omitempty"`
}
type wsBatch struct {
	Type      string         `json:"type"`
	ChannelID string         `json:"channelId"`
	Cursor    int64          `json:"cursor"`
	More      bool           `json:"more"`
	Events    []MessageEvent `json:"events"`
}
type ackBoundary struct {
	cursor int64
	count  int
}

func readSocketCommand(conn *websocket.Conn) (wsCommand, error) {
	var cmd wsCommand
	messageType, data, err := conn.ReadMessage()
	if err != nil {
		return cmd, err
	}
	if messageType != websocket.TextMessage || !platform.DecodeStrictJSON(data, &cmd) {
		return cmd, ErrMessageBody
	}
	return cmd, nil
}
func writeSocket(conn *websocket.Conn, value any) error {
	if err := conn.SetWriteDeadline(time.Now().Add(3 * time.Second)); err != nil {
		return err
	}
	return conn.WriteJSON(value)
}
func closeSocket(conn *websocket.Conn, code int, message string) {
	_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, message), time.Now().Add(time.Second))
}
func (s Server) socketAuth(ctx context.Context, ticket string, cap platform.Capability) (int, error) {
	if cap.ExpiresAt <= s.now().Unix() {
		return wsRenew, errIdentityDenied
	}
	revoked, err := s.Store.Revoked(ctx, cap)
	if err != nil {
		return websocket.CloseTryAgainLater, err
	}
	if revoked {
		return wsRevoked, errIdentityDenied
	}
	if s.Identity == nil {
		return websocket.CloseTryAgainLater, errors.New("identity facade unavailable")
	}
	allowed, err := s.Identity.Check(ctx, ticket)
	if err != nil {
		return websocket.CloseTryAgainLater, err
	}
	if !allowed {
		return wsRevoked, errIdentityDenied
	}
	if cap.ExpiresAt <= s.now().Unix() {
		return wsRenew, errIdentityDenied
	}
	return 0, nil
}
func socketError(err error) int {
	switch {
	case errors.Is(err, errChannelNotFound):
		return wsMembership
	case errors.Is(err, errIdentityDenied):
		return wsRevoked
	case errors.Is(err, ErrMessageCursor):
		return wsResync
	default:
		return websocket.CloseTryAgainLater
	}
}
func (s Server) messageSocket(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.authorize(w, r)
	if !ok {
		return
	}
	if s.PublicOrigin == "" || r.Header.Get("Origin") != s.PublicOrigin {
		response(w, http.StatusForbidden, map[string]string{"error": "origin"})
		return
	}
	sub, ok := s.Hub.reserveSocket(cap.Subject)
	if !ok {
		w.Header().Set("Retry-After", "5")
		response(w, http.StatusTooManyRequests, map[string]string{"error": "connection-limit"})
		return
	}
	defer s.Hub.Unsubscribe(sub)
	upgrader := websocket.Upgrader{HandshakeTimeout: 5 * time.Second, ReadBufferSize: 2048, WriteBufferSize: 4096, EnableCompression: false, CheckOrigin: func(req *http.Request) bool { return req.Header.Get("Origin") == s.PublicOrigin }}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(4096)
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	subscribe, err := readSocketCommand(conn)
	if err != nil || subscribe.Type != "subscribe" || subscribe.Version != 1 || subscribe.AccountID != cap.Subject || !platform.ValidID(subscribe.ChannelID) || subscribe.After < 0 || subscribe.After > maxSafeSequence || subscribe.Cursor != 0 {
		closeSocket(conn, websocket.ClosePolicyViolation, "subscribe")
		return
	}
	channel, ticket := subscribe.ChannelID, r.Header.Get("X-Phara-Capability")
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	if code, err := s.socketAuth(ctx, ticket, cap); err != nil {
		closeSocket(conn, code, "session")
		return
	}
	first, err := s.Store.MessageReplay(ctx, cap.Subject, channel, subscribe.After, messagePageMax, 0)
	if err != nil {
		closeSocket(conn, socketError(err), "channel")
		return
	}
	if !s.Hub.attachSocket(sub, channel) {
		closeSocket(conn, websocket.CloseTryAgainLater, "connection limit")
		return
	}
	memberID := first.MembershipID
	_ = conn.SetReadDeadline(time.Now().Add(35 * time.Second))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(35 * time.Second)) })
	commands := make(chan wsCommand, 8)
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for {
			cmd, err := readSocketCommand(conn)
			if err != nil {
				return
			}
			select {
			case commands <- cmd:
			case <-ctx.Done():
				return
			default:
				return
			}
		}
	}()
	cursor, lastAck := subscribe.After, subscribe.After
	boundaries := make([]ackBoundary, 0, 8)
	inflight := 0
	presence := -1
	contextRevision := int64(-1)
	var pendingSince time.Time
	sendPage := func(page EventPage, initial bool) error {
		if err := s.decorateEvents(ctx, cap, channel, &page); err != nil {
			return err
		}
		if initial || len(page.Events) > 0 || page.Cursor != cursor {
			if len(boundaries) >= 16 || inflight+len(page.Events) > 300 {
				return ErrMessageCursor
			}
			if err := writeSocket(conn, wsBatch{Type: "events", ChannelID: channel, Cursor: page.Cursor, More: page.More, Events: page.Events}); err != nil {
				return err
			}
			if page.Cursor > cursor {
				if len(boundaries) == 0 {
					pendingSince = s.now()
				}
				boundaries = append(boundaries, ackBoundary{cursor: page.Cursor, count: len(page.Events)})
				inflight += len(page.Events)
			}
			cursor = page.Cursor
		}
		nextPresence := s.Hub.Presence(channel)
		if nextPresence != presence {
			if err := writeSocket(conn, map[string]any{"type": "presence", "channelId": channel, "count": nextPresence}); err != nil {
				return err
			}
			presence = nextPresence
		}
		revision, err := s.Store.ContextRevision(ctx, cap.Subject)
		if err != nil {
			return err
		}
		if revision != contextRevision {
			if err := writeSocket(conn, map[string]any{"type": "context.changed", "channelId": channel, "revision": revision}); err != nil {
				return err
			}
			contextRevision = revision
		}
		if page.More {
			wakeSubscription(sub)
		}
		return nil
	}
	if err = sendPage(first, true); err != nil {
		return
	}
	// Subscribe after a read snapshot, then immediately replay again. This
	// closes the snapshot/subscribe race even if NOTIFY was lost or coalesced.
	wakeSubscription(sub)
	poll := time.NewTicker(2 * time.Second)
	defer poll.Stop()
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	expiry := time.NewTimer(max(time.Until(time.Unix(cap.ExpiresAt, 0)), time.Millisecond))
	defer expiry.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-readDone:
			return
		case <-expiry.C:
			closeSocket(conn, wsRenew, "renew")
			return
		case <-ping.C:
			if err = conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(2*time.Second)); err != nil {
				return
			}
		case cmd := <-commands:
			if cmd.Type != "ack" || cmd.Version != 1 || cmd.ChannelID != channel || cmd.AccountID != cap.Subject || cmd.After != 0 || cmd.Cursor > cursor || cmd.Cursor < 0 {
				closeSocket(conn, websocket.ClosePolicyViolation, "ack")
				return
			}
			if cmd.Cursor <= lastAck {
				continue
			}
			at := -1
			for i, boundary := range boundaries {
				if boundary.cursor == cmd.Cursor {
					at = i
					break
				}
			}
			if at < 0 {
				closeSocket(conn, websocket.ClosePolicyViolation, "ack cursor")
				return
			}
			if code, err := s.socketAuth(ctx, ticket, cap); err != nil {
				closeSocket(conn, code, "session")
				return
			}
			if err = s.Store.AckMessageStream(ctx, cap.Subject, channel, memberID, cmd.Cursor); err != nil {
				closeSocket(conn, socketError(err), "ack")
				return
			}
			for _, boundary := range boundaries[:at+1] {
				inflight -= boundary.count
			}
			boundaries = append(boundaries[:0], boundaries[at+1:]...)
			lastAck = cmd.Cursor
			if len(boundaries) == 0 {
				pendingSince = time.Time{}
			} else {
				pendingSince = s.now()
			}
			wakeSubscription(sub)
		case <-poll.C:
			wakeSubscription(sub)
		case <-sub.wake:
			// A fast client may still be processing the last page. Pause
			// replay rather than dropping it; only close after a bounded
			// ACK stall, never buffer an unbounded payload backlog.
			if len(boundaries) >= 12 || inflight > 200 {
				if !pendingSince.IsZero() && s.now().Sub(pendingSince) > 10*time.Second {
					closeSocket(conn, websocket.CloseTryAgainLater, "slow consumer")
					return
				}
				if code, err := s.socketAuth(ctx, ticket, cap); err != nil {
					closeSocket(conn, code, "session")
					return
				}
				if _, err := s.Store.MessageReplay(ctx, cap.Subject, channel, cursor, 1, memberID); err != nil {
					closeSocket(conn, socketError(err), "channel")
					return
				}
				continue
			}
			if code, err := s.socketAuth(ctx, ticket, cap); err != nil {
				closeSocket(conn, code, "session")
				return
			}
			// Every delivery is a current membership-authorized DB replay. No
			// payload cached in the hub can survive a revocation or rejoin.
			page, err := s.Store.MessageReplay(ctx, cap.Subject, channel, cursor, messagePageMax, memberID)
			if err != nil {
				closeSocket(conn, socketError(err), "channel")
				return
			}
			if err = sendPage(page, false); err != nil {
				if errors.Is(err, ErrMessageCursor) {
					closeSocket(conn, websocket.CloseTryAgainLater, "slow consumer")
				}
				return
			}
		}
	}
}
