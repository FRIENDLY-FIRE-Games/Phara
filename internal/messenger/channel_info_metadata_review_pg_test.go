//go:build channelpreferencesreview

package messenger

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
	"phara/internal/testfixture"
)

func TestChannelInfoMetadataReviewEndpointDisabled(t *testing.T) {
	for _, handler := range []http.HandlerFunc{(Server{}).channelInfoMetadataReviewHTTP(make([]byte, 32), false), (Server{}).channelInfoMetadataReviewHTTP(nil, true)} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/messenger/v1/channels/synthetic/info-metadata", nil))
		if w.Code != http.StatusNotFound {
			t.Fatal("disabled exposed", w.Code)
		}
	}
}

// The current M010 guard requires the actual public DB and ordinary role. Do not
// reuse the historical random-schema fixture or bypass its registered guard.
// Reuse existing FixedMessenger marker-bound normal public database allocator,
// including its exact M010 approval and OID-bound cleanup. No production DSN.
func TestChannelInfoMetadataReviewCurrentPostgres(t *testing.T) {
	if os.Getenv("PHARA_CHANNEL_INFO_REVIEW_FIXTURE") != "1" {
		t.Skip("requires explicit current normal disposable Messenger10 fixture")
	}
	cfg, e := pgxpool.ParseConfig(os.Getenv("PHARA_TEST_MESSENGER_DATABASE_URL"))
	if e != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Port != 55433 || cfg.ConnConfig.Database != "phara_messenger_fixture" || cfg.ConnConfig.User != "phara_messenger_bootstrap" || len(cfg.ConnConfig.Fallbacks) != 0 {
		t.Fatal("wrong dedicated fixture administrator target")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	admin, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer admin.Close()
	// The existing reviewed allocator requires exact random cluster marker and
	// absent fixed messenger database, separately verifies OID/owner/comment,
	// scopes M010 approval to this synthetic test, and cleans only its own DB.
	db, cleanupDB := testfixture.FixedMessenger(t, ctx, admin, cfg, "channelinfo")
	defer cleanupDB()
	scope := platform.RandomID()
	store := Store{DB: db, Scope: scope}
	if e = store.Migrate(ctx); e != nil {
		t.Fatal("normal registered Messenger10 migration", e)
	}
	var ok bool
	e = db.QueryRow(ctx, `SELECT current_database()='messenger' AND current_schema()='public' AND current_user='phara_messenger' AND current_user=session_user AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND rolcanlogin AND NOT (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls)) AND EXISTS(SELECT 1 FROM pg_database d JOIN pg_roles r ON r.oid=d.datdba WHERE d.datname=current_database() AND r.rolname='phara_messenger_bootstrap') AND (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations)=ARRAY(SELECT generate_series(1,10)) AND NOT EXISTS(SELECT 1 FROM public.messenger_channels) AND NOT EXISTS(SELECT 1 FROM public.messenger_messages) AND to_regclass('public.messenger_channel_personal_preferences') IS NULL AND to_regclass('public.messenger_channel_info_metadata') IS NULL AND server_scope=$1::uuid FROM public.messenger_platform_config WHERE singleton`, scope).Scan(&ok)
	if e != nil || !ok {
		t.Fatal("not a fresh verified disposable exact Messenger10 database", e)
	}
	for _, ddl := range []string{channelPreferenceReviewDDL, channelInfoMetadataReviewDDL} {
		if _, e = db.Exec(ctx, ddl); e != nil {
			t.Fatal("disposable proposed DDL", e)
		}
	}
	pub, priv, e := ed25519.GenerateKey(nil)
	if e != nil {
		t.Fatal(e)
	}
	signer := platform.Signer{KeyID: "info-review", Key: priv}
	verifier := platform.Verifier{Scope: scope, Audience: "messenger", Keys: map[string]ed25519.PublicKey{"info-review": pub}}
	actor := func(account int64, admin bool) (platform.Capability, string) {
		t.Helper()
		perms := []string{"messenger:access"}
		if admin {
			perms = append(perms, "platform:admin")
		}
		cap := platform.Capability{Subject: account, SessionID: platform.RandomID(), SessionEpoch: 1, Permissions: perms}
		ticket, e := signer.Issue(cap, time.Now(), scope, time.Now().Add(time.Hour))
		if e != nil {
			t.Fatal(e)
		}
		cap, e = verifier.Verify(ticket, time.Now())
		if e != nil {
			t.Fatal(e)
		}
		return cap, ticket
	}
	owner, ticket := actor(7, false)
	member, _ := actor(8, false)
	outsider, _ := actor(9, true)
	makeChannel := func(visibility string) Channel {
		t.Helper()
		v, e := store.CreateChannel(ctx, 7, channelInput{Kind: "text", Visibility: visibility, Name: "Synthetic room", Description: "Actual purpose"})
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	private, otherPrivate, pub1, pub2 := makeChannel("private"), makeChannel("private"), makeChannel("public"), makeChannel("public")
	if e = store.ChangeMember(ctx, 7, private.ID, 8, true); e != nil {
		t.Fatal(e)
	}
	private, e = store.Channel(ctx, 7, private.ID)
	if e != nil {
		t.Fatal(e)
	}
	key := channelInfoMetadataReviewKey(make([]byte, 32))
	favoriteKey := channelPreferenceReviewKey(make([]byte, 32))
	read := func(cap platform.Capability, c Channel) channelInfoMetadataReviewValue {
		t.Helper()
		r, e := store.channelInfoMetadataReview(ctx, key, cap, c.ID, c.Version, nil)
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	deny := func(cap platform.Capability, c Channel, in *channelInfoMetadataReviewInput, want error) {
		t.Helper()
		r, e := store.channelInfoMetadataReview(ctx, key, cap, c.ID, c.Version, in)
		if !errors.Is(e, want) || r != (channelInfoMetadataReviewValue{}) {
			t.Fatal("wrong denial/returned data", e)
		}
	}
	update := func(v channelInfoMetadataReviewValue, header, handle *string) channelInfoMetadataReviewInput {
		return channelInfoMetadataReviewInput{MembershipProof: v.MembershipProof, ChannelVersion: &v.ChannelVersion, Version: &v.Version, Header: header, Handle: handle}
	}
	base := read(owner, private)
	memberBase := read(member, private)
	header, alias := "Actual header", "@same_alias"
	change := update(base, &header, &alias)
	deny(member, private, &change, errChannelForbidden)
	deny(outsider, private, nil, errChannelNotFound)
	deny(outsider, pub1, nil, errChannelNotFound)
	saved, e := store.channelInfoMetadataReview(ctx, key, owner, private.ID, private.Version, &change)
	if e != nil || saved.Version != 1 || saved.Handle != "same_alias" {
		t.Fatal(saved, e)
	}
	if now := read(member, private); now.Version != 1 || now.Header != header || now.CanManage || now.MembershipProof != memberBase.MembershipProof || now.MembershipProof == saved.MembershipProof {
		t.Fatal("member scope")
	}
	deny(owner, private, &change, errChannelConflict)
	for _, c := range []Channel{otherPrivate, pub1} {
		v := read(owner, c)
		input := update(v, &header, &alias)
		if _, e = store.channelInfoMetadataReview(ctx, key, owner, c.ID, c.Version, &input); e != nil {
			t.Fatal("private alias must not reserve public namespace", e)
		}
	}
	v := read(owner, pub2)
	duplicate := update(v, nil, &alias)
	deny(owner, pub2, &duplicate, errChannelConflict)
	// Independent favorite CAS preserves current history/real unread and metadata.
	message := platform.RandomID()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO messenger_channel_streams(channel_id,message_seq,event_seq) VALUES($1::uuid,1,1)`, []any{private.ID}},
		{`INSERT INTO messenger_messages(id,channel_id,message_seq,author_id,client_message_id,schema_version,body_json,plain_text,request_hash) VALUES($1::uuid,$2::uuid,1,7,$3::uuid,1,'{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Synthetic info message"}]}]}','Synthetic info message',$4)`, []any{message, private.ID, platform.RandomID(), bytes.Repeat([]byte{1}, 32)}},
		{`INSERT INTO messenger_channel_event_log(channel_id,event_seq,event_type,message_id) VALUES($1::uuid,1,'message.created',$2::uuid)`, []any{private.ID, message}},
	} {
		if _, e = db.Exec(ctx, q.sql, q.args...); e != nil {
			t.Fatal(e)
		}
	}
	unreadBefore, e := store.UnreadCounts(ctx, 8)
	if e != nil || unreadBefore.Unread != 1 {
		t.Fatal("expected actual unread", e)
	}
	historyBefore, e := store.MessageHistory(ctx, 8, private.ID, 0, 50)
	if e != nil || len(historyBefore.Messages) != 1 || historyBefore.Messages[0].ID != message {
		t.Fatal("expected actual history", e)
	}
	f, e := store.channelPreferenceReview(ctx, favoriteKey, member, private.ID, nil)
	if e != nil {
		t.Fatal(e)
	}
	yes := true
	fav, e := store.channelPreferenceReview(ctx, favoriteKey, member, private.ID, &channelPreferenceReviewInput{MembershipProof: f.MembershipProof, Version: &f.Version, Favorite: &yes})
	if e != nil || !fav.Favorite || fav.Version != 1 {
		t.Fatal(fav, e)
	}
	unreadAfter, e := store.UnreadCounts(ctx, 8)
	if e != nil || !reflect.DeepEqual(unreadBefore, unreadAfter) {
		t.Fatal("favorite changed unread", e)
	}
	historyAfter, e := store.MessageHistory(ctx, 8, private.ID, 0, 50)
	if e != nil || !reflect.DeepEqual(historyBefore, historyAfter) {
		t.Fatal("favorite changed history", e)
	}
	if read(owner, private) != saved {
		t.Fatal("favorite changed metadata")
	}
	dm, e := store.Direct(ctx, 7, 8)
	if e != nil {
		t.Fatal(e)
	}
	deny(owner, dm, nil, errChannelNotFound)
	if _, e = store.channelPreferenceReview(ctx, favoriteKey, owner, dm.ID, nil); !errors.Is(e, errChannelNotFound) {
		t.Fatal("DM favorite exposed", e)
	}
	// Actual ordinary edit preserves metadata row and invalidates old channel-version authority.
	updated, e := store.UpdateChannel(ctx, 7, private.ID, updateChannelInput{Version: private.Version, Name: "Changed title", Description: "Changed purpose"})
	if e != nil {
		t.Fatal(e)
	}
	deny(owner, private, nil, errChannelConflict)
	now := read(owner, updated)
	if now.Header != header || now.Handle != "same_alias" || now.Version != 1 || now.ChannelVersion != updated.Version {
		t.Fatal("legacy title/purpose clobbered metadata")
	}
	// Actual signed HTTP read and actor header mismatch via isolated mount only.
	const origin = "http://127.0.0.1:8080"
	srv := Server{Store: store, Identity: &socialFixtureIdentity{tickets: map[string]bool{ticket: true}}, Tickets: verifier, PublicOrigin: origin}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/messenger/v1/channels/{id}/info-metadata", srv.channelInfoMetadataReviewHTTP(key, true))
	route := "/api/messenger/v1/channels/" + private.ID + "/info-metadata?version=" + strconv.FormatInt(updated.Version, 10)
	for account, status := range map[string]int{"7": http.StatusOK, "8": http.StatusUnauthorized} {
		r := httptest.NewRequest(http.MethodGet, route, nil)
		r.Header.Set("X-Phara-Capability", ticket)
		r.Header.Set("X-Phara-Account", account)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatal("signed metadata receipt", w.Code, status)
		}
	}
	if e = store.ChangeMember(ctx, 7, private.ID, 8, false); e != nil {
		t.Fatal(e)
	}
	latest, e := store.Channel(ctx, 7, private.ID)
	if e != nil {
		t.Fatal(e)
	}
	deny(member, latest, nil, errChannelNotFound)
	if e = store.ChangeMember(ctx, 7, private.ID, 8, true); e != nil {
		t.Fatal(e)
	}
	latest, e = store.Channel(ctx, 7, private.ID)
	if e != nil {
		t.Fatal(e)
	}
	if rejoined := read(member, latest); rejoined.MembershipProof == memberBase.MembershipProof {
		t.Fatal("rejoin ABA")
	}
	if _, e = db.Exec(ctx, `INSERT INTO messenger_session_revocations(session_id,account_id,session_epoch) VALUES($1::uuid,$2,$3)`, member.SessionID, member.Subject, member.SessionEpoch); e != nil {
		t.Fatal(e)
	}
	deny(member, latest, nil, errIdentityDenied)
	var version int
	if e = db.QueryRow(ctx, `SELECT max(version) FROM public.messenger_schema_migrations`).Scan(&version); e != nil || version != 10 {
		t.Fatal("proposal altered registered ledger", version, e)
	}
}
