//go:build phara_presence_m071_fixture

package messenger

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"phara/internal/auth"
	"phara/internal/platform"
	"phara/internal/presence"
	"slices"
	"strconv"
	"testing"
	"time"
)

type m071IdentityFixture struct{ f *auth.PresenceM071Fixture }

func (i m071IdentityFixture) Check(c context.Context, t string) (bool, error) { return i.f.Check(c, t) }
func (i m071IdentityFixture) People(c context.Context, t, q string, ids []int64) ([]Person, error) {
	if q != "" {
		return nil, presence.ErrProjection
	}
	raw, code := i.f.PeopleJSON(c, t, ids)
	if code != 200 {
		return nil, presence.ErrProjection
	}
	var out struct{ People []Person }
	if json.Unmarshal(raw, &out) != nil {
		return nil, presence.ErrProjection
	}
	return out.People, nil
}
func (i m071IdentityFixture) EmojiAvailable(context.Context, string) (bool, error) {
	return false, presence.ErrProjection
}
func RunPresenceM071TransportFixture(t *testing.T, ctx context.Context, store Store, f *auth.PresenceM071Fixture) {
	t.Helper()
	var db string
	if os.Getenv("PHARA_PRESENCE_M071_FIXTURE") != "1" || os.Getenv("PHARA_LOCAL_SYNTHETIC") != "1" || store.DB.QueryRow(ctx, "SELECT current_database()").Scan(&db) != nil || db != "phara_presence_messenger_fixture" {
		t.Fatal("wrong disposable Messenger fixture")
	}
	server := Server{Store: store, Tickets: f.Verifier, Identity: m071IdentityFixture{f}}
	direct, e := store.Direct(ctx, f.Viewer, f.Target)
	if e != nil {
		t.Fatal(e)
	}
	group, e := store.CreateChannel(ctx, f.Viewer, channelInput{Kind: "text", Visibility: "private", Name: "Fixture only"})
	if e != nil {
		t.Fatal(e)
	}
	for _, id := range []int64{f.Target, f.Unknown} {
		if e = store.ChangeMember(ctx, f.Viewer, group.ID, id, true); e != nil {
			t.Fatal(e)
		}
	}
	req := func(path, ticket string, actor int64) *http.Request {
		r := httptest.NewRequest("GET", "http://127.0.0.1:8081"+path, nil).WithContext(ctx)
		r.Header.Set("X-Phara-Capability", ticket)
		r.Header.Set("X-Phara-Account", strconv.FormatInt(actor, 10))
		return r
	}
	call := func(h http.Handler, path, ticket string, actor int64, want int) []byte {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req(path, ticket, actor))
		if w.Code != want {
			t.Fatalf("actual projection %d want %d", w.Code, want)
		}
		return w.Body.Bytes()
	}
	dp := "/api/messenger/v1/channels/" + direct.ID + "/presence-review"
	gp := "/api/messenger/v1/channels/" + group.ID + "/members-presence-review"
	call(server.Handler(), dp, f.ViewerTicket, f.Viewer, 404)
	call(server.Handler(), gp, f.ViewerTicket, f.Viewer, 404)
	config := OrdinaryDirectPresenceConfig{OwnerOrigin: "https://app:8443", Scope: store.Scope, Incarnation: f.Incarnation, TLS: f.TLS, Keys: f.Keys, Members: true}
	bad := config
	bad.TLS.OwnerSPKI[0] ^= 1
	foreign := server
	if e = foreign.ConfigureOrdinaryDirectPresence(ctx, "1", bad); e == nil {
		t.Fatal("foreign owner pin accepted")
	}
	call(foreign.Handler(), gp, f.ViewerTicket, f.Viewer, 404)
	if e = server.ConfigureOrdinaryDirectPresence(ctx, "1", config); e != nil {
		t.Fatal("actual mTLS positive readiness", e)
	}
	defer server.ConfigureOrdinaryDirectPresence(context.Background(), "0", OrdinaryDirectPresenceConfig{})
	h := server.Handler()
	var session struct{ Capabilities []string }
	if json.Unmarshal(call(h, "/api/messenger/v1/session", f.ViewerTicket, f.Viewer, 200), &session) != nil || !slices.Contains(session.Capabilities, ordinaryDirectReadCapability) || !slices.Contains(session.Capabilities, ordinaryMembersReadCapability) {
		t.Fatal("actual consumer readiness missing")
	}
	var own struct {
		PresenceReview struct{ Self, Direct, Members bool }
	}
	if json.Unmarshal(f.Self(t, ctx, f.Viewer, "GET", "/api/auth/session", "", 200), &own) != nil || !own.PresenceReview.Self || !own.PresenceReview.Direct || !own.PresenceReview.Members {
		t.Fatal("actual owner readiness missing")
	}
	// A real authorized target with no confirmed observation is unknown, not offline.
	call(h, dp, f.ViewerTicket, f.Viewer, 404)
	const root = "/api/auth/personal/presence-review"
	var conn struct{ Handle string }
	if json.Unmarshal(f.Self(t, ctx, f.Target, "POST", root+"/connect", "{}", 200), &conn) != nil || len(conn.Handle) != 43 {
		t.Fatal("real bound connection")
	}
	f.Self(t, ctx, f.Target, "POST", root+"/heartbeat", fmt.Sprintf(`{"handle":%q,"sequence":1,"activity":true}`, conn.Handle), 200)
	directStatus := func(want presence.BaseStatus, seen bool) {
		t.Helper()
		var v directPresenceReviewEnvelope
		raw := call(h, dp, f.ViewerTicket, f.Viewer, 200)
		if json.Unmarshal(raw, &v) != nil || v.Peer != f.Target || v.Viewer != f.Viewer || v.Scope != store.Scope || v.Channel != direct.ID || v.Projection.Status != want || (v.Projection.LastConfirmedOnline != nil) != seen {
			t.Fatal("actual DM projection")
		}
	}
	groupStatus := func(want presence.BaseStatus) {
		t.Helper()
		var v membersPresenceReviewEnvelope
		raw := call(h, gp, f.ViewerTicket, f.Viewer, 200)
		if json.Unmarshal(raw, &v) != nil || v.Viewer != f.Viewer || v.Scope != store.Scope || v.Channel != group.ID || v.ExpiresAtMs <= time.Now().UnixMilli() || bytes.Contains(raw, []byte("lastConfirmedOnline")) || bytes.Contains(raw, []byte("membership")) {
			t.Fatal("group metadata/privacy")
		}
		found, unknown := false, false
		for _, x := range v.Entries {
			if x.AccountID == f.Target {
				found = x.Status == want
			}
			if x.AccountID == f.Unknown {
				unknown = x.Status == ""
			}
			if x.AccountID == f.Outsider {
				t.Fatal("foreign account projected")
			}
		}
		if !found || !unknown {
			t.Fatal("actual member state/unknown")
		}
	}
	directStatus(presence.Online, false)
	groupStatus(presence.Online)
	f.ExpireTargetLease(t, ctx)
	directStatus(presence.Offline, true)
	groupStatus(presence.Offline)
	if json.Unmarshal(f.Self(t, ctx, f.Target, "POST", root+"/connect", "{}", 200), &conn) != nil || len(conn.Handle) != 43 {
		t.Fatal("actual reconnect after expiry")
	}
	f.Self(t, ctx, f.Target, "POST", root+"/close", fmt.Sprintf(`{"handle":%q}`, conn.Handle), 204)
	directStatus(presence.Offline, true)
	groupStatus(presence.Offline)
	call(h, gp, f.OutsiderTicket, f.Outsider, 404)
	// A signed group request for a foreign scope cannot become a private owner result.
	cap, e := f.Verifier.Verify(f.ViewerTicket, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	a, e := store.membersPresenceReviewAudience(ctx, f.Viewer, group.ID)
	if e != nil {
		t.Fatal(e)
	}
	foreignCap := cap
	foreignCap.ServerScope = platform.RandomID()
	_, foreignBody, foreignMAC, e := presence.SignMembersPresenceRequest(f.Keys, time.Now(), foreignCap, f.ViewerTicket, f.Incarnation, a)
	if e != nil {
		t.Fatal(e)
	}
	if raw, mac, e := server.ordinaryDirectPresence.transport.ProjectMembers(ctx, f.ViewerTicket, foreignBody, foreignMAC); e == nil || len(raw) != 0 || len(mac) != 0 {
		t.Fatal("foreign scope approved")
	}
	// Same actual viewer but leave/rejoin ABA between genuine owner TLS response
	// and final membership decision is denied, even with same account list.
	p, e := server.prepareMembersPresenceReview(httptest.NewRecorder(), req(gp, f.ViewerTicket, f.Viewer), f.Keys, f.Incarnation, group.ID)
	if e != nil {
		t.Fatal(e)
	}
	b, m, e := server.ordinaryDirectPresence.transport.ProjectMembers(ctx, f.ViewerTicket, p.body, p.mac)
	if e != nil {
		t.Fatal(e)
	}
	if raw, sig, e := server.ordinaryDirectPresence.transport.ProjectMembers(ctx, f.ViewerTicket, p.body, p.mac); e == nil || len(raw) != 0 || len(sig) != 0 {
		t.Fatal("actual owner replay accepted")
	}
	if e = store.ChangeMember(ctx, f.Viewer, group.ID, f.Target, false); e != nil {
		t.Fatal(e)
	}
	if e = store.ChangeMember(ctx, f.Viewer, group.ID, f.Target, true); e != nil {
		t.Fatal(e)
	}
	if r, e := server.finishMembersPresenceReview(httptest.NewRecorder(), req(gp, f.ViewerTicket, f.Viewer), f.Keys, p, b, m); e == nil || len(r) != 0 {
		t.Fatal("membership ABA accepted")
	}
	p, e = server.prepareMembersPresenceReview(httptest.NewRecorder(), req(gp, f.ViewerTicket, f.Viewer), f.Keys, f.Incarnation, group.ID)
	if e != nil {
		t.Fatal(e)
	}
	b, m, e = server.ordinaryDirectPresence.transport.ProjectMembers(ctx, f.ViewerTicket, p.body, p.mac)
	if e != nil {
		t.Fatal(e)
	}
	time.Sleep(presence.DirectProjectionTTL + 50*time.Millisecond)
	if r, e := server.finishMembersPresenceReview(httptest.NewRecorder(), req(gp, f.ViewerTicket, f.Viewer), f.Keys, p, b, m); e == nil || len(r) != 0 {
		t.Fatal("expired projection accepted")
	}
	// Overflow is rejected locally before an owner request, and not truncated.
	if _, e = store.DB.Exec(ctx, `INSERT INTO messenger_channel_members(channel_id,account_id,role) SELECT $1::uuid,generate_series(100000,100128),'member'`, group.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = store.DB.Exec(ctx, `UPDATE messenger_channels SET version=version+1 WHERE id=$1::uuid`, group.ID); e != nil {
		t.Fatal(e)
	}
	call(h, gp, f.ViewerTicket, f.Viewer, 404)
	f.RevokeViewer(t, ctx)
	call(h, dp, f.ViewerTicket, f.Viewer, 401)
	call(h, gp, f.ViewerTicket, f.Viewer, 401)
	t.Log("actual M071/M009 owner and private mTLS positive readiness, current DM last-seen and scoped group without per-user timestamps; unknown, pin, membership ABA, expiry, overflow and viewer revoke denied")
}
