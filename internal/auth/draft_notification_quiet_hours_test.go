package auth

// Deliberately test-only: neither the schema nor these handlers are registered.
import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const draftQuietHoursRoute = "/api/auth/personal/notification-quiet-hours"

var draftQuietZone = regexp.MustCompile(`^(UTC|[A-Za-z][A-Za-z0-9_+-]*(/[A-Za-z][A-Za-z0-9_+-]*)+)$`)
var draftQuietConflict = errors.New("quiet-hours-conflict")
var draftQuietLocked = errors.New("quiet-hours-mandatory")
var draftQuietInvalid = errors.New("quiet-hours-invalid")

type draftQuietSchedule struct {
	Enabled bool   `json:"enabled"`
	Zone    string `json:"zone"`
	Start   int    `json:"startMinute"`
	End     int    `json:"endMinute"`
}

func draftQuietDisabled() draftQuietSchedule { return draftQuietSchedule{Zone: "UTC"} }
func (q draftQuietSchedule) valid() bool {
	if !q.Enabled {
		return q == draftQuietDisabled()
	}
	if q.Start < 0 || q.Start >= 1440 || q.End < 0 || q.End >= 1440 || q.Start == q.End || len(q.Zone) > 64 || !draftQuietZone.MatchString(q.Zone) {
		return false
	}
	_, err := time.LoadLocation(q.Zone)
	return err == nil
}

// Wall-clock rule: a spring-forward nonexistent minute never occurs; both
// occurrences of an autumn repeated minute receive the same decision.
func (q draftQuietSchedule) quietAt(now time.Time) (bool, error) {
	if !q.valid() {
		return false, draftQuietInvalid
	}
	if !q.Enabled {
		return false, nil
	}
	zone, err := time.LoadLocation(q.Zone)
	if err != nil {
		return false, err
	}
	local := now.In(zone)
	minute := local.Hour()*60 + local.Minute()
	if q.Start < q.End {
		return minute >= q.Start && minute < q.End, nil
	}
	return minute >= q.Start || minute < q.End, nil
}

type draftQuietPolicy struct {
	Version   int64              `json:"version"`
	Mandatory bool               `json:"mandatory"`
	Schedule  draftQuietSchedule `json:"schedule"`
}
type draftQuietOwn struct {
	Version  int64               `json:"version"`
	Schedule *draftQuietSchedule `json:"schedule"`
}
type draftQuietSnapshot struct {
	AccountID int64              `json:"accountId"`
	Policy    draftQuietPolicy   `json:"policy"`
	Own       draftQuietOwn      `json:"own"`
	Effective draftQuietSchedule `json:"effective"`
	Source    string             `json:"source"`
}
type draftQuietInput struct {
	Version       int64
	PolicyVersion int64
	Schedule      *draftQuietSchedule
}

func draftQuietEffective(account int64, policy draftQuietPolicy, own draftQuietOwn) (draftQuietSnapshot, error) {
	if account <= 0 || policy.Version <= 0 || own.Version < 0 || !policy.Schedule.valid() || (own.Schedule != nil && (!own.Schedule.valid() || own.Version == 0)) {
		return draftQuietSnapshot{}, draftQuietInvalid
	}
	out := draftQuietSnapshot{AccountID: account, Policy: policy, Own: own, Effective: policy.Schedule, Source: "default"}
	if policy.Mandatory {
		out.Source = "mandatory"
	} else if own.Schedule != nil {
		out.Source = "personal"
		out.Effective = *own.Schedule
	}
	return out, nil
}

