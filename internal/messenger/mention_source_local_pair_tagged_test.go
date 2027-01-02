//go:build phara_quiet_pair_fixture

package messenger

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
	"phara/internal/platform"
	"phara/internal/quietdelivery"
	"phara/internal/schema11"
	"phara/internal/schema13"
	"phara/internal/schema72"
	"phara/internal/schema73"
	"phara/internal/schema74"
)

// Local only: exact synthetic random-marked loopback cluster, ordinary source
// and actual mTLS assertion with no delivery epoch/seed/permit/ACK. The host
// private-interface admission is deliberately not simulated as production.
func TestOrdinaryMentionActualLocalMTLSPair(t *testing.T) {
	if os.Getenv("PHARA_MENTION_SOURCE_LOCAL_PAIR") != "1" {
		t.Skip("explicit isolated local pair")
	}
	nonce := os.Getenv("PHARA_MENTION_SOURCE_LOCAL_NONCE")
	decoded, e := hex.DecodeString(nonce)
	if e != nil || len(decoded) != 32 || hex.EncodeToString(decoded) != nonce {
		t.Fatal("wrong synthetic nonce")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	open := func(user, dbName, env, role string, port uint16) *pgxpool.Pool {
		t.Helper()
		pw := os.Getenv(env)
		b, e := hex.DecodeString(pw)
		if e != nil || len(b) != 32 || hex.EncodeToString(b) != pw {
			t.Fatal("wrong synthetic password")
		}
		cfg, e := pgxpool.ParseConfig("postgres://" + user + ":" + pw + "@127.0.0.1:" + strconv.Itoa(int(port)) + "/" + dbName + "?sslmode=disable")
		must(e)
		if cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Port != port || cfg.ConnConfig.User != user || cfg.ConnConfig.Database != dbName || len(cfg.ConnConfig.Fallbacks) != 0 {
			t.Fatal("wrong exact synthetic config")
		}
		db, e := pgxpool.NewWithConfig(ctx, cfg)
		must(e)
		t.Cleanup(db.Close)
		var ok bool
		must(db.QueryRow(ctx, `SELECT current_user=$1 AND current_database()=$2 AND session_user=current_user AND inet_client_addr()='127.0.0.1'::inet AND inet_server_addr()='127.0.0.1'::inet AND inet_server_port()=$4 AND NOT EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls)) AND COALESCE(shobj_description((SELECT oid FROM pg_database WHERE datname=current_database()),'pg_database'),'')=$3`, user, dbName, "phara-mention-source-local-"+role+":"+nonce, port).Scan(&ok))
		if !ok {
			t.Fatal("synthetic database guard")
		}
		return db
	}
	od := open("phara", "phara", "PHARA_MENTION_LOCAL_OWNER_PASSWORD", "owner", 55434)
	md := open("phara_messenger", "messenger", "PHARA_MENTION_LOCAL_WRITER_PASSWORD", "writer", 55435)
	must(schema74.CheckOwner(ctx, od))
	var empty bool
	must(od.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM phara_accounts) AND NOT EXISTS(SELECT 1 FROM phara_quiet_prospective_epochs) AND NOT EXISTS(SELECT 1 FROM phara_platform_config WHERE capture_enabled)`).Scan(&empty))
	if !empty {
		t.Fatal("owner fixture not fresh")
	}
	must(md.QueryRow(ctx, `SELECT to_regclass('public.messenger_schema_migrations') IS NULL`).Scan(&empty))
	if !empty {
		t.Fatal("writer fixture not fresh")
	}
	var scope, inc string
	must(od.QueryRow(ctx, `SELECT p.server_scope::text,e.incarnation::text FROM phara_platform_config p CROSS JOIN phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND e.phase='open'`).Scan(&scope, &inc))
	store := Store{DB: md, Scope: scope}
	t.Setenv("PHARA_MESSENGER_M010_APPROVAL", schema72.MessengerPin)
	t.Setenv("PHARA_MESSENGER_M011_APPROVAL", schema11.CatalogPin)
	t.Setenv("PHARA_MESSENGER_M012_APPROVAL", schema73.MessengerPin)
	t.Setenv("PHARA_MESSENGER_M013_APPROVAL", schema13.CatalogPin)
	must(store.Migrate(ctx))
	must(schema13.Check(ctx, md, scope))
	key := func() []byte { t.Helper(); b := make([]byte, 32); _, e := rand.Read(b); must(e); return b }
	ticketPub, ticketKey, e := ed25519.GenerateKey(nil)
	must(e)
	audPub, audKey, e := ed25519.GenerateKey(nil)
	must(e)
	tickets := platform.Verifier{Scope: scope, Audience: "messenger", Keys: map[string]ed25519.PublicKey{"fixture": ticketPub}}
	signer := platform.Signer{KeyID: "fixture", Key: ticketKey}
	audSigner := platform.Signer{KeyID: "audience-fixture", Key: audKey}
	request := key()
	exec := func(q string, args ...any) { t.Helper(); _, e := od.Exec(ctx, q, args...); must(e) }
	account := func(name, mode string, bound, active bool) (int64, string) {
		t.Helper()
		var id int64
		must(od.QueryRow(ctx, `INSERT INTO phara_accounts(email,activated_at) VALUES($1,clock_timestamp()) RETURNING id`, name+"@example.test").Scan(&id))
		session := platform.RandomID()
		exec(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,platform_session_id,platform_session_epoch) VALUES($1,$2,clock_timestamp()+interval '5 minutes',$3,1)`, key(), id, session)
		if mode != "" {
			exec(`INSERT INTO phara_presence_review_choices(account_id,mode) VALUES($1,$2)`, id, mode)
		}
		if bound {
			lease := platform.RandomID()
			exec(`INSERT INTO phara_presence_review_leases(id,connection_id,account_id,incarnation,session_id,session_epoch,confirmed_at,expires_at) VALUES($1,$2,$3,$4,$5,1,clock_timestamp()-interval '10 seconds',clock_timestamp()+interval '4 minutes')`, lease, platform.RandomID(), id, inc, session)
			exec(`INSERT INTO phara_presence_review_connection_handles(handle_hash,lease_id) VALUES($1,$2)`, key(), lease)
		}
		if active {
			exec(`INSERT INTO phara_presence_review_activity(account_id,incarnation,last_activity,last_confirmed) VALUES($1,$2,clock_timestamp(),clock_timestamp())`, id, inc)
		}
		return id, session
	}
	sender, senderSession := account("sender", "", false, false)
	online, onlineSession := account("online", "", true, true)
	away, _ := account("away", "away", true, true)
	dnd, _ := account("dnd", "dnd", true, true)
	offline, _ := account("offline", "", false, false)
	outsider, outsiderSession := account("outsider", "", true, true)
	issue := func(account int64, session string) (string, platform.Capability) {
		t.Helper()
		now := time.Now()
		ticket, e := signer.Issue(platform.Capability{Subject: account, SessionID: session, SessionEpoch: 1, Permissions: []string{"messenger:access"}}, now, scope, now.Add(time.Minute))
		must(e)
		cap, e := tickets.Verify(ticket, now)
		must(e)
		return ticket, cap
	}
	senderTicket, senderCap := issue(sender, senderSession)
	_, onlineCap := issue(online, onlineSession)
	outTicket, outCap := issue(outsider, outsiderSession)
	svc, e := auth.New(od, "https://fixture.example.test", base64.StdEncoding.EncodeToString(key()))
	must(e)
	must(svc.ConfigureOrdinaryPresence(ctx, "1"))
	_, cert, mtls, pin := quietPairTLS(t)
	mtls.QuietPeerIP = "10.254.254.2"
	sk, e := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	must(e)
	ownerTLS := platform.PrivateMTLSServerConfigReview{ClientRootsPEM: mtls.OwnerRootPEM, ServerCertPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]}), ServerKeyPEM: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: sk})}
	ownerCfg := auth.OrdinaryMentionAudienceSourceConfig{Incarnation: inc, PeerIP: "10.254.254.3", PeerSPKI: pin, AudienceRequest: request, AudienceSigner: audSigner, Verifier: tickets, TLS: ownerTLS}
	server, e := svc.PrepareOrdinaryMentionAudienceSourceServer(ctx, "1", ownerCfg)
	must(e)
	if server == nil {
		t.Fatal("owner source startup")
	}
	// Actual source startup's socket-IP wrapper must deny loopback. For the
	// positive test only, attach the same exact owner handler to its actual TLS
	// config on an isolated loopback listener. No private-interface claim.
	ownerCfg.PeerIP = "127.0.0.1"
	if _, e = svc.PrepareOrdinaryMentionAudienceSourceServer(ctx, "1", ownerCfg); e == nil {
		t.Fatal("loopback admitted as real private peer")
	}
	handler, e := svc.OrdinaryMentionAudienceHandler(ctx, auth.OrdinaryMentionAudienceConfig{Host: "app:8445", Scope: scope, Incarnation: inc, PeerSPKI: pin, Request: request, Signer: audSigner, Verifier: tickets})
	must(e)
	server.Handler = handler
	listener, e := net.Listen("tcp4", "127.0.0.1:0")
	must(e)
	done := make(chan error, 1)
	go func() { done <- server.ServeTLS(listener, "", "") }()
	defer func() { server.Close(); <-done }()
	client, e := quietdelivery.NewMentionAudienceSourceClient(mtls)
	must(e)
	defer client.Close()
	must(client.BindMentionSourceLoopbackFixture(listener.Addr().String()))
	keys := map[string]ed25519.PublicKey{"audience-fixture": audPub}
	var last mentionReviewAudienceBinding
	calls := 0
	comp := &mentionReviewSendComposition{incarnation: inc, inboxOnly: true, audienceKeys: keys, audience: func(c context.Context, ticket string, b mentionReviewAudienceBinding) (mentionReviewSignedOwner, error) {
		calls++
		last = b
		return client.Fetch(c, request, tickets, ticket, b)
	}}
	identity := channelFilesCheck(func(context.Context, string) (bool, error) { return true, nil })
	room := func() Channel {
		t.Helper()
		c, e := store.CreateChannel(ctx, sender, channelInput{Kind: "text", Visibility: "private", Name: "source-" + platform.RandomID()[:8]})
		must(e)
		for _, id := range []int64{online, away, dnd, offline} {
			must(store.ChangeMember(ctx, sender, c.ID, id, true))
		}
		return c
	}
	input := func(kind string) MessageInput {
		return MessageInput{ClientMessageID: platform.RandomID(), SchemaVersion: MessageSchemaVersion, Body: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"channelMention","attrs":{"kind":"` + kind + `","serverScope":"` + scope + `"}}]}]}`)}
	}
	send := func(c Channel, kind string, want []int64) Message {
		t.Helper()
		v, e := store.sendMessageWithAttachmentsReview(ctx, senderCap, senderTicket, c.ID, input(kind), nil, identity, nil, nil, nil, comp)
		must(e)
		var ids []int64
		must(md.QueryRow(ctx, `SELECT COALESCE(array_agg(recipient_id ORDER BY recipient_id),'{}') FROM messenger_channel_mention_review_intent WHERE message_id=$1::uuid`, v.Message.ID).Scan(&ids))
		if len(ids) != len(want) {
			t.Fatalf("actual %s audience %v != %v", kind, ids, want)
		}
		for j, id := range want {
			if ids[j] != id {
				t.Fatal("wrong audience", ids, want)
			}
		}
		return v.Message
	}
	hereRoom := room()
	before := calls
	if _, e = store.sendMessageWithAttachmentsReview(ctx, outCap, outTicket, hereRoom.ID, input("here"), nil, identity, nil, nil, nil, comp); e == nil || calls != before {
		t.Fatal("nonmember admitted to audience")
	}
	here := send(hereRoom, "here", []int64{online})
	allRoom := room()
	all := send(allRoom, "all", []int64{online, away, dnd, offline})
	page, e := store.mentionInbox(ctx, onlineCap, nil)
	must(e)
	if len(page.Rows) != 2 || page.Rows[0].MessageID != all.ID || page.Rows[1].MessageID != here.ID {
		t.Fatal("actual unread inbox", page)
	}
	original := here
	must(projectChannelMentionRead(&original, scope, false))
	if !strings.Contains(string(original.Body), "@here") || strings.Contains(string(original.Body), `"channelMention"`) {
		t.Fatal("old literal projection")
	}
	var total int
	must(md.QueryRow(ctx, `SELECT count(*) FROM messenger_channel_mention_review_dispatch WHERE state='suppressed' AND lease_id IS NULL AND permit_digest IS NULL AND acknowledged_at IS NULL`).Scan(&total))
	if total != 5 {
		t.Fatal("terminal no-delivery", total)
	}
	// Wrong key and wrong peer cannot get an audience, using actual transport.
	b := last
	b.Challenge = platform.RandomID()
	if _, e = client.Fetch(ctx, bytes.Repeat([]byte{77}, 32), tickets, senderTicket, b); e == nil {
		t.Fatal("wrong HMAC")
	}
	_, _, wrongTLS, _ := quietPairTLS(t)
	wrongTLS.OwnerRootPEM = mtls.OwnerRootPEM
	wrongTLS.OwnerSPKI = mtls.OwnerSPKI
	wrongTLS.QuietPeerIP = mtls.QuietPeerIP
	wrongClient, e := quietdelivery.NewMentionAudienceSourceClient(wrongTLS)
	must(e)
	defer wrongClient.Close()
	must(wrongClient.BindMentionSourceLoopbackFixture(listener.Addr().String()))
	b.Challenge = platform.RandomID()
	if _, e = wrongClient.Fetch(ctx, request, tickets, senderTicket, b); e == nil {
		t.Fatal("wrong client cert")
	}
	// A future-confirmed lease is not online; uncertain lease state fails closed.
	exec(`UPDATE phara_presence_review_leases SET confirmed_at=clock_timestamp()+interval '10 seconds' WHERE account_id=$1`, online)
	badRoom := room()
	if _, e = store.sendMessageWithAttachmentsReview(ctx, senderCap, senderTicket, badRoom.ID, input("here"), nil, identity, nil, nil, nil, comp); e == nil {
		t.Fatal("future lease admitted")
	}
	exec(`DELETE FROM phara_web_sessions WHERE platform_session_id=$1::uuid`, senderSession)
	b = last
	b.Challenge = platform.RandomID()
	if _, e = client.Fetch(ctx, request, tickets, senderTicket, b); e == nil {
		t.Fatal("revoked sender accepted")
	}
	must(store.ChangeMember(ctx, sender, allRoom.ID, online, false))
	page, e = store.mentionInbox(ctx, onlineCap, nil)
	must(e)
	if len(page.Rows) != 1 || page.Rows[0].MessageID != here.ID {
		t.Fatal("membership revoke not reflected", page)
	}
	must(pgx.BeginFunc(ctx, md, func(tx pgx.Tx) error {
		var dispatched string
		if e := tx.QueryRow(ctx, `SELECT dispatch_id::text FROM messenger_channel_mention_review_intent WHERE message_id=$1::uuid`, here.ID).Scan(&dispatched); e != nil {
			return e
		}
		_, ok, e := store.claimMentionReviewDispatch(ctx, tx, dispatched, "in-app", inc)
		if ok {
			t.Fatal("suppressed intent claimed")
		}
		return e
	}))
	t.Log("PASS actual synthetic 74/13 owner audience over TLS1.3, source-only M010 durable inbox and denied delivery; loopback dial only, private-interface startup not an operational proof")
}
