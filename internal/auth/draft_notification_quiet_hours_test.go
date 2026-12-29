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
	"reflect"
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
	validAdmin := `{"version":1,"mandatory":false,"schedule":{"enabled":false,"zone":"UTC","startMinute":0,"endMinute":0}}`
	if _, e := draftQuietAdminInput([]byte(validAdmin)); e != nil {
		t.Fatal("valid ordinary admin request rejected")
	}
	for _, raw := range []string{`{"version":1,"mandatory":null,"schedule":{"enabled":false,"zone":"UTC","startMinute":0,"endMinute":0}}`, `{"version":1,"mandatory":false,"mandatory":true,"schedule":{"enabled":false,"zone":"UTC","startMinute":0,"endMinute":0}}`, `{"version":1,"mandatory":false,"schedule":null}`, `{"version":1,"mandatory":false,"schedule":{"enabled":false,"zone":"UTC","startMinute":0,"endMinute":0},"accountId":7}`} {
		if _, e := draftQuietAdminInput([]byte(raw)); e == nil {
			t.Fatal("invalid admin policy input accepted")
		}
	}
	mux := http.NewServeMux()
	(&Service{}).Register(mux)
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		_, p := mux.Handler(httptest.NewRequest(method, draftQuietHoursRoute, nil))
		if p != "" {
			t.Fatal("draft unexpectedly reachable in production mux")
		}
		_, p = mux.Handler(httptest.NewRequest(method, draftQuietAdminRoute, nil))
		if p != "" {
			t.Fatal("admin draft unexpectedly registered")
		}
	}
}

// The actual schema admits just one server admin; each request still needs
// an independently verified current MFA session. Mandatory policy writes are
// deliberately not implemented: there is no real fresh step-up contract yet.
const draftQuietAdminRoute = "/api/auth/admin/notification-quiet-hours-default"
const draftQuietAuditAction = "settings.notification-quiet-hours-default"

var draftQuietStepUp = errors.New("quiet-hours-step-up-required")
var draftQuietAdminDenied = errors.New("quiet-hours-admin-denied")

