//go:build channelpreferencesreview

package messenger

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
)

// Real Store/membership/CAS transaction on an isolated random schema only.
// This review fixture is not a migration or HTTP handler or delivery test.
func TestChannelPreferenceReviewPostgres(t *testing.T) {
	if os.Getenv("PHARA_CHANNEL_PREF_REVIEW_FIXTURE") != "1" {
		t.Skip("requires explicit disposable channel preference review fixture")
	}
	dsn := os.Getenv("PHARA_TEST_MESSENGER_DATABASE_URL")
	cfg, err := pgxpool.ParseConfig(dsn)
	if dsn == "" || err != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != "phara_messenger_fixture" {
		t.Fatal("expected disposable loopback messenger fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	admin, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := "channel_pref_review_" + strings.ReplaceAll(platform.RandomID(), "-", "")
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, e := admin.Exec(cleanup, "DROP SCHEMA "+quoted+" CASCADE"); e != nil {
			t.Error(e)
		}
	}()
	local := cfg.Copy()
	local.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, local)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := db.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	var currentSchema string
	if err = db.QueryRow(ctx, `SELECT current_schema()`).Scan(&currentSchema); err != nil || currentSchema != schema {
		t.Fatal("wrong disposable schema", err)
	}
	store := Store{DB: db, Scope: platform.RandomID()}
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var version int
	var exists bool
	if err = db.QueryRow(ctx, `SELECT (SELECT max(version) FROM messenger_schema_migrations),to_regclass('messenger_channel_personal_preferences') IS NOT NULL`).Scan(&version, &exists); err != nil || version != schemaVersion || exists {
		t.Fatal("unexpected registered preference schema", version, exists, err)
	}
	// The exact review DDL is applied ONLY inside this already-verified random schema.
	exec(channelPreferenceReviewDDL)
	room, err := store.CreateChannel(ctx, 7, channelInput{Kind: "text", Visibility: "private", Name: "Synthetic favorite room"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.CreateChannel(ctx, 7, channelInput{Kind: "text", Visibility: "private", Name: "Synthetic other room"})
	if err != nil {
		t.Fatal(err)
	}
	public, err := store.CreateChannel(ctx, 7, channelInput{Kind: "text", Visibility: "public", Name: "Synthetic directory room"})
	if err != nil {
		t.Fatal(err)
	}
	for _, cid := range []string{room.ID, other.ID} {
		if err = store.ChangeMember(ctx, 7, cid, 8, true); err != nil {
			t.Fatal(err)
		}
	}
	// Existing message and unread proof before any favorite writes. Seed only
	// synthetic canonical content with the actual current schema as receipts tests do.
	message := platform.RandomID()
	exec(`INSERT INTO messenger_channel_streams(channel_id,message_seq,event_seq) VALUES($1::uuid,1,1)`, room.ID)
	exec(`INSERT INTO messenger_messages(id,channel_id,message_seq,author_id,client_message_id,schema_version,body_json,plain_text,request_hash) VALUES($1::uuid,$2::uuid,1,7,$3::uuid,1,'{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Synthetic preference message"}]}]}','Synthetic preference message',$4)`, message, room.ID, platform.RandomID(), bytes.Repeat([]byte{1}, 32))
	exec(`INSERT INTO messenger_channel_event_log(channel_id,event_seq,event_type,message_id) VALUES($1::uuid,1,'message.created',$2::uuid)`, room.ID, message)
	unreadBefore, err := store.UnreadCounts(ctx, 8)
	if err != nil || unreadBefore.Unread != 1 {
		t.Fatal("expected synthetic unread", unreadBefore, err)
	}
	historyBefore, err := store.MessageHistory(ctx, 8, room.ID, 0, 50)
	if err != nil || len(historyBefore.Messages) != 1 || historyBefore.Messages[0].ID != message {
		t.Fatal("expected synthetic history", err)
	}
	nav, err := store.Navigation(ctx, 8)
	if err != nil {
		t.Fatal(err)
	}
	// Disposable generated key only. Verify actual platform capability with the
	// existing verifier before passing identity into the unregistered Store seam.
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	signer := platform.Signer{KeyID: "channel-preference-review", Key: priv}
	verifier := platform.Verifier{Scope: store.Scope, Audience: "messenger", Keys: map[string]ed25519.PublicKey{"channel-preference-review": pub}}
	actor := func(account int64, admin bool) platform.Capability {
		t.Helper()
		permissions := []string{"messenger:access"}
		if admin {
			permissions = append(permissions, "platform:admin")
		}
		cap := platform.Capability{Subject: account, SessionID: platform.RandomID(), SessionEpoch: 1, Permissions: permissions}
		ticket, e := signer.Issue(cap, time.Now(), store.Scope, time.Now().Add(time.Hour))
		if e != nil {
			t.Fatal(e)
		}
		cap, e = verifier.Verify(ticket, time.Now())
		if e != nil {
			t.Fatal(e)
		}
		return cap
	}
	key := channelPreferenceReviewKey(make([]byte, 32))
	owner, member, nonmemberAdmin := actor(7, false), actor(8, false), actor(9, true)
	read := func(cap platform.Capability, cid string) channelPreferenceReviewValue {
		t.Helper()
		out, e := store.channelPreferenceReview(ctx, key, cap, cid, nil)
		if e != nil || out.AccountID != cap.Subject || out.ServerScope != store.Scope || out.ChannelID != cid || len(out.MembershipProof) != 43 {
			t.Fatal("exact preference read", out.Version, e)
		}
		return out
	}
	checkDenied := func(cap platform.Capability, cid string, in *channelPreferenceReviewInput, want error) {
		t.Helper()
		out, e := store.channelPreferenceReview(ctx, key, cap, cid, in)
		if !errors.Is(e, want) || out != (channelPreferenceReviewValue{}) {
			t.Fatal("denial returned data or wrong error", e)
		}
	}
	initial, ownInitial, otherInitial := read(member, room.ID), read(owner, room.ID), read(member, other.ID)
	if initial.Version != 0 || ownInitial.Version != 0 || otherInitial.Version != 0 || initial.Favorite || initial.MuteRequested || initial.MembershipProof == ownInitial.MembershipProof || initial.MembershipProof == otherInitial.MembershipProof {
		t.Fatal("unexpected initial identity/defaults")
	}
	yes, no := true, false
	zero := int64(0)
	change := channelPreferenceReviewInput{MembershipProof: initial.MembershipProof, Version: &zero, Favorite: &yes}
	checkDenied(owner, room.ID, &change, errChannelConflict) // creator is not the recipient's personal scope
	checkDenied(member, other.ID, &change, errChannelConflict)
	checkDenied(nonmemberAdmin, room.ID, nil, errChannelNotFound)
	checkDenied(nonmemberAdmin, public.ID, nil, errChannelNotFound) // directory visibility not membership
	foreign := member
	foreign.ServerScope = platform.RandomID()
	checkDenied(foreign, room.ID, nil, errIdentityDenied)
	expired := member
	expired.ExpiresAt = time.Now().Add(-time.Minute).Unix()
	checkDenied(expired, room.ID, nil, errIdentityDenied)
	// Two concurrent first writes at version zero: real channel row locking and
	// storage CAS must choose one; even identical stale input must conflict.
	type outcome struct {
		value channelPreferenceReviewValue
		err   error
	}
	start, results := make(chan struct{}), make(chan outcome, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			v, e := store.channelPreferenceReview(ctx, key, member, room.ID, &change)
			results <- outcome{v, e}
		}()
	}
	close(start)
	successes, conflicts := 0, 0
	for i := 0; i < 2; i++ {
		r := <-results
		if r.err == nil && r.value.Version == 1 && r.value.Favorite && !r.value.MuteRequested {
			successes++
		} else if errors.Is(r.err, errChannelConflict) && r.value == (channelPreferenceReviewValue{}) {
			conflicts++
		} else {
			t.Fatal("unexpected concurrent CAS result", r.err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatal("expected one winner and one conflict", successes, conflicts)
	}
	saved := read(member, room.ID)
	if saved.Version != 1 || !saved.Favorite || saved.MuteRequested || read(owner, room.ID) != ownInitial || read(member, other.ID) != otherInitial {
		t.Fatal("favorite changed another scope")
	}
	checkDenied(member, room.ID, &channelPreferenceReviewInput{MembershipProof: saved.MembershipProof, Version: &saved.Version, MuteRequested: &yes}, errChannelForbidden)
	if read(member, room.ID) != saved {
		t.Fatal("inactive mute changed persisted preference")
	}
	// Legacy layout writer remains independent; current favorite survives a real
	// versioned settings write, and history/unread are bit-for-bit unchanged.
	nav.Categories[0].Collapsed = !nav.Categories[0].Collapsed
	if _, err = store.PutNavigation(ctx, 8, nav); err != nil {
		t.Fatal("legacy layout write", err)
	}
	if read(member, room.ID) != saved {
		t.Fatal("legacy layout writer clobbered favorite")
	}
	unreadAfter, err := store.UnreadCounts(ctx, 8)
	if err != nil || !reflect.DeepEqual(unreadBefore, unreadAfter) {
		t.Fatal("favorite changed actual unread", err)
	}
	historyAfter, err := store.MessageHistory(ctx, 8, room.ID, 0, 50)
	if err != nil || !reflect.DeepEqual(historyBefore, historyAfter) {
		t.Fatal("favorite changed actual history", err)
	}
	// Same account different authenticated session reads durable preference but
	// old session proof cannot write. Local revocation rejects even reads.
	newSession := actor(8, false)
	newRead := read(newSession, room.ID)
	if newRead.Version != saved.Version || !newRead.Favorite || newRead.MembershipProof == saved.MembershipProof {
		t.Fatal("durable favorite or session proof mismatch")
	}
	checkDenied(newSession, room.ID, &channelPreferenceReviewInput{MembershipProof: saved.MembershipProof, Version: &saved.Version, Favorite: &no}, errChannelConflict)
	exec(`INSERT INTO messenger_session_revocations(session_id,account_id,session_epoch) VALUES($1::uuid,$2,$3)`, member.SessionID, member.Subject, member.SessionEpoch)
	checkDenied(member, room.ID, nil, errIdentityDenied)
	update := func(before channelPreferenceReviewValue, desired bool) channelPreferenceReviewValue {
		t.Helper()
		v, e := store.channelPreferenceReview(ctx, key, newSession, before.ChannelID, &channelPreferenceReviewInput{MembershipProof: before.MembershipProof, Version: &before.Version, Favorite: &desired})
		if e != nil {
			t.Fatal("favorite update", e)
		}
		return v
	}
	reverted := update(newRead, false)
	if reverted.Version != 2 || reverted.Favorite || update(reverted, false) != reverted {
		t.Fatal("revert/no-op ABA")
	}
	checkDenied(newSession, room.ID, &channelPreferenceReviewInput{MembershipProof: reverted.MembershipProof, Version: &zero, Favorite: &yes}, errChannelConflict)
	// Seed dormant requested flag ONLY in isolated fixture to prove omitted-field
	// preservation for non-default legacy state; do not activate or exercise mute.
	exec(`UPDATE messenger_channel_personal_preferences SET mute_requested=true WHERE membership_id=(SELECT id FROM messenger_channel_members WHERE channel_id=$1::uuid AND account_id=8 AND left_at IS NULL)`, room.ID)
	seeded := read(newSession, room.ID)
	if !seeded.MuteRequested || seeded.Version != reverted.Version {
		t.Fatal("synthetic omitted field seed")
	}
	oldGeneration := update(seeded, true)
	if oldGeneration.Version != 3 || !oldGeneration.Favorite || !oldGeneration.MuteRequested {
		t.Fatal("omitted requested flag overwritten")
	}
	checkDenied(newSession, room.ID, &channelPreferenceReviewInput{MembershipProof: oldGeneration.MembershipProof, Version: &oldGeneration.Version, MuteRequested: &no}, errChannelForbidden)
	if read(newSession, room.ID) != oldGeneration {
		t.Fatal("inactive mute request mutated synthetic row")
	}
	if err = store.ChangeMember(ctx, 7, room.ID, 8, false); err != nil {
		t.Fatal(err)
	}
	checkDenied(newSession, room.ID, nil, errChannelNotFound)
	checkDenied(newSession, room.ID, &channelPreferenceReviewInput{MembershipProof: oldGeneration.MembershipProof, Version: &oldGeneration.Version, Favorite: &no}, errChannelNotFound)
	if err = store.ChangeMember(ctx, 7, room.ID, 8, true); err != nil {
		t.Fatal(err)
	}
	rejoined := read(newSession, room.ID)
	if rejoined.Version != 0 || rejoined.Favorite || rejoined.MuteRequested || rejoined.MembershipProof == oldGeneration.MembershipProof {
		t.Fatal("rejoin leaked prior membership preference")
	}
	checkDenied(newSession, room.ID, &channelPreferenceReviewInput{MembershipProof: oldGeneration.MembershipProof, Version: &zero, Favorite: &yes}, errChannelConflict)
	if fresh := update(rejoined, true); fresh.Version != 1 || !fresh.Favorite || fresh.MuteRequested {
		t.Fatal("new membership CAS")
	}
	verifyChannelFavoriteReviewHTTP(t, store, signer, verifier, newSession, key, room.ID)
	exec(`UPDATE messenger_channels SET archived_at=clock_timestamp() WHERE id=$1::uuid`, room.ID)
	checkDenied(newSession, room.ID, nil, errChannelNotFound)
	if err = db.QueryRow(ctx, `SELECT max(version) FROM messenger_schema_migrations`).Scan(&version); err != nil || version != schemaVersion {
		t.Fatal("review table registered in migration ledger", version, err)
	}
}
