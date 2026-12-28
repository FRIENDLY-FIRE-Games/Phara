package auth

// Optional extended profile. The production registrar is gated and defaults off.
import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/text/unicode/norm"
	"phara/internal/settings"
)

const draftProfilePath = "/api/auth/profile-details"
const maxDraftProfileVersion = int64(9007199254740991)

var errDraftProfileAuth = errors.New("profile details session invalid")
var errDraftProfileFields = errors.New("profile details invalid")
var draftPhone = regexp.MustCompile(`^\+?[0-9][0-9 ()-]*[0-9]$`)
var draftMessenger = regexp.MustCompile(`^(Telegram|Mattermost|Discord|Phara): @[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// Deliberately separate account-only and member DTOs. Neither includes login
// email, avatar/handle, ACL/team membership, tokens, or presence telemetry.
type draftPublicProfileDetails struct {
	AccountID     int64  `json:"accountId"`
	Title         string `json:"title"`
	Team          string `json:"team"`
	Bio           string `json:"bio"`
	Timezone      string `json:"timezone"`
	Status        string `json:"status"`
	Availability  string `json:"availability"`
	WorkEmail     string `json:"workEmail,omitempty"`
	WorkPhone     string `json:"workPhone,omitempty"`
	WorkMessenger string `json:"workMessenger,omitempty"`
}
type draftOwnProfileDetails struct {
	AccountID            int64  `json:"accountId"`
	Version              int64  `json:"version"`
	Title                string `json:"title"`
	Team                 string `json:"team"`
	Bio                  string `json:"bio"`
	Timezone             string `json:"timezone"`
	Status               string `json:"status"`
	Availability         string `json:"availability"`
	WorkEmail            string `json:"workEmail"`
	WorkPhone            string `json:"workPhone"`
	WorkMessenger        string `json:"workMessenger"`
	WorkEmailVisible     bool   `json:"workEmailVisible"`
	WorkPhoneVisible     bool   `json:"workPhoneVisible"`
	WorkMessengerVisible bool   `json:"workMessengerVisible"`
}

// Full replacement: every contact and its explicit visibility must be present.
// This also rejects duplicate fields (including a contradictory true/false),
// response-only IDs and null coercion. No optimistic blind overwrite.
type draftProfileUpdate draftOwnProfileDetails

func (u *draftProfileUpdate) UnmarshalJSON(raw []byte) error {
	if !utf8.Valid(raw) {
		return errDraftProfileFields
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	token, err := dec.Token()
	if err != nil || token != json.Delim('{') {
		return errDraftProfileFields
	}
	fields := map[string]json.RawMessage{}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return errDraftProfileFields
		}
		name, ok := key.(string)
		if !ok {
			return errDraftProfileFields
		}
		if _, exists := fields[name]; exists {
			return errDraftProfileFields
		}
		var value json.RawMessage
		if dec.Decode(&value) != nil {
			return errDraftProfileFields
		}
		fields[name] = value
	}
	if token, err = dec.Token(); err != nil || token != json.Delim('}') || dec.Decode(new(any)) != io.EOF {
		return errDraftProfileFields
	}
	if len(fields) != 13 {
		return errDraftProfileFields
	}
	version, err := strconv.ParseInt(string(fields["version"]), 10, 64)
	if err != nil || version < 0 || version >= maxDraftProfileVersion {
		return errDraftProfileFields
	}
	var result draftProfileUpdate
	result.Version = version
	for _, field := range []struct {
		name, id string
		to       *string
	}{
		{"title", "profile.title", &result.Title}, {"team", "profile.team", &result.Team}, {"bio", "profile.bio", &result.Bio},
		{"timezone", "profile.timezone", &result.Timezone}, {"status", "profile.status", &result.Status}, {"availability", "profile.availability", &result.Availability},
		{"workEmail", "profile.work-email", &result.WorkEmail}, {"workPhone", "profile.work-phone", &result.WorkPhone}, {"workMessenger", "profile.work-messenger", &result.WorkMessenger},
	} {
		raw, exists := fields[field.name]
		if !exists || len(raw) == 0 || raw[0] != '"' {
			return errDraftProfileFields
		}
		var text string
		if json.Unmarshal(raw, &text) != nil {
			return errDraftProfileFields
		}
		text = norm.NFC.String(strings.TrimSpace(text))
		// Bidi formatting controls and untrusted format controls used to spoof
		// contact identities are disallowed; ordinary multilingual text remains.
		for _, r := range text {
			if r == 0x061c || r == 0x200e || r == 0x200f || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) || (unicode.Is(unicode.Cf, r) && r != 0x200c && r != 0x200d) {
				return errDraftProfileFields
			}
		}
		normalized, _ := json.Marshal(text)
		// Empty timezone means unspecified, not the server's local timezone.
		if field.id != "profile.timezone" || text != "" {
			if _, err := settings.ValidateValue(field.id, normalized); err != nil {
				return errDraftProfileFields
			}
		}
		*field.to = text
	}
	for _, field := range []struct {
		name, id string
		to       *bool
	}{
		{"workEmailVisible", "profile.work-email-visible", &result.WorkEmailVisible}, {"workPhoneVisible", "profile.work-phone-visible", &result.WorkPhoneVisible}, {"workMessengerVisible", "profile.work-messenger-visible", &result.WorkMessengerVisible},
	} {
		raw, exists := fields[field.name]
		if !exists {
			return errDraftProfileFields
		}
		if _, err := settings.ValidateValue(field.id, raw); err != nil || json.Unmarshal(raw, field.to) != nil {
			return errDraftProfileFields
		}
	}
	if result.WorkEmail != "" {
		v, err := address(result.WorkEmail)
		if err != nil {
			return errDraftProfileFields
		}
		result.WorkEmail = v
	}
	if result.WorkPhone != "" {
		digits := 0
		for _, r := range result.WorkPhone {
			if r >= '0' && r <= '9' {
				digits++
			}
		}
		if digits < 3 || digits > 20 || !draftPhone.MatchString(result.WorkPhone) {
			return errDraftProfileFields
		}
	}
	if result.WorkMessenger != "" && !draftMessenger.MatchString(result.WorkMessenger) {
		return errDraftProfileFields
	}
	if (result.WorkEmailVisible && result.WorkEmail == "") || (result.WorkPhoneVisible && result.WorkPhone == "") || (result.WorkMessengerVisible && result.WorkMessenger == "") {
		return errDraftProfileFields
	}
	*u = result
	return nil
}

const draftDetailsFrom = ` FROM phara_accounts a JOIN phara_account_profiles p ON p.account_id=a.id
LEFT JOIN phara_account_profile_details d ON d.account_id=a.id
WHERE a.id=$1 AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id)`
const draftCommonColumns = `a.id,COALESCE(d.title,''),COALESCE(d.team,''),COALESCE(d.bio,''),COALESCE(d.timezone,''),COALESCE(d.status,''),COALESCE(d.availability,'')`

func draftReadOwn(ctx context.Context, tx pgx.Tx, id int64) (draftOwnProfileDetails, error) {
	var p draftOwnProfileDetails
	err := tx.QueryRow(ctx, `SELECT `+draftCommonColumns+`,COALESCE(d.version,0),COALESCE(d.work_email,''),COALESCE(d.work_phone,''),COALESCE(d.work_messenger,''),
    COALESCE(d.work_email_visible,false),COALESCE(d.work_phone_visible,false),COALESCE(d.work_messenger_visible,false)`+draftDetailsFrom+` FOR SHARE OF a,p`, id).Scan(&p.AccountID, &p.Title, &p.Team, &p.Bio, &p.Timezone, &p.Status, &p.Availability, &p.Version, &p.WorkEmail, &p.WorkPhone, &p.WorkMessenger, &p.WorkEmailVisible, &p.WorkPhoneVisible, &p.WorkMessengerVisible)
	return p, err
}
func draftReadMember(ctx context.Context, tx pgx.Tx, id int64) (draftPublicProfileDetails, error) {
	var p draftPublicProfileDetails
	// Privacy projection at SQL boundary. Private contact values are not even
	// selected into this DTO, including for server admins or space managers.
	err := tx.QueryRow(ctx, `SELECT `+draftCommonColumns+`,CASE WHEN d.work_email_visible THEN d.work_email ELSE '' END,
    CASE WHEN d.work_phone_visible THEN d.work_phone ELSE '' END,CASE WHEN d.work_messenger_visible THEN d.work_messenger ELSE '' END`+draftDetailsFrom+` FOR SHARE OF a,p`, id).Scan(&p.AccountID, &p.Title, &p.Team, &p.Bio, &p.Timezone, &p.Status, &p.Availability, &p.WorkEmail, &p.WorkPhone, &p.WorkMessenger)
	return p, err
}
func (s *Service) draftLockActor(r *http.Request, tx pgx.Tx, actor int64) error {
	// Serialize the short read/write with logout/deactivation. Then reuse the
	// existing session validator (activation, service account, expiry, binding).
	var id int64
	err := tx.QueryRow(r.Context(), `SELECT a.id FROM phara_web_sessions w JOIN phara_accounts a ON a.id=w.account_id WHERE w.token_hash=$1 AND a.id=$2 FOR SHARE OF w,a`, hashToken(s.cookieToken(r, "phara_session")), actor).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errDraftProfileAuth
	}
	if err != nil {
		return err
	}
	fresh, err := s.querySession(r, tx)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && fresh.ID != actor) {
		return errDraftProfileAuth
	}
	return err
}
func (s *Service) draftWriteOwn(r *http.Request, tx pgx.Tx, actor int64, in draftProfileUpdate) (draftOwnProfileDetails, error) {
	var p draftOwnProfileDetails
	// Prevent orphan or deactivated records and verify the existing base profile.
	if _, err := draftReadOwn(r.Context(), tx, actor); err != nil {
		return p, err
	}
	args := []any{actor, in.Title, in.Team, in.Bio, in.Timezone, in.Status, in.Availability, in.WorkEmail, in.WorkPhone, in.WorkMessenger, in.WorkEmailVisible, in.WorkPhoneVisible, in.WorkMessengerVisible, s.now()}
	var result pgconn.CommandTag
	var err error
	if in.Version == 0 {
		result, err = tx.Exec(r.Context(), `INSERT INTO phara_account_profile_details(account_id,version,title,team,bio,timezone,status,availability,work_email,work_phone,work_messenger,work_email_visible,work_phone_visible,work_messenger_visible,updated_at) VALUES($1,1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) ON CONFLICT(account_id) DO NOTHING`, args...)
	} else {
		result, err = tx.Exec(r.Context(), `UPDATE phara_account_profile_details SET version=version+1,title=$2,team=$3,bio=$4,timezone=$5,status=$6,availability=$7,work_email=$8,work_phone=$9,work_messenger=$10,work_email_visible=$11,work_phone_visible=$12,work_messenger_visible=$13,updated_at=$14 WHERE account_id=$1 AND version=$15`, append(args, in.Version)...)
	}
	if err != nil {
		return p, err
	}
	if result.RowsAffected() != 1 {
		return p, errProfileConflict
	}
	p, err = draftReadOwn(r.Context(), tx, actor)
	if err != nil {
		return p, err
	}
	return p, recordAudit(r.Context(), tx, s.now(), auditEvent{actor: actor, object: actor, kind: "account", action: "account.profile.details.update", origin: "web"})
}

// Registered only when the explicit profile feature flag is enabled.
func (s *Service) registerProfileDetails(mux *http.ServeMux) {
	limiter := new(peopleRateLimiter)
	mux.HandleFunc("GET "+draftProfilePath, s.draftProfileDetails(false, limiter))
	mux.HandleFunc("PUT "+draftProfilePath, s.sameOrigin(s.draftProfileDetails(false, limiter)))
	mux.HandleFunc("GET "+draftProfilePath+"/{member}", s.draftProfileDetails(true, limiter))
}
func (s *Service) draftProfileDetails(member bool, limiter *peopleRateLimiter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		r = r.WithContext(ctx)
		if origins := r.Header.Values("Origin"); len(origins) > 1 || (len(origins) == 1 && origins[0] != s.origin) {
			respond(w, http.StatusForbidden, map[string]string{"error": "origin"})
			return
		}
		scopes := r.Header.Values("X-Phara-Profile-Scope")
		if len(r.Header.Values("Authorization")) != 0 || len(r.Header.Values("X-Phara-Account")) != 1 || len(scopes) != 1 || len(scopes[0]) != 36 {
			invalidCredentials(w)
			return
		}
		actor, ok := s.requireAccount(w, r)
		if !ok {
			return
		}
		if actor.ID < 1 || actor.ID > maxDraftProfileVersion {
			invalidCredentials(w)
			return
		}
		if r.URL.RawQuery != "" || r.URL.ForceQuery || (r.Method == http.MethodGet && (r.ContentLength != 0 || len(r.TransferEncoding) != 0)) {
			respond(w, http.StatusBadRequest, map[string]string{"error": "request"})
			return
		}
		if !limiter.allow(actor.ID, s.now()) {
			limited(w)
			return
		}
		target := actor.ID
		if member {
			var err error
			target, err = strconv.ParseInt(r.PathValue("member"), 10, 64)
			if err != nil || target < 1 || target > maxDraftProfileVersion || strconv.FormatInt(target, 10) != r.PathValue("member") {
				respond(w, http.StatusNotFound, map[string]string{"error": "profile-unavailable"})
				return
			}
		}
		var input draftProfileUpdate
		if r.Method == http.MethodPut && !readJSON(w, r, &input, 12<<10) {
			return
		}
		var out any
		err := pgx.BeginFunc(r.Context(), s.db, func(tx pgx.Tx) error {
			if _, err := tx.Exec(r.Context(), `SET LOCAL lock_timeout=500; SET LOCAL statement_timeout=1500`); err != nil {
				return err
			}
			if err := s.draftLockActor(r, tx, actor.ID); err != nil {
				return err
			}
			var currentScope string
			if err := tx.QueryRow(ctx, `SELECT server_scope::text FROM phara_platform_config WHERE singleton FOR SHARE`).Scan(&currentScope); err != nil {
				return err
			}
			if currentScope != scopes[0] {
				return errDraftProfileAuth
			}
			var err error
			switch {
			case member:
				out, err = draftReadMember(r.Context(), tx, target)
			case r.Method == http.MethodPut:
				out, err = s.draftWriteOwn(r, tx, actor.ID, input)
			default:
				out, err = draftReadOwn(r.Context(), tx, actor.ID)
			}
			return err
		})
		if errors.Is(err, errDraftProfileAuth) {
			invalidCredentials(w)
			return
		}
		if err != nil {
			profileError(w, err)
			return
		}
		respond(w, http.StatusOK, out)
	}
}