func draftQuietAdminInput(raw []byte) (draftQuietPolicy, error) {
	var out draftQuietPolicy
	obj, e := draftQuietObject(raw, "version", "mandatory", "schedule")
	if e != nil || !draftQuietNumber(obj["version"], &out.Version) || out.Version <= 0 || bytes.Equal(bytes.TrimSpace(obj["mandatory"]), []byte("null")) || json.Unmarshal(obj["mandatory"], &out.Mandatory) != nil {
		return out, draftQuietInvalid
	}
	fields, e := draftQuietObject(obj["schedule"], "enabled", "zone", "startMinute", "endMinute")
	if e != nil {
		return out, e
	}
	for _, v := range fields {
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return out, draftQuietInvalid
		}
	}
	if json.Unmarshal(obj["schedule"], &out.Schedule) != nil || !out.Schedule.valid() {
		return out, draftQuietInvalid
	}
	return out, nil
}
func (s *Service) draftQuietAdmin(w http.ResponseWriter, r *http.Request) {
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
	account, ok := s.requireAdminAccount(w, r)
	if !ok {
		return
	}
	if account.ID != bound {
		invalidCredentials(w)
		return
	}
	var input *draftQuietPolicy
	if r.Method == http.MethodPut {
		var raw json.RawMessage
		if !readJSON(w, r, &raw, 1024) {
			return
		}
		p, e := draftQuietAdminInput(raw)
		if e != nil {
			respond(w, 400, map[string]string{"error": "quiet-hours-invalid"})
			return
		}
		input = &p
	}
	var out draftQuietPolicy
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Recheck the exact own session and actual global role + MFA in the same
		// transaction as the default update and metadata-only audit. No role or
		// session mutation. Lock order matches the personal policy reader.
		var id int64
		var admin bool
		e := tx.QueryRow(ctx, `SELECT a.id,a.is_first_admin AND w.mfa_verified FROM phara_accounts a JOIN phara_web_sessions w ON w.account_id=a.id WHERE a.id=$1 AND w.token_hash=$2 AND w.expires_at>$3 AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) FOR UPDATE OF a FOR SHARE OF w`, account.ID, hashToken(s.cookieToken(r, "phara_session")), s.now().UTC()).Scan(&id, &admin)
		if e != nil {
			return e
		}
		if !admin {
			return draftQuietAdminDenied
		}
		query := `SELECT version,mandatory,enabled,zone,start_minute,end_minute FROM phara_draft_notification_quiet_policy WHERE singleton FOR SHARE`
		if input != nil {
			query = `SELECT version,mandatory,enabled,zone,start_minute,end_minute FROM phara_draft_notification_quiet_policy WHERE singleton FOR UPDATE`
		}
		e = tx.QueryRow(ctx, query).Scan(&out.Version, &out.Mandatory, &out.Schedule.Enabled, &out.Schedule.Zone, &out.Schedule.Start, &out.Schedule.End)
		if errors.Is(e, pgx.ErrNoRows) {
			return draftQuietInvalid
		}
		if e != nil {
			return e
		}
		if out.Version <= 0 || !out.Schedule.valid() {
			return draftQuietInvalid
		}
		if input == nil {
			return nil
		}
		if input.Version != out.Version {
			return draftQuietConflict
		}
		if input.Mandatory || out.Mandatory {
			return draftQuietStepUp
		}
		e = tx.QueryRow(ctx, `UPDATE phara_draft_notification_quiet_policy SET version=version+1,enabled=$1,zone=$2,start_minute=$3,end_minute=$4 WHERE singleton AND version=$5 AND NOT mandatory RETURNING version`, input.Schedule.Enabled, input.Schedule.Zone, input.Schedule.Start, input.Schedule.End, input.Version).Scan(&out.Version)
		if e != nil {
			return e
		}
		out.Schedule = input.Schedule
		return recordAudit(ctx, tx, s.now(), auditEvent{actor: id, action: draftQuietAuditAction, origin: "web"})
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		invalidCredentials(w)
	case errors.Is(err, draftQuietAdminDenied):
		forbiddenAdmin(w)
	case errors.Is(err, draftQuietConflict):
		respond(w, 409, map[string]string{"error": "quiet-hours-conflict"})
	case errors.Is(err, draftQuietStepUp):
		respond(w, 409, map[string]string{"error": "quiet-hours-step-up-required"})
	case err != nil:
		internalError(w, err)
	default:
		respond(w, 200, out)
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
	beforeA, beforeB := call(a, "GET", "", 200), call(b, "GET", "", 200)
	testDraftQuietAdminDefault(t, ctx, db, s, now, b.id, b.cookie)
	afterA, afterB := call(a, "GET", "", 200), call(b, "GET", "", 200)
	if !reflect.DeepEqual(beforeA.Own, afterA.Own) || !reflect.DeepEqual(beforeB.Own, afterB.Own) {
		t.Fatal("admin default changed personal choices")
	}
	testDraftQuietProjection(t, ctx, db, now, a.id, b.id, a.cookie, b.cookie)
	testDraftQuietDispatchFixture(t, ctx, db)
	testDraftQuietOwnerLinearization(t, ctx, db)
	testDraftQuietFreshStepUp(t, ctx, db)
}