// Reject duplicate and unknown keys, missing fields, any trailing JSON, and
// noncanonical values before using a request. No account/server/target in body.
func draftQuietObject(raw []byte, keys ...string) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	first, e := d.Token()
	if e != nil || first != json.Delim('{') {
		return nil, draftQuietInvalid
	}
	allowed := map[string]bool{}
	for _, k := range keys {
		allowed[k] = true
	}
	out := map[string]json.RawMessage{}
	for d.More() {
		t, e := d.Token()
		k, ok := t.(string)
		if e != nil || !ok || !allowed[k] || out[k] != nil {
			return nil, draftQuietInvalid
		}
		var v json.RawMessage
		if d.Decode(&v) != nil {
			return nil, draftQuietInvalid
		}
		out[k] = v
	}
	end, e := d.Token()
	if e != nil || end != json.Delim('}') || len(out) != len(keys) || d.Decode(new(any)) != io.EOF {
		return nil, draftQuietInvalid
	}
	return out, nil
}
func draftQuietNumber(raw json.RawMessage, dst *int64) bool {
	return len(raw) > 0 && raw[0] != 'n' && json.Unmarshal(raw, dst) == nil
}
func draftQuietParse(raw []byte) (draftQuietInput, error) {
	var in draftQuietInput
	obj, e := draftQuietObject(raw, "version", "policyVersion", "schedule")
	if e != nil || !draftQuietNumber(obj["version"], &in.Version) || !draftQuietNumber(obj["policyVersion"], &in.PolicyVersion) || in.Version < 0 || in.PolicyVersion <= 0 {
		return in, draftQuietInvalid
	}
	if bytes.Equal(bytes.TrimSpace(obj["schedule"]), []byte("null")) {
		return in, nil
	}
	fields, e := draftQuietObject(obj["schedule"], "enabled", "zone", "startMinute", "endMinute")
	if e != nil {
		return in, e
	}
	for _, v := range fields {
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return in, draftQuietInvalid
		}
	}
	var q draftQuietSchedule
	if json.Unmarshal(obj["schedule"], &q) != nil || !q.valid() {
		return in, draftQuietInvalid
	}
	in.Schedule = &q
	return in, nil
}
func draftQuietCheckCAS(current draftQuietSnapshot, in draftQuietInput) error {
	if in.Version != current.Own.Version || in.PolicyVersion != current.Policy.Version {
		return draftQuietConflict
	}
	if current.Policy.Mandatory {
		return draftQuietLocked
	}
	if in.Schedule != nil && !in.Schedule.valid() {
		return draftQuietInvalid
	}
	return nil
}
func draftQuietRead(ctx context.Context, tx pgx.Tx, account int64) (draftQuietSnapshot, error) {
	var policy draftQuietPolicy
	var own draftQuietOwn
	var overridden bool
	var choice draftQuietSchedule
	err := tx.QueryRow(ctx, `SELECT version,mandatory,enabled,zone,start_minute,end_minute FROM phara_draft_notification_quiet_policy WHERE singleton FOR SHARE`).Scan(&policy.Version, &policy.Mandatory, &policy.Schedule.Enabled, &policy.Schedule.Zone, &policy.Schedule.Start, &policy.Schedule.End)
	if errors.Is(err, pgx.ErrNoRows) {
		return draftQuietSnapshot{}, draftQuietInvalid
	}
	if err != nil {
		return draftQuietSnapshot{}, err
	}
	err = tx.QueryRow(ctx, `SELECT version,overridden,enabled,zone,start_minute,end_minute FROM phara_draft_notification_quiet_preferences WHERE account_id=$1`, account).Scan(&own.Version, &overridden, &choice.Enabled, &choice.Zone, &choice.Start, &choice.End)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return draftQuietSnapshot{}, err
	}
	if overridden {
		own.Schedule = &choice
	}
	return draftQuietEffective(account, policy, own)
}
func (s *Service) draftQuietHours(w http.ResponseWriter, r *http.Request) {
	bound := ownCurrentSessionActor(r.Header.Values("X-Phara-Account"))
	if bound == 0 {
		invalidCredentials(w)
		return
	}
	if r.URL.RawQuery != "" {
		respond(w, 400, map[string]string{"error": "quiet-hours-query"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if account.ID != bound {
		invalidCredentials(w)
		return
	}
	var input *draftQuietInput
	if r.Method == http.MethodPut {
		var raw json.RawMessage
		if !readJSON(w, r, &raw, 1024) {
			return
		}
		in, err := draftQuietParse(raw)
		if err != nil {
			respond(w, 400, map[string]string{"error": "quiet-hours-invalid"})
			return
		}
		input = &in
	}
	var out draftQuietSnapshot
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Read only the already verified active human/current session, under a
		// transaction fence. No session/account changes are performed. Serialize
		// per-actor preference writes by locking this account; policy shared-lock
		// serializes with a future policy writer. The exact server DB is the scope.
		var id int64
		err := tx.QueryRow(ctx, `SELECT a.id FROM phara_accounts a JOIN phara_web_sessions w ON w.account_id=a.id WHERE a.id=$1 AND w.token_hash=$2 AND w.expires_at>$3 AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) FOR UPDATE OF a FOR SHARE OF w`, account.ID, hashToken(s.cookieToken(r, "phara_session")), s.now().UTC()).Scan(&id)
		if err != nil {
			return err
		}
		current, err := draftQuietRead(ctx, tx, id)
		if err != nil {
			return err
		}
		out = current
		if input == nil {
			return nil
		}
		if err = draftQuietCheckCAS(current, *input); err != nil {
			return err
		}
		q := draftQuietDisabled()
		if input.Schedule != nil {
			q = *input.Schedule
		}
		var version int64
		err = tx.QueryRow(ctx, `INSERT INTO phara_draft_notification_quiet_preferences(account_id,version,overridden,enabled,zone,start_minute,end_minute) VALUES($1,1,$2,$3,$4,$5,$6) ON CONFLICT(account_id) DO UPDATE SET version=phara_draft_notification_quiet_preferences.version+1,overridden=excluded.overridden,enabled=excluded.enabled,zone=excluded.zone,start_minute=excluded.start_minute,end_minute=excluded.end_minute RETURNING version`, id, input.Schedule != nil, q.Enabled, q.Zone, q.Start, q.End).Scan(&version)
		if err != nil {
			return err
		}
		out, err = draftQuietEffective(id, current.Policy, draftQuietOwn{Version: version, Schedule: input.Schedule})
		return err
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		invalidCredentials(w)
	case errors.Is(err, draftQuietConflict):
		respond(w, 409, map[string]string{"error": "quiet-hours-conflict"})
	case errors.Is(err, draftQuietLocked):
		respond(w, 409, map[string]string{"error": "quiet-hours-mandatory"})
	case err != nil:
		internalError(w, err)
	default:
		respond(w, 200, out)
	}
}

func TestDraftQuietHoursWallClockAndPolicy(t *testing.T) {
	q := draftQuietSchedule{true, "America/New_York", 60, 120}
	for _, sample := range []struct {
		utc   string
		quiet bool
	}{{"2026-03-08T05:59:00Z", false}, {"2026-03-08T06:00:00Z", true}, {"2026-03-08T06:59:59Z", true}, {"2026-03-08T07:00:00Z", false}, {"2026-11-01T05:30:00Z", true}, {"2026-11-01T06:30:00Z", true}, {"2026-11-01T07:00:00Z", false}} {
		stamp, e := time.Parse(time.RFC3339, sample.utc)
		if e != nil {
			t.Fatal(e)
		}
		got, e := q.quietAt(stamp)
		if e != nil || got != sample.quiet {
			t.Fatalf("DST decision %s = %v", sample.utc, got)
		}
	}
	overnight := draftQuietSchedule{true, "UTC", 1320, 420}
	for _, sample := range []struct {
		hour  int
		quiet bool
	}{{21, false}, {22, true}, {0, true}, {6, true}, {7, false}} {
		stamp := time.Date(2026, 1, 1, sample.hour, 0, 0, 0, time.UTC)
		got, e := overnight.quietAt(stamp)
		if e != nil || got != sample.quiet {
			t.Fatal("wrong overnight boundary")
		}
	}
	for _, invalid := range []draftQuietSchedule{{true, "Local", 1, 2}, {true, "../UTC", 1, 2}, {true, "America/Not_A_Zone", 1, 2}, {true, "UTC", 1, 1}, {true, "UTC", -1, 2}, {false, "UTC", 1, 2}} {
		if invalid.valid() {
			t.Fatal("invalid schedule accepted")
		}
	}
	policy := draftQuietPolicy{Version: 1, Schedule: overnight}
	own := draftQuietOwn{Version: 3, Schedule: &q}
	got, e := draftQuietEffective(7, policy, own)
	if e != nil || got.Source != "personal" || got.Effective != q {
		t.Fatal("personal precedence")
	}
	policy.Mandatory = true
	got, e = draftQuietEffective(7, policy, own)
	if e != nil || got.Source != "mandatory" || got.Effective != overnight || got.Own.Schedule == nil || *got.Own.Schedule != q {
		t.Fatal("mandatory precedence or lost personal choice")
	}
	if !errors.Is(draftQuietCheckCAS(got, draftQuietInput{3, 1, nil}), draftQuietLocked) {
		t.Fatal("mandatory policy must not accept personal writes")
	}
	if !errors.Is(draftQuietCheckCAS(got, draftQuietInput{3, 2, nil}), draftQuietConflict) {
		t.Fatal("stale policy must conflict")
	}
	policy.Mandatory = false
	got, e = draftQuietEffective(7, policy, draftQuietOwn{Version: 4})
	if e != nil || got.Source != "default" || got.Effective != overnight {
		t.Fatal("reset fallback")
	}
}
func TestDraftQuietHoursStrictRequestUnregistered(t *testing.T) {
	for _, raw := range []string{`{"version":0,"policyVersion":1,"schedule":null}`, `{"version":0,"policyVersion":1,"schedule":{"enabled":true,"zone":"Asia/Tokyo","startMinute":1320,"endMinute":420}}`} {
		if _, e := draftQuietParse([]byte(raw)); e != nil {
			t.Fatal(e)
		}
	}
	for _, raw := range []string{`{"version":0,"version":1,"policyVersion":1,"schedule":null}`, `{"version":0,"policyVersion":1,"schedule":null,"accountId":7}`, `{"version":0,"policyVersion":null,"schedule":null}`, `{"version":0,"policyVersion":1}`, `{"version":0,"policyVersion":1,"schedule":{"enabled":true,"enabled":false,"zone":"UTC","startMinute":1,"endMinute":2}}`, `{"version":0,"policyVersion":1,"schedule":{"enabled":true,"zone":"UTC","startMinute":null,"endMinute":2}}`, `{"version":0,"policyVersion":1,"schedule":{"enabled":false,"zone":"UTC","startMinute":1,"endMinute":2}}`, `{"version":0,"policyVersion":1,"schedule":null} {}`} {
		if _, e := draftQuietParse([]byte(raw)); e == nil {
			t.Fatal("invalid request accepted")
		}
	}
	mux := http.NewServeMux()
	(&Service{}).Register(mux)
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		_, p := mux.Handler(httptest.NewRequest(method, draftQuietHoursRoute, nil))
		if p != "" {
			t.Fatal("draft unexpectedly reachable in production mux")
		}
	}
}
func TestDraftQuietHoursPostgres(t *testing.T) {
	dsn := os.Getenv("PHARA_TEST_QUIET_HOURS_DRAFT_URL")
	if dsn == "" {
		t.Skip("requires fresh migrated disposable PostgreSQL fixture")
	}
	cfg, e := pgxpool.ParseConfig(dsn)
	if e != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != "phara_quiet_hours_fixture" || len(cfg.ConnConfig.Fallbacks) != 0 {
		t.Fatal("not exact isolated quiet-hours draft fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	db, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal("synthetic database unavailable")
	}
	defer db.Close()
	var empty bool
	if e = db.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM phara_accounts)`).Scan(&empty); e != nil || !empty {
		t.Fatal("quiet-hours draft requires empty fresh database")
	}
	schema, e := os.ReadFile("../../docs/drafts-notification-quiet-hours.sql")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(ctx, string(schema)); e != nil {
		t.Fatal(e)
	}
	type actor struct {
		id     int64
		cookie string
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	create := func(email string) actor {
		var a actor
		if e = db.QueryRow(ctx, `INSERT INTO phara_accounts(email,activated_at,totp_secret) VALUES($1,$2,'') RETURNING id`, email, now).Scan(&a.id); e != nil {
			t.Fatal(e)
		}
		token, digest := newToken()
		a.cookie = token
		if _, e = db.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at) VALUES($1,$2,$3)`, digest, a.id, now.Add(time.Hour)); e != nil {
			t.Fatal(e)
		}
		return a
	}
	a, b := create("quiet-hours-a@example.test"), create("quiet-hours-b@example.test")
	s, e := New(db, "http://127.0.0.1:18080", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if e != nil {
		t.Fatal(e)
	}
	s.now = func() time.Time { return now }
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+draftQuietHoursRoute, s.draftQuietHours)
	mux.HandleFunc("PUT "+draftQuietHoursRoute, s.sameOrigin(s.draftQuietHours))
	send := func(who actor, method, raw string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, draftQuietHoursRoute, bytes.NewBufferString(raw))
		req.Header.Set("X-Phara-Account", strconv.FormatInt(who.id, 10))
		req.AddCookie(&http.Cookie{Name: "phara_session", Value: who.cookie})
		if method == http.MethodPut {
			req.Header.Set("Origin", "http://127.0.0.1:18080")
			req.Header.Set("Content-Type", "application/json")
		}
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}
	call := func(who actor, method, raw string, want int) draftQuietSnapshot {
		res := send(who, method, raw)
		if res.Code != want || res.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected draft quiet-hours response %d", res.Code)
		}
		var out draftQuietSnapshot
		if want == 200 {
			if json.Unmarshal(res.Body.Bytes(), &out) != nil || out.AccountID != who.id {
				t.Fatal("wrong own scope")
			}
		}
		return out
	}
	initial := call(a, "GET", "", 200)
	if initial.Own.Version != 0 || initial.Source != "default" || initial.Effective.Enabled {
		t.Fatal("wrong default")
	}
	choice := `{"enabled":true,"zone":"Asia/Tokyo","startMinute":1320,"endMinute":420}`
	saved := call(a, "PUT", `{"version":0,"policyVersion":1,"schedule":`+choice+`}`, 200)
	if saved.Own.Version != 1 || saved.Source != "personal" || !saved.Effective.Enabled {
		t.Fatal("wrong saved preference")
	}
	foreign := call(b, "GET", "", 200)
	if foreign.Own.Version != 0 || foreign.Effective.Enabled {
		t.Fatal("another account's preference affected")
	}
	call(a, "PUT", `{"version":0,"policyVersion":1,"schedule":null}`, 409)
	// Only the isolated fixture owner creates policy changes. No admin write
	// handler is included: future admin policy mutation needs a reviewed audit/
	// step-up contract. The draft personal API cannot mutate server defaults.
	if _, e = db.Exec(ctx, `UPDATE phara_draft_notification_quiet_policy SET version=2,mandatory=true,enabled=true,zone='UTC',start_minute=60,end_minute=120 WHERE singleton`); e != nil {
		t.Fatal(e)
	}
	call(a, "PUT", `{"version":1,"policyVersion":1,"schedule":null}`, 409)
	locked := call(a, "GET", "", 200)
	if locked.Source != "mandatory" || locked.Effective.Zone != "UTC" || locked.Own.Schedule == nil || locked.Own.Schedule.Zone != "Asia/Tokyo" {
		t.Fatal("mandatory policy erased choice or not effective")
	}
	call(a, "PUT", `{"version":1,"policyVersion":2,"schedule":null}`, 409)
	if _, e = db.Exec(ctx, `UPDATE phara_draft_notification_quiet_policy SET version=3,mandatory=false WHERE singleton`); e != nil {
		t.Fatal(e)
	}
	reset := call(a, "PUT", `{"version":1,"policyVersion":3,"schedule":null}`, 200)
	if reset.Own.Version != 2 || reset.Own.Schedule != nil || reset.Source != "default" || reset.Effective.Zone != "UTC" {
		t.Fatal("wrong reset fallback or version ABA")
	}
	call(a, "PUT", `{"version":1,"policyVersion":3,"schedule":`+choice+`}`, 409)
	// Two ordinary concurrent saves for the same authorized actor must have
	// exactly one winner; the second request sees the committed version.
	ready := make(chan struct{})
	codes := make(chan int, 2)
	for _, body := range []string{`{"version":2,"policyVersion":3,"schedule":` + choice + `}`, `{"version":2,"policyVersion":3,"schedule":{"enabled":false,"zone":"UTC","startMinute":0,"endMinute":0}}`} {
		go func(body string) { <-ready; codes <- send(a, "PUT", body).Code }(body)
	}
	close(ready)
	first, second := <-codes, <-codes
	if !(first == 200 && second == 409 || first == 409 && second == 200) {
		t.Fatalf("concurrent CAS statuses %d %d", first, second)
	}
	if got := call(a, "GET", "", 200); got.Own.Version != 3 || got.Source != "personal" {
		t.Fatal("wrong concurrent CAS result")
	}
	t.Log("concurrent own-preference CAS: exactly one committed write and one stale conflict")
	if got := call(b, "GET", "", 200); got.Own.Version != 0 || got.Source != "default" {
		t.Fatal("other actor changed")
	}
}
