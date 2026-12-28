package visualboard

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestDraftLiveHTTPDecode(t *testing.T) {
	cfg := LiveHTTPConfig{}
	w := httptest.NewRecorder()
	NewDraftLiveHTTP(cfg).ServeHTTP(w, httptest.NewRequest("POST", "https://fixture.test/api/spaces/1/board/live", nil))
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
	base := `{"boardId":"10000000-0000-4000-8000-000000000001","generation":1,"clientId":"10000000-0000-4000-8000-000000000002","connection":"10000000-0000-4000-8000-000000000003","participant":1,"seq":1,`
	for _, suffix := range []string{`"action":"timer-start","durationSeconds":10}`, `"action":"timer-stop"}`} {
		r := httptest.NewRequest("POST", "https://fixture.test/x", strings.NewReader(base+suffix))
		r.Header.Set("Content-Type", "application/json")
		if _, status := decodeLive(httptest.NewRecorder(), r); status != 0 {
			t.Fatal("valid timer wire rejected", status)
		}
	}
	for _, suffix := range []string{`"action":"timer-start","durationSeconds":9}`, `"action":"timer-start","durationSeconds":1801}`, `"action":"timer-start","durationSeconds":null}`, `"action":"timer-start","durationSeconds":10,"ownerParticipant":1}`, `"action":"timer-stop","durationSeconds":10}`, `"action":"presence","durationSeconds":10}`} {
		r := httptest.NewRequest("POST", "https://fixture.test/x", strings.NewReader(base+suffix))
		r.Header.Set("Content-Type", "application/json")
		if _, status := decodeLive(httptest.NewRecorder(), r); status != 400 {
			t.Fatal("invalid timer wire accepted", status)
		}
	}
	for _, suffix := range []string{`"action":"presenter-start","camera":{"x":0,"y":0,"scale":1}}`, `"action":"presenter-stop","session":1}`, `"action":"presence","presenter":{"session":1,"camera":{"x":0,"y":0,"scale":0.02}}}`} {
		r := httptest.NewRequest("POST", "https://fixture.test/x", strings.NewReader(base+suffix))
		r.Header.Set("Content-Type", "application/json")
		if _, status := decodeLive(httptest.NewRecorder(), r); status != 0 {
			t.Fatal("valid presenter wire rejected", status)
		}
	}
	for _, suffix := range []string{`"action":"presenter-start","camera":{"x":0,"y":0,"scale":9}}`, `"action":"presenter-start","camera":{"x":0,"y":0,"scale":null}}`, `"action":"presenter-start","camera":{"x":0,"y":0,"scale":1,"width":10}}`, `"action":"presenter-stop","session":0}`, `"action":"presence","presenter":{"session":0,"camera":{"x":0,"y":0,"scale":1}}}`, `"action":"timer-stop","session":1}`} {
		r := httptest.NewRequest("POST", "https://fixture.test/x", strings.NewReader(base+suffix))
		r.Header.Set("Content-Type", "application/json")
		if _, status := decodeLive(httptest.NewRecorder(), r); status != 400 {
			t.Fatal("invalid presenter wire accepted", status)
		}
	}
	for _, suffix := range []string{`"action":"voting-start","choices":["10000000-0000-4000-8000-000000000001","10000000-0000-4000-8000-000000000002"]}`, `"action":"voting-cast","round":1,"choice":"10000000-0000-4000-8000-000000000001"}`, `"action":"voting-stop","round":1}`} {
		r := httptest.NewRequest("POST", "https://fixture.test/x", strings.NewReader(base+suffix))
		r.Header.Set("Content-Type", "application/json")
		if _, status := decodeLive(httptest.NewRecorder(), r); status != 0 {
			t.Fatal("valid vote wire rejected", status)
		}
	}
	for _, suffix := range []string{`"action":"voting-start","choices":["10000000-0000-4000-8000-000000000001","10000000-0000-4000-8000-000000000001"]}`, `"action":"voting-cast","round":0,"choice":"10000000-0000-4000-8000-000000000001"}`, `"action":"voting-stop","round":1,"choice":"10000000-0000-4000-8000-000000000001"}`, `"action":"voting-cast","round":1,"choice":"10000000-0000-4000-8000-000000000001","accountId":7}`, `"action":"presence","round":1}`} {
		r := httptest.NewRequest("POST", "https://fixture.test/x", strings.NewReader(base+suffix))
		r.Header.Set("Content-Type", "application/json")
		if _, status := decodeLive(httptest.NewRecorder(), r); status != 400 {
			t.Fatal("invalid vote wire accepted", status)
		}
	}
	for _, raw := range []string{`{"action":"join","action":"join"}`, `{"action":"join","BoardId":"x"}`, `{"action":"join","accountId":7}`, `{"action":"join","boardId":"10000000-0000-4000-8000-000000000001","generation":1,"clientId":"10000000-0000-4000-8000-000000000002","connection":null}`, `{"action":"apply","boardId":"10000000-0000-4000-8000-000000000001","generation":1,"clientId":"10000000-0000-4000-8000-000000000002","connection":"10000000-0000-4000-8000-000000000003","participant":1,"fence":null,"operation":{}}`} {
		r := httptest.NewRequest("POST", "https://fixture.test/x", strings.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		_, status := decodeLive(httptest.NewRecorder(), r)
		if status != 400 {
			t.Fatalf("invalid wire accepted: %s (%d)", raw, status)
		}
	}
}

// Real repository and PostgreSQL transaction behind actual HTTP mux/JSON;
// synthetic session fixture only, no network listener or production handler.
func testHostedLiveHTTP(t *testing.T, ctx context.Context, pool *pgxpool.Pool, repo *Repository, base Board, aScope, bScope Scope) {
	t.Helper()
	var b Board
	var sticky, frame Object
	var deletedChoiceLive bool
	wantErr(t, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var e error
		b, e = readBoard(ctx, tx, base.SpaceID, false)
		if e != nil {
			return e
		}
		objects, e := readObjects(ctx, tx, b)
		sticky = objects[testID(602)]
		frame = objects[testID(101)]
		_, deletedChoiceLive = objects[testID(601)]
		return e
	}), nil)
	if b.Revision != 10 || sticky.Revision != 3 || frame.ID != testID(101) || frame.Kind != Frame || deletedChoiceLive {
		t.Fatal("wrong predecessor fixture", b, sticky)
	}
	var clock atomic.Int64
	clock.Store(time.Unix(1000, 0).UnixNano())
	now := func() time.Time { return time.Unix(0, clock.Load()) }
	advance := func() { clock.Add((liveHTTPMinInterval + time.Millisecond).Nanoseconds()) }
	hub, e := NewCollaboration(b, now)
	wantErr(t, e, nil)
	idA := LiveIdentity{AccountID: aScope.AccountID, SessionKey: sha256.Sum256([]byte("synthetic-cookie-a"))}
	idB := LiveIdentity{AccountID: bScope.AccountID, SessionKey: sha256.Sum256([]byte("synthetic-cookie-b"))}
	identities := map[string]LiveIdentity{"a": idA, "b": idB}
	if _, e = pool.Exec(ctx, `CREATE TABLE fixture_live_sessions(account_id bigint REFERENCES phara_accounts(id),token_hash bytea PRIMARY KEY);`); e != nil {
		t.Fatal(e)
	}
	for _, identity := range identities {
		if _, e = pool.Exec(ctx, `INSERT INTO fixture_live_sessions VALUES($1,$2)`, identity.AccountID, identity.SessionKey[:]); e != nil {
			t.Fatal(e)
		}
	}
	peerCheck := func(ctx context.Context, tx pgx.Tx, scope Scope, identity LiveIdentity) (Viewer, error) {
		var role string
		e := tx.QueryRow(ctx, `SELECT m.role FROM fixture_members m JOIN phara_accounts a ON a.id=m.account_id JOIN fixture_live_sessions s ON s.account_id=a.id WHERE a.active AND a.human AND m.space_id=$1 AND a.id=$2 AND s.token_hash=$3`, scope.SpaceID, scope.AccountID, identity.SessionKey[:]).Scan(&role)
		if errors.Is(e, pgx.ErrNoRows) {
			return Viewer{}, ErrForbidden
		}
		if e != nil {
			return Viewer{}, e
		}
		return Viewer{AccountID: scope.AccountID, SpaceID: scope.SpaceID, Active: true, Human: true, Role: Role(role)}, nil
	}
	session := func(r *http.Request) (LiveIdentity, bool) {
		c, e := r.Cookie("fixture-session")
		if e != nil {
			return LiveIdentity{}, false
		}
		id, ok := identities[c.Value]
		return id, ok
	}
	mux := http.NewServeMux()
	mux.Handle("POST /api/spaces/{space}/board/live", NewDraftLiveHTTP(LiveHTTPConfig{Enabled: true, Origin: "https://fixture.test", Board: b, Hub: hub, Now: now, Authorize: func(w http.ResponseWriter, r *http.Request) (LiveIdentity, bool) {
		id, ok := session(r)
		if !ok {
			liveError(w, 401)
			return LiveIdentity{}, false
		}
		var allowed bool
		e := pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM fixture_live_sessions s JOIN phara_accounts a ON a.id=s.account_id WHERE a.active AND a.human AND a.id=$1 AND s.token_hash=$2)`, id.AccountID, id.SessionKey[:]).Scan(&allowed)
		if e != nil || !allowed {
			liveError(w, 401)
			return LiveIdentity{}, false
		}
		return id, true
	}, Repository: func(r *http.Request, scope Scope) (*Repository, error) {
		identity, ok := session(r)
		if !ok || identity.AccountID != scope.AccountID {
			return nil, ErrForbidden
		}
		fresh, e := NewRepository(pool, func(ctx context.Context, tx pgx.Tx, current Scope) (Viewer, error) {
			if current != scope {
				return Viewer{}, ErrForbidden
			}
			v, e := repo.authorize(ctx, tx, current)
			if e != nil {
				return Viewer{}, e
			}
			_, e = peerCheck(ctx, tx, current, identity)
			return v, e
		})
		if e != nil {
			return nil, e
		}
		return fresh.WithCollaboration(hub)
	}, CheckPeer: peerCheck}))
	call := func(who, origin string, body map[string]any) (int, liveResult) {
		raw, e := json.Marshal(body)
		if e != nil {
			panic(e)
		}
		r := httptest.NewRequest("POST", "https://fixture.test/api/spaces/1/board/live", bytes.NewReader(raw))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: "fixture-session", Value: who})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var result liveResult
		_ = json.Unmarshal(w.Body.Bytes(), &result)
		if w.Code == 200 && (strings.Contains(w.Body.String(), "SessionKey") || strings.Contains(w.Body.String(), "synthetic-cookie")) {
			panic("private transport identity exposed")
		}
		return w.Code, result
	}
	clientA, clientB := testID(810), testID(811)
	command := func(action string, client ID, session liveResult, fields map[string]any) map[string]any {
		m := map[string]any{"action": action, "boardId": b.ID, "generation": b.Generation, "clientId": client}
		if action != "join" {
			m["connection"] = session.Connection
			m["participant"] = session.Participant
		}
		for k, v := range fields {
			m[k] = v
		}
		return m
	}
	aJoin := command("join", clientA, liveResult{}, nil)
	if code, _ := call("a", "https://foreign.test", aJoin); code != 403 {
		t.Fatal("cross origin", code)
	}
	code, a := call("a", "https://fixture.test", aJoin)
	if code != 200 || !a.Connection.Valid() || a.Participant == 0 {
		t.Fatal("join A", code, a)
	}
	code, c := call("b", "https://fixture.test", command("join", clientB, liveResult{}, nil))
	if code != 200 || c.Participant == a.Participant {
		t.Fatal("join B", code, c)
	}
	advance()
	code, again := call("a", "https://fixture.test", aJoin)
	if code != 200 || again.Connection != a.Connection || again.Participant != a.Participant {
		t.Fatal("join replay not idempotent", code, again)
	}
	advance()
	code, pres := call("a", "https://fixture.test", command("presence", clientA, a, map[string]any{"seq": 1, "cursor": map[string]any{"x": 3, "y": 4}, "selected": []ID{sticky.ID}}))
	if code != 200 || pres.Presence == nil || len(*pres.Presence) != 2 {
		t.Fatal("presence A", code, pres)
	}
	if code, _ := call("a", "https://fixture.test", command("presence", clientA, a, map[string]any{"seq": 2})); code != 429 {
		t.Fatal("rate limit", code)
	}
	advance()
	code, pres = call("b", "https://fixture.test", command("presence", clientB, c, map[string]any{"seq": 1}))
	if code != 200 || pres.Presence == nil || (*pres.Presence)[0].Cursor == nil || (*pres.Presence)[0].Cursor.X != 3 {
		t.Fatal("presence B", code, pres)
	}
	advance()
	code, timer := call("a", "https://fixture.test", command("timer-start", clientA, a, map[string]any{"seq": 1, "durationSeconds": 60}))
	if code != 200 || timer.Timer == nil || timer.Timer.OwnerParticipant != a.Participant || timer.Timer.DurationSeconds != 60 {
		t.Fatal("timer start", code, timer)
	}
	advance()
	code, timer = call("a", "https://fixture.test", command("timer-start", clientA, a, map[string]any{"seq": 1, "durationSeconds": 60}))
	if code != 200 || timer.Timer == nil || timer.Timer.RemainingMS >= 60000 {
		t.Fatal("timer replay extended", code, timer)
	}
	advance()
	code, timer = call("b", "https://fixture.test", command("presence", clientB, c, map[string]any{"seq": 1}))
	if code != 200 || timer.Timer == nil || timer.Timer.OwnerParticipant != a.Participant {
		t.Fatal("timer not projected to current peer", code, timer)
	}
	advance()
	if code, _ = call("b", "https://fixture.test", command("timer-stop", clientB, c, map[string]any{"seq": 1})); code != 409 {
		t.Fatal("nonhost timer stop", code)
	}
	advance()
	// The predecessor presentation test explicitly tombstones shape 601.
	// Its rejected vote is a security regression, not a valid choice.
	badChoices := []ID{testID(601), sticky.ID}
	if code, _ := call("a", "https://fixture.test", command("voting-start", clientA, a, map[string]any{"seq": 1, "choices": badChoices})); code != 400 {
		t.Fatal("tombstoned vote choice accepted", code)
	}
	advance()
	choices := []ID{frame.ID, sticky.ID}
	code, vote := call("a", "https://fixture.test", command("voting-start", clientA, a, map[string]any{"seq": 1, "choices": choices}))
	if code != 200 || vote.Voting == nil || !vote.Voting.Open || vote.Voting.Results != nil {
		t.Fatal("vote start", code, vote)
	}
	round := vote.Voting.Round
	advance()
	code, vote = call("b", "https://fixture.test", command("voting-cast", clientB, c, map[string]any{"seq": 1, "round": round, "choice": sticky.ID}))
	if code != 200 || vote.Voting.OwnChoice != sticky.ID || vote.Voting.Results != nil {
		t.Fatal("private ballot", code, vote)
	}
	advance()
	code, vote = call("a", "https://fixture.test", command("presence", clientA, a, map[string]any{"seq": 1, "cursor": map[string]any{"x": 3, "y": 4}, "selected": []ID{sticky.ID}}))
	if code != 200 || vote.Voting == nil || vote.Voting.OwnChoice != "" || vote.Voting.Results != nil {
		t.Fatal("private host view", code, vote)
	}
	advance()
	code, _ = call("b", "https://fixture.test", command("voting-cast", clientB, c, map[string]any{"seq": 2, "round": round, "choice": frame.ID}))
	if code != 409 {
		t.Fatal("duplicate different ballot", code)
	}
	advance()
	code, vote = call("a", "https://fixture.test", command("voting-stop", clientA, a, map[string]any{"seq": 2, "round": round}))
	if code != 200 || vote.Voting == nil || vote.Voting.Open || len(vote.Voting.Results) != 2 || vote.Voting.Results[0] != (VotingTally{Choice: frame.ID, Count: 0}) || vote.Voting.Results[1] != (VotingTally{Choice: sticky.ID, Count: 1}) {
		t.Fatal("aggregate reveal", code, vote)
	}
	advance()
	code, present := call("a", "https://fixture.test", command("presenter-start", clientA, a, map[string]any{"seq": 1, "camera": map[string]any{"x": 10, "y": 20, "scale": 1}}))
	if code != 200 || present.Presenter == nil || present.Presenter.OwnerParticipant != a.Participant {
		t.Fatal("presenter start", code, present)
	}
	sessionID := present.Presenter.Session
	advance()
	code, present = call("a", "https://fixture.test", command("presence", clientA, a, map[string]any{"seq": 2, "presenter": map[string]any{"session": sessionID, "camera": map[string]any{"x": 40, "y": -30, "scale": 0.5}}}))
	if code != 200 || present.Presenter == nil || present.Presenter.Camera.X != 40 {
		t.Fatal("presenter camera", code, present)
	}
	advance()
	code, present = call("b", "https://fixture.test", command("presence", clientB, c, map[string]any{"seq": 1}))
	if code != 200 || present.Presenter == nil || present.Presenter.Camera.X != 40 || present.Presenter.Camera.Scale != 0.5 {
		t.Fatal("presenter peer projection", code, present)
	}
	advance()
	if code, _ = call("b", "https://fixture.test", command("presenter-stop", clientB, c, map[string]any{"seq": 1, "session": sessionID})); code != 409 {
		t.Fatal("nonowner stopped presenter", code)
	}
	advance()
	if code, _ = call("b", "https://fixture.test", command("acquire", clientA, a, map[string]any{"seq": 1, "targets": []ID{sticky.ID}})); code != 404 {
		t.Fatal("connection impersonation", code)
	}
	code, g := call("a", "https://fixture.test", command("acquire", clientA, a, map[string]any{"seq": 1, "targets": []ID{sticky.ID}}))
	if code != 200 || g.Grant == nil {
		t.Fatal("lease A", code, g)
	}
	code, _ = call("b", "https://fixture.test", command("acquire", clientB, c, map[string]any{"seq": 1, "targets": []ID{sticky.ID}}))
	if code != 409 {
		t.Fatal("contending lease accepted", code)
	}
	op := map[string]any{"protocol": 1, "boardId": b.ID, "generation": b.Generation, "baseSeq": b.Revision, "clientId": clientA, "opId": testID(812), "operations": []map[string]any{{"action": "update", "id": sticky.ID, "expectedRevision": sticky.Revision, "kind": "sticky", "geometry": map[string]any{"x": sticky.Geometry.X + 7, "y": sticky.Geometry.Y, "width": sticky.Geometry.Width, "height": sticky.Geometry.Height, "rotation": sticky.Geometry.Rotation}}}}
	apply := command("apply", clientA, a, map[string]any{"fence": g.Grant.Fence, "operation": op})
	// Actual deferred COMMIT waits while another request with same operation is
	// rejected by the bounded per-connection in-flight gate; after simulated lost
	// response, exact receipt-only retry returns original ACK and no second write.
	if _, e = pool.Exec(ctx, `CREATE FUNCTION fixture_wait_live_commit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_advisory_xact_lock(593028722); RETURN NULL; END $$; CREATE CONSTRAINT TRIGGER fixture_wait_live_commit AFTER INSERT ON phara_board_operation_targets DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN(NEW.object_id='10000000-0000-4000-8000-00000000025a') EXECUTE FUNCTION fixture_wait_live_commit();`); e != nil {
		t.Fatal(e)
	}
	holder, e := pool.Acquire(ctx)
	wantErr(t, e, nil)
	defer holder.Release()
	var pid int
	wantErr(t, holder.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid), nil)
	_, e = holder.Exec(ctx, `SELECT pg_advisory_lock(593028722)`)
	wantErr(t, e, nil)
	locked := true
	defer func() {
		if locked {
			_, _ = holder.Exec(context.Background(), `SELECT pg_advisory_unlock(593028722)`)
		}
	}()
	type result struct {
		code int
		body liveResult
	}
	done := make(chan result, 1)
	advance()
	go func() { code, r := call("a", "https://fixture.test", apply); done <- result{code, r} }()
	observed := false
	deadline := time.Now().Add(1800 * time.Millisecond)
	for time.Now().Before(deadline) {
		var blocked bool
		wantErr(t, pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE wait_event_type='Lock' AND $1=ANY(pg_blocking_pids(pid)))`, pid).Scan(&blocked), nil)
		if blocked {
			observed = true
			break
		}
		select {
		case r := <-done:
			t.Fatalf("HTTP apply returned before commit block: %+v", r)
		default:
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !observed {
		t.Fatal("HTTP real commit was not blocked")
	}
	advance()
	if code, _ = call("a", "https://fixture.test", apply); code != 429 {
		t.Fatal("parallel duplicate not bounded", code)
	}
	_, e = holder.Exec(ctx, `SELECT pg_advisory_unlock(593028722)`)
	wantErr(t, e, nil)
	locked = false
	var committed result
	select {
	case committed = <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("HTTP apply timeout")
	}
	if committed.code != 200 || committed.body.Ack == nil || committed.body.Ack.Seq != 11 {
		t.Fatal("HTTP commit", committed)
	}
	if _, e = pool.Exec(ctx, `DROP TRIGGER fixture_wait_live_commit ON phara_board_operation_targets`); e != nil {
		t.Fatal(e)
	}
	advance()
	apply["fence"] = 0
	code, replay := call("a", "https://fixture.test", apply)
	if code != 200 || !reflect.DeepEqual(replay.Ack, committed.body.Ack) {
		t.Fatal("receipt replay", code, replay)
	}
	var rev int64
	wantErr(t, pool.QueryRow(ctx, `SELECT revision FROM phara_visual_boards WHERE id=$1::uuid`, string(b.ID)).Scan(&rev), nil)
	if rev != 11 {
		t.Fatal("duplicate committed twice")
	}
	// Deactivation + deletion of synthetic session; another authorized poll
	// removes silent old participant and lease, then B acquires the same object.
	if _, e = pool.Exec(ctx, `UPDATE phara_accounts SET active=false WHERE id=1; DELETE FROM fixture_live_sessions WHERE account_id=1`); e != nil {
		t.Fatal(e)
	}
	advance()
	code, pres = call("b", "https://fixture.test", command("presence", clientB, c, map[string]any{"seq": 2}))
	if code != 200 || pres.Timer != nil || pres.Presenter != nil || pres.Presence == nil || len(*pres.Presence) != 1 || (*pres.Presence)[0].AccountID != bScope.AccountID {
		t.Fatal("deactivated peer projected", code, pres)
	}
	if code, _ = call("a", "https://fixture.test", apply); code != 401 {
		t.Fatal("deactivated session replay", code)
	}
	advance()
	code, newGrant := call("b", "https://fixture.test", command("acquire", clientB, c, map[string]any{"seq": 2, "targets": []ID{sticky.ID}}))
	if code != 200 || newGrant.Grant == nil || newGrant.Grant.Fence <= g.Grant.Fence {
		t.Fatal("revoked lease retained", code, newGrant)
	}
	advance()
	code, timer = call("b", "https://fixture.test", command("timer-start", clientB, c, map[string]any{"seq": 2, "durationSeconds": 60}))
	if code != 200 || timer.Timer == nil {
		t.Fatal("new host timer", code)
	}
	advance()
	code, present = call("b", "https://fixture.test", command("presenter-start", clientB, c, map[string]any{"seq": 2, "camera": map[string]any{"x": 0, "y": 0, "scale": 1}}))
	if code != 200 || present.Presenter == nil {
		t.Fatal("new presenter start", code)
	}
	if _, e = pool.Exec(ctx, `UPDATE fixture_members SET role='reader' WHERE account_id=7 AND space_id=1`); e != nil {
		t.Fatal(e)
	}
	advance()
	code, pres = call("b", "https://fixture.test", command("presence", clientB, c, map[string]any{"seq": 3}))
	if code != 200 || pres.Timer != nil || pres.Presenter != nil || pres.Presence == nil || len(*pres.Presence) != 1 {
		t.Fatal("reader lost presence", code, pres)
	}
	clock.Add((PresenceTTL + time.Second).Nanoseconds())
	if code, _ = call("b", "https://fixture.test", command("presence", clientB, c, map[string]any{"seq": 4})); code != 404 {
		t.Fatal("expired connection resurrected", code)
	}
	if _, e = pool.Exec(ctx, `UPDATE phara_accounts SET active=true WHERE id=1; UPDATE fixture_members SET role='editor' WHERE account_id=7 AND space_id=1`); e != nil {
		t.Fatal(e)
	}
	if code, _ = call("a", "https://fixture.test", aJoin); code != 401 {
		t.Fatal("old revoked session resurrected", code)
	}
	t.Log("actual draft HTTP two participant admission, bounded duplicate, exact receipt, peer deactivation/expiry PASS")
}

func TestLiveRootCreateWire(t *testing.T) {
	raw := `{"action":"create","boardId":"10000000-0000-4000-8000-000000000001","generation":1,"clientId":"10000000-0000-4000-8000-000000000002","connection":"10000000-0000-4000-8000-000000000003","participant":1,"operation":{"protocol":1,"boardId":"10000000-0000-4000-8000-000000000001","generation":1,"baseSeq":0,"clientId":"10000000-0000-4000-8000-000000000002","opId":"10000000-0000-4000-8000-000000000004","operations":[{"action":"create","id":"10000000-0000-4000-8000-000000000005","expectedRevision":0,"kind":"shape","geometry":{"x":0,"y":0,"width":80,"height":60,"rotation":0}}]}}`
	decode := func(s string) (liveWire, int) {
		r := httptest.NewRequest("POST", "https://fixture.test/live", strings.NewReader(s))
		r.Header.Set("Content-Type", "application/json")
		return decodeLive(httptest.NewRecorder(), r)
	}
	w, status := decode(raw)
	if status != 0 {
		t.Fatal(status)
	}
	req, e := w.Operation.domain(true)
	wantErr(t, e, nil)
	if len(req.Changes) != 1 || req.Changes[0].ParentID != "" || req.Changes[0].Action != Created {
		t.Fatal(req)
	}
	_, e = w.Operation.domain(false)
	wantErr(t, e, ErrInvalid)
	for _, bad := range []string{strings.Replace(raw, `"participant":1`, `"participant":1,"fence":0`, 1), strings.Replace(raw, `"participant":1`, `"participant":1,"seq":1`, 1)} {
		_, status = decode(bad)
		if status != 400 {
			t.Fatal("root create accepted transform fields", status)
		}
	}
	for _, bad := range []string{strings.Replace(raw, `"kind":"shape"`, `"kind":"shape","parentId":"10000000-0000-4000-8000-000000000006"`, 1), strings.Replace(raw, `"kind":"shape"`, `"kind":"group"`, 1), strings.Replace(raw, `"expectedRevision":0`, `"expectedRevision":1`, 1)} {
		w, status = decode(bad)
		if status != 0 {
			t.Fatal(status)
		}
		_, e = w.Operation.domain(true)
		wantErr(t, e, ErrInvalid)
	}
}

func TestLiveRootLabelWire(t *testing.T) {
	raw := `{"action":"label","boardId":"10000000-0000-4000-8000-000000000001","generation":1,"clientId":"10000000-0000-4000-8000-000000000002","connection":"10000000-0000-4000-8000-000000000003","participant":1,"fence":4,"labelOperation":{"protocol":1,"boardId":"10000000-0000-4000-8000-000000000001","generation":1,"baseSeq":1,"clientId":"10000000-0000-4000-8000-000000000002","opId":"10000000-0000-4000-8000-000000000004","objectId":"10000000-0000-4000-8000-000000000005","expectedRevision":1,"label":"literal <img>"}}`
	decode := func(s string) (liveWire, int) {
		r := httptest.NewRequest("POST", "https://fixture.test/live", strings.NewReader(s))
		r.Header.Set("Content-Type", "application/json")
		return decodeLive(httptest.NewRecorder(), r)
	}
	w, status := decode(raw)
	if status != 0 {
		t.Fatal(status)
	}
	q, e := w.LabelOperation.domain()
	wantErr(t, e, nil)
	if q.Label != "literal <img>" {
		t.Fatal(q)
	}
	for _, bad := range []string{strings.Replace(raw, `"label":"literal <img>"`, `"label":"literal <img>","color":"mint"`, 1), strings.Replace(raw, `"label":"literal <img>"`, `"label":"a","label":"b"`, 1)} {
		_, status = decode(bad)
		if status != 400 {
			t.Fatal("unexpected label fields accepted", status)
		}
	}
	for _, bad := range []string{strings.Replace(raw, `"label":"literal <img>"`, `"label":null`, 1), strings.Replace(raw, `"label":"literal <img>"`, `"label":"`+strings.Repeat("x", 501)+`"`, 1), strings.Replace(raw, `"label":"literal <img>"`, `"label":"bad\u0000"`, 1)} {
		w, status = decode(bad)
		if status != 0 {
			t.Fatal(status)
		}
		_, e = w.LabelOperation.domain()
		wantErr(t, e, ErrInvalid)
	}
}

func TestLiveRootDeleteWire(t *testing.T) {
	raw := `{"action":"delete-root","boardId":"10000000-0000-4000-8000-000000000001","generation":1,"clientId":"10000000-0000-4000-8000-000000000002","connection":"10000000-0000-4000-8000-000000000003","participant":1,"fence":4,"deleteOperation":{"protocol":1,"boardId":"10000000-0000-4000-8000-000000000001","generation":1,"baseSeq":1,"clientId":"10000000-0000-4000-8000-000000000002","opId":"10000000-0000-4000-8000-000000000004","objectId":"10000000-0000-4000-8000-000000000005","expectedRevision":1,"confirm":true}}`
	decode := func(s string) (liveWire, int) {
		r := httptest.NewRequest("POST", "https://fixture.test/live", strings.NewReader(s))
		r.Header.Set("Content-Type", "application/json")
		return decodeLive(httptest.NewRecorder(), r)
	}
	w, status := decode(raw)
	if status != 0 {
		t.Fatal(status)
	}
	q, e := w.DeleteOperation.domain()
	wantErr(t, e, nil)
	if !q.Confirm {
		t.Fatal(q)
	}
	for _, bad := range []string{strings.Replace(raw, `"confirm":true`, `"confirm":true,"cascade":true`, 1), strings.Replace(raw, `"confirm":true`, `"confirm":true,"confirm":true`, 1)} {
		_, status = decode(bad)
		if status != 400 {
			t.Fatal("delete cascade/duplicate allowed", status)
		}
	}
	for _, bad := range []string{strings.Replace(raw, `"confirm":true`, `"confirm":false`, 1), strings.Replace(raw, `"confirm":true`, `"confirm":null`, 1)} {
		w, status = decode(bad)
		if status != 0 {
			t.Fatal(status)
		}
		_, e = w.DeleteOperation.domain()
		wantErr(t, e, ErrInvalid)
	}
}
