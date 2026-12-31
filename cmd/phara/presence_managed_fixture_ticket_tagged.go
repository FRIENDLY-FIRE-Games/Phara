//go:build phara_presence_managed_fixture

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"net/http"
	"phara/internal/auth"
	"phara/internal/platform"
	"time"
)

func presenceManagedFixtureProof(ctx context.Context, state string) error {
	bad := errors.New("fixture capability proof unavailable")
	if !platform.PresenceManagedFixtureApproved("owner") || (state != "enabled" && state != "disabled" && state != "text") {
		return bad
	}
	db, e := pgxpool.New(ctx, "")
	if e != nil {
		return bad
	}
	defer db.Close()
	ticket, e := auth.IssuePresenceManagedFixtureTicket(ctx, db)
	if e != nil {
		return bad
	}
	tr := &http.Transport{Proxy: nil, DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	c := &http.Client{Transport: tr, Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, e := http.NewRequestWithContext(ctx, "GET", "http://messenger:8080/api/messenger/session", nil)
	if e != nil {
		return bad
	}
	r.Header.Set("X-Phara-Capability", ticket)
	resp, e := c.Do(r)
	if e != nil {
		return bad
	}
	defer resp.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if e != nil || len(raw) > 65536 || resp.StatusCode != 200 {
		return bad
	}
	var v struct{ Capabilities []string }
	if json.Unmarshal(raw, &v) != nil {
		return bad
	}
	has := map[string]bool{}
	for _, x := range v.Capabilities {
		if has[x] {
			return bad
		}
		has[x] = true
	}
	enabled := state == "enabled"
	if has["voice-v1"] != (state != "text") || has["voice-social-v1"] || has["presence-direct-review-v1"] != enabled || has["presence-members-review-v1"] != enabled {
		return bad
	}
	fmt.Println("PASS actual current authenticated Voice and scoped Presence capability state")
	return nil
}
