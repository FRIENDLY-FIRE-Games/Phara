package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/messenger"
)

// Runs in the B integration harness using the actual two restricted database
// roles, live signed platform tickets and HTTP servers. Never production data.
func testMessengerChannels(t *testing.T, ctx context.Context, identityDB, messengerDB *pgxpool.Pool, store messenger.Store, platformURL, messengerURL string, gateway []byte, adminAccount int64, adminHeader http.Header, request func(string, string, http.Header, []byte) (int, http.Header, []byte)) {
	t.Helper()
	const prefix = "/api/messenger/v1"
	const origin = "http://127.0.0.1:8080"
	var versions string
	if err := messengerDB.QueryRow(ctx, `SELECT string_agg(version::text,',' ORDER BY version) FROM messenger_schema_migrations`).Scan(&versions); err != nil || versions != "1,2,3,4,5,6,7,8,9,10,11,12,13" {
		t.Fatalf("M002 migration missing: %s %v", versions, err)
	}
	makeAccount := func(name string, activated bool, seed byte) (int64, http.Header) {
		t.Helper()
		var id int64
		var err error
		if activated {
			err = identityDB.QueryRow(ctx, `INSERT INTO phara_accounts(email,totp_secret,activated_at) VALUES($1,$2,clock_timestamp()) RETURNING id`, name+"@messenger-fixture.invalid", []byte{1}).Scan(&id)
		} else {
			err = identityDB.QueryRow(ctx, `INSERT INTO phara_accounts(email,totp_secret) VALUES($1,$2) RETURNING id`, name+"@messenger-fixture.invalid", []byte{1}).Scan(&id)
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err = identityDB.Exec(ctx, `UPDATE phara_account_profiles SET display_name=$2 WHERE account_id=$1`, id, name); err != nil {
			t.Fatal(err)
		}
		if !activated {
			return id, nil
		}
		token := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{seed}, 32))
		hash := sha256.Sum256([]byte(token))
		if _, err = identityDB.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,clock_timestamp()+interval '1 hour',true)`, hash[:], id); err != nil {
			t.Fatal(err)
		}
		headers := make(http.Header)
		headers.Set("Cookie", "phara_session="+token)
		headers.Set("X-Phara-Gateway-Key", base64.StdEncoding.EncodeToString(gateway))
		headers.Set("X-Phara-Account", fmt.Sprint(id))
		code, h, _ := request("GET", platformURL+"/internal/platform/ticket", headers, nil)
		if code != 204 {
			t.Fatalf("fixture ticket for %s: %d", name, code)
		}
		out := make(http.Header)
		out.Set("X-Phara-Capability", h.Get("X-Phara-Capability"))
		out.Set("X-Phara-Account", fmt.Sprint(id))
		out.Set("Origin", origin)
		out.Set("Content-Type", "application/json")
		return id, out
	}
	owner, ownerH := makeAccount("Channel Owner", true, 31)
	member, memberH := makeAccount("Channel Member", true, 32)
	_, thirdH := makeAccount("Channel Third", true, 33)
	disabled, _ := makeAccount("Channel Disabled", false, 34)
	adminH := adminHeader.Clone()
	adminH.Set("X-Phara-Account", fmt.Sprint(adminAccount))
	adminH.Set("Origin", origin)
	adminH.Set("Content-Type", "application/json")
	call := func(method, path string, h http.Header, input any, want int) []byte {
		t.Helper()
		var body []byte
		if input != nil {
			body, _ = json.Marshal(input)
		}
		code, headers, raw := request(method, messengerURL+prefix+path, h.Clone(), body)
		if code != want {
			t.Fatalf("%s %s: got %d expected %d response=%s", method, path, code, want, string(raw))
		}
		if headers.Get("Cache-Control") != "no-store" {
			t.Fatalf("private response cacheable: %s", path)
		}
		return raw
	}
	parse := func(raw []byte, into any) {
		t.Helper()
		if err := json.Unmarshal(raw, into); err != nil {
			t.Fatal(err)
		}
	}
	create := func(h http.Header, kind, vis, name string) messenger.Channel {
		t.Helper()
		var c messenger.Channel
		parse(call("POST", "/channels", h, map[string]string{"kind": kind, "visibility": vis, "name": name, "emoji": "🍉", "description": "Fixture description"}, 201), &c)
		if c.ID == "" || !c.Member || !c.CanManage || c.Version != 1 {
			t.Fatal("wrong creator membership", c)
		}
		return c
	}
	empty := map[string]any{}
	public := create(ownerH, "text", "public", "Public fixture")
	private := create(ownerH, "voice", "private", "Hidden fixture")
	if raw := call("GET", "/channels?directory=public&q=fixture", thirdH, nil, 200); !bytes.Contains(raw, []byte(public.ID)) || bytes.Contains(raw, []byte(private.ID)) || bytes.Contains(raw, []byte("Hidden fixture")) {
		t.Fatal("public directory leaked private channel")
	}
	for _, h := range []http.Header{memberH, adminH, thirdH} {
		call("GET", "/channels/"+private.ID+"/members", h, nil, 404)
		call("POST", "/channels/"+private.ID+"/join", h, empty, 404)
	}
	call("GET", "/channels/"+public.ID+"/members", memberH, nil, 404)
	call("PUT", fmt.Sprintf("/channels/%s/members/%d", public.ID, member), ownerH, empty, 403)
	var joined, again messenger.Channel
	parse(call("POST", "/channels/"+public.ID+"/join", memberH, empty, 200), &joined)
	parse(call("POST", "/channels/"+public.ID+"/join", memberH, empty, 200), &again)
	if joined.Version != again.Version || !joined.Member || joined.CanManage {
		t.Fatal("join retry changed membership")
	}
	call("PUT", fmt.Sprintf("/channels/%s/members/%d", private.ID, disabled), ownerH, empty, 404)
	invite := fmt.Sprintf("/channels/%s/members/%d", private.ID, member)
	call("PUT", invite, ownerH, empty, 204)
	call("PUT", invite, ownerH, empty, 204)
	if raw := call("GET", "/channels/"+private.ID+"/members", memberH, nil, 200); !bytes.Contains(raw, []byte("Channel Owner")) || bytes.Contains(raw, []byte("@messenger-fixture.invalid")) {
		t.Fatal("member list wrong/private data leak")
	}
	call("PUT", fmt.Sprintf("/channels/%s/members/%d", private.ID, owner), memberH, empty, 403)
	call("GET", "/channels/"+private.ID+"/members", adminH, nil, 404)
	var cp messenger.Preferences
	parse(call("GET", "/navigation/preferences", memberH, nil, 200), &cp)
	if len(cp.Categories) != 2 || len(cp.Categories[0].ChannelIDs) != 1 || len(cp.Categories[1].ChannelIDs) != 1 {
		t.Fatal("membership defaults wrong", cp)
	}
	stale := cp
	cp.Categories = []messenger.Category{{ID: "custom-fixture", Name: "My channels", Collapsed: true, ChannelIDs: []string{private.ID, public.ID}}, {ID: "default-text", Name: "Text", ChannelIDs: []string{}}, {ID: "default-voice", Name: "Voice", ChannelIDs: []string{}}}
	var saved messenger.Preferences
	parse(call("PUT", "/navigation/preferences", memberH, cp, 200), &saved)
	if saved.Version != cp.Version+1 || saved.Categories[0].ID != "custom-fixture" || !saved.Categories[0].Collapsed || len(saved.Categories[0].ChannelIDs) != 2 {
		t.Fatal("category layout not persisted", saved)
	}
	call("PUT", "/navigation/preferences", memberH, stale, 409)
	// A new membership changes the version; old layouts cannot erase its default placement.
	other := create(ownerH, "text", "public", "Another fixture")
	call("POST", "/channels/"+other.ID+"/join", memberH, empty, 200)
	call("PUT", "/navigation/preferences", memberH, saved, 409)
	var after messenger.Preferences
	parse(call("GET", "/navigation/preferences", memberH, nil, 200), &after)
	if !strings.Contains(fmt.Sprint(after), other.ID) {
		t.Fatal("new channel missing after reconcile")
	}
	call("DELETE", invite, ownerH, nil, 204)
	call("DELETE", invite, ownerH, nil, 204)
	call("GET", "/channels/"+private.ID+"/members", memberH, nil, 404)
	if raw := call("GET", "/navigation/preferences", memberH, nil, 200); bytes.Contains(raw, []byte(private.ID)) {
		t.Fatal("revoked private channel leaked from preferences")
	}
	parse(call("GET", "/navigation/preferences", memberH, nil, 200), &after)
	after.Categories[0].ChannelIDs = append(after.Categories[0].ChannelIDs, private.ID)
	call("PUT", "/navigation/preferences", memberH, after, 400)
	// Private history interval is preserved, not reactivated in-place.
	call("PUT", invite, ownerH, empty, 204)
	var intervals, active int
	if err := messengerDB.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE left_at IS NULL) FROM messenger_channel_members WHERE channel_id=$1::uuid AND account_id=$2`, private.ID, member).Scan(&intervals, &active); err != nil || intervals != 2 || active != 1 {
		t.Fatal("membership interval history lost", intervals, active, err)
	}
	// Concurrent opening, normalized pair regardless of initiator.
	var wg sync.WaitGroup
	results := make(chan messenger.Channel, 8)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			a, b := owner, member
			if i%2 == 1 {
				a, b = b, a
			}
			c, e := store.Direct(ctx, a, b)
			if e != nil {
				errs <- e
				return
			}
			results <- c
		}(i)
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	var direct string
	for c := range results {
		if direct == "" {
			direct = c.ID
		}
		if c.ID != direct {
			t.Fatal("duplicate direct pair")
		}
	}
	var dm messenger.Channel
	parse(call("POST", fmt.Sprintf("/direct/%d", member), ownerH, empty, 200), &dm)
	if dm.ID != direct || dm.Peer == nil || dm.Peer.AccountID != member {
		t.Fatal("DM peer mismatch", dm)
	}
	call("GET", "/channels/"+direct+"/members", thirdH, nil, 404)
	call("GET", "/channels/"+direct+"/members", adminH, nil, 404)
	call("POST", fmt.Sprintf("/direct/%d", disabled), ownerH, empty, 404)
	var pref messenger.Preferences
	parse(call("GET", "/navigation/preferences", ownerH, nil, 200), &pref)
	if len(pref.DirectOrder) != 1 || pref.DirectOrder[0] != direct {
		t.Fatal("DM not separate", pref)
	}
	for _, c := range pref.Categories {
		for _, id := range c.ChannelIDs {
			if id == direct {
				t.Fatal("DM in custom categories")
			}
		}
	}
	if raw := call("GET", "/people?q=Channel", ownerH, nil, 200); bytes.Contains(raw, []byte("Channel Disabled")) || bytes.Contains(raw, []byte("Channel Owner")) || bytes.Contains(raw, []byte("@messenger-fixture.invalid")) || !bytes.Contains(raw, []byte("Channel Member")) {
		t.Fatal("people directory privacy/active filter")
	}
	// Exact account binding and origin remain mandatory even with valid ticket.
	forged := ownerH.Clone()
	forged.Set("X-Phara-Account", fmt.Sprint(member))
	call("GET", "/channels", forged, nil, 401)
	wrongOrigin := ownerH.Clone()
	wrongOrigin.Set("Origin", "https://other.invalid")
	call("POST", "/channels", wrongOrigin, empty, 403)
	// No unchecked custom emoji tokens or script-ish icon values.
	for _, emoji := range []string{"https://invalid.example/icon.png", ":emoji:abcdefghijklmnopqrstuv:"} {
		call("POST", "/channels", ownerH, map[string]string{"kind": "text", "visibility": "public", "name": "Invalid emoji", "emoji": emoji}, 400)
	}
	// Public exit idempotent and creator cannot be silently removed.
	leave := fmt.Sprintf("/channels/%s/members/%d", public.ID, member)
	call("DELETE", leave, memberH, nil, 204)
	call("DELETE", leave, memberH, nil, 204)
	call("DELETE", fmt.Sprintf("/channels/%s/members/%d", public.ID, owner), ownerH, nil, 403)
}