func testDraftQuietAdminDefault(t *testing.T, ctx context.Context, db *pgxpool.Pool, s *Service, now time.Time, memberID int64, memberCookie string) {
	// The production schema restricts is_first_admin to exactly one account.
	// Use two independently valid MFA-backed sessions of that one real admin.
	var adminID int64
	if e := db.QueryRow(ctx, `INSERT INTO phara_accounts(email,activated_at,totp_secret,is_first_admin) VALUES('quiet-hours-admin@example.test',$1,'',true) RETURNING id`, now).Scan(&adminID); e != nil {
		t.Fatal(e)
	}
	session := func(mfa bool) string {
		cookie, digest := newToken()
		if _, e := db.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,$3,$4)`, digest, adminID, now.Add(time.Hour), mfa); e != nil {
			t.Fatal(e)
		}
		return cookie
	}
	adminA, adminB, noMFA := session(true), session(true), session(false)
	if _, e := db.Exec(ctx, `INSERT INTO phara_spaces(name,owner_id) VALUES('quiet-hours-synthetic-space',$1)`, memberID); e != nil {
		t.Fatal(e)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+draftQuietAdminRoute, s.draftQuietAdmin)
	mux.HandleFunc("PUT "+draftQuietAdminRoute, s.sameOrigin(s.draftQuietAdmin))
	send := func(account int64, cookie, method, raw string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, draftQuietAdminRoute, bytes.NewBufferString(raw))
		req.Header.Set("X-Phara-Account", strconv.FormatInt(account, 10))
		req.AddCookie(&http.Cookie{Name: "phara_session", Value: cookie})
		if method == http.MethodPut {
			req.Header.Set("Origin", "http://127.0.0.1:18080")
			req.Header.Set("Content-Type", "application/json")
		}
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}
	call := func(account int64, cookie, method, raw string, want int) draftQuietPolicy {
		res := send(account, cookie, method, raw)
		if res.Code != want || res.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected admin default response %d", res.Code)
		}
		var out draftQuietPolicy
		if want == 200 {
			if json.Unmarshal(res.Body.Bytes(), &out) != nil {
				t.Fatal("invalid policy response")
			}
		}
		return out
	}
	initial := call(adminID, adminA, "GET", "", 200)
	if initial.Version != 3 || initial.Mandatory {
		t.Fatal("wrong initial policy")
	}
	other := call(adminID, adminB, "GET", "", 200)
	if other != initial {
		t.Fatal("two admin clients see different policy")
	}
	call(memberID, memberCookie, "GET", "", 403)
	call(adminID, noMFA, "GET", "", 403)
	payload := `{"version":3,"mandatory":false,"schedule":{"enabled":true,"zone":"Asia/Tokyo","startMinute":1,"endMinute":2}}`
	call(memberID, memberCookie, "PUT", payload, 403)
	call(adminID, noMFA, "PUT", payload, 403)
	// The two independently authenticated clients race the same version; only
	// the successful change must have a metadata-only audit row.
	ready := make(chan struct{})
	codes := make(chan int, 2)
	for _, cookie := range []string{adminA, adminB} {
		go func(cookie string) { <-ready; codes <- send(adminID, cookie, "PUT", payload).Code }(cookie)
	}
	close(ready)
	first, second := <-codes, <-codes
	if !(first == 200 && second == 409 || first == 409 && second == 200) {
		t.Fatalf("admin default concurrent statuses %d %d", first, second)
	}
	saved := call(adminID, adminB, "GET", "", 200)
	if saved.Version != 4 || saved.Mandatory || saved.Schedule.Zone != "Asia/Tokyo" {
		t.Fatal("wrong saved default")
	}
	call(adminID, adminA, "PUT", payload, 409)
	// Mandatory change is rejected even with a valid MFA session. A fixture-only
	// seeded mandatory policy cannot be relaxed through the ordinary writer.
	mandatory := `{"version":4,"mandatory":true,"schedule":{"enabled":false,"zone":"UTC","startMinute":0,"endMinute":0}}`
	res := send(adminID, adminA, "PUT", mandatory)
	if res.Code != 409 || !bytes.Contains(res.Body.Bytes(), []byte("quiet-hours-step-up-required")) {
		t.Fatal("mandatory change not blocked")
	}
	if latest := call(adminID, adminB, "GET", "", 200); latest != saved {
		t.Fatal("blocked mandatory changed policy")
	}
	if _, e := db.Exec(ctx, `UPDATE phara_draft_notification_quiet_policy SET mandatory=true,version=5 WHERE singleton`); e != nil {
		t.Fatal(e)
	}
	blocked := send(adminID, adminB, "PUT", `{"version":5,"mandatory":false,"schedule":{"enabled":false,"zone":"UTC","startMinute":0,"endMinute":0}}`)
	if blocked.Code != 409 || !bytes.Contains(blocked.Body.Bytes(), []byte("quiet-hours-step-up-required")) {
		t.Fatal("mandatory relaxation not blocked")
	}
	if latest := call(adminID, adminA, "GET", "", 200); !latest.Mandatory || latest.Version != 5 || latest.Schedule != saved.Schedule {
		t.Fatal("blocked relaxation changed policy")
	}
	var auditCount, metadataCount int
	if e := db.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE actor_id=$1 AND origin='web' AND outcome='success' AND space_id IS NULL AND object_kind IS NULL AND object_id IS NULL AND related_id IS NULL AND role IS NULL AND window_start IS NULL) FROM phara_audit_events WHERE action=$2`, adminID, draftQuietAuditAction).Scan(&auditCount, &metadataCount); e != nil || auditCount != 1 || metadataCount != 1 {
		t.Fatal("policy commit/audit mismatch")
	}
	t.Log("admin default CAS: two genuine MFA sessions, one commit and one conflict, nonadmin and mandatory denied, metadata-only audit atomic")
}
