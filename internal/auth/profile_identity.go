package auth

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/text/unicode/norm"
)

type PersonRef struct {
	ID             int64  `json:"id"`
	Handle         string `json:"handle"`
	DisplayName    string `json:"displayName"`
	AvatarURL      string `json:"avatarUrl,omitempty"`
	AvatarRevision int64  `json:"avatarRevision"`
}

type accountProfile struct {
	PersonRef
	Email   string `json:"email"`
	Version int64  `json:"version"`
}

const personColumns = `p.account_id,p.handle,p.display_name,p.avatar_revision,EXISTS(SELECT 1 FROM phara_account_avatars av WHERE av.account_id=p.account_id)`
const activeSpacePeople = `FROM phara_account_profiles p JOIN phara_space_member_access a ON a.account_id=p.account_id
    WHERE a.space_id=$1 AND NOT EXISTS (SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=p.account_id)`

var profileHandlePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,31}$`)
var profileHandleInput = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`)
var profileReserved = map[string]bool{"all": true, "everyone": true, "here": true, "channel": true, "system": true, "admin": true, "phara": true}
var errProfileConflict = errors.New("profile version changed")
var errAvatarRate = errors.New("avatar updated too frequently")
var errMentionRate = errors.New("mention search rate limit")

const maxAvatarBytes = 5 << 20

var avatarDecodeSlots = make(chan struct{}, 2)

type peopleRateLimiter struct {
	mutex   sync.Mutex
	entries map[int64]struct {
		window time.Time
		count  int
	}
	cleaned time.Time
}

func (lim *peopleRateLimiter) allow(accountID int64, now time.Time) bool {
	lim.mutex.Lock()
	defer lim.mutex.Unlock()
	if lim.entries == nil {
		lim.entries = map[int64]struct {
			window time.Time
			count  int
		}{}
	}
	if now.Sub(lim.cleaned) >= time.Minute {
		for id, entry := range lim.entries {
			if now.Sub(entry.window) >= time.Minute {
				delete(lim.entries, id)
			}
		}
		lim.cleaned = now
	}
	entry := lim.entries[accountID]
	if entry.window.IsZero() || now.Sub(entry.window) >= time.Minute {
		entry.window = now
		entry.count = 0
	}
	if entry.count >= 120 {
		return false
	}
	entry.count++
	lim.entries[accountID] = entry
	return true
}
func (s *Service) permitMentionSearch(accountID int64) error {
	if !s.mentionLimiter.allow(accountID, s.now()) {
		return errMentionRate
	}
	return nil
}
func normalizeProfile(handle, name string) (string, string, bool) {
	handle = strings.TrimPrefix(strings.TrimSpace(handle), "@")
	if !profileHandleInput.MatchString(handle) {
		return "", "", false
	}
	handle = strings.ToLower(handle)
	name = norm.NFC.String(strings.TrimSpace(name))
	if !profileHandlePattern.MatchString(handle) || profileReserved[handle] || utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 80 {
		return "", "", false
	}
	for _, r := range name {
		if unicode.IsControl(r) || r == 0x061c || r == 0x200e || r == 0x200f || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return "", "", false
		}
	}
	return handle, name, true
}

type profileQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func scanPerson(row pgx.Row, spaceID int64) (PersonRef, error) {
	var person PersonRef
	var image bool
	err := row.Scan(&person.ID, &person.Handle, &person.DisplayName, &person.AvatarRevision, &image)
	if err == nil && image {
		person.AvatarURL = fmt.Sprintf("/api/spaces/%d/people/%d/avatar?rev=%d", spaceID, person.ID, person.AvatarRevision)
	}
	return person, err
}

func ownProfile(ctx context.Context, db profileQuerier, id int64) (accountProfile, error) {
	var p accountProfile
	var avatar bool
	err := db.QueryRow(ctx, `SELECT `+personColumns+`,a.email,p.version FROM phara_account_profiles p JOIN phara_accounts a ON a.id=p.account_id
        WHERE a.id=$1 AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id)`, id).
		Scan(&p.ID, &p.Handle, &p.DisplayName, &p.AvatarRevision, &avatar, &p.Email, &p.Version)
	if err == nil && avatar {
		p.AvatarURL = fmt.Sprintf("/api/auth/profile/avatar?rev=%d", p.AvatarRevision)
	}
	return p, err
}

// Resolve only IDs visible in the current space; no global ID enumeration or email.
func loadSpacePeople(ctx context.Context, tx pgx.Tx, spaceID int64, ids []int64) (map[int64]PersonRef, error) {
	out := map[int64]PersonRef{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT `+personColumns+" "+activeSpacePeople+` AND p.account_id=ANY($2::bigint[])`, spaceID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		p, err := scanPerson(rows, spaceID)
		if err != nil {
			return nil, err
		}
		out[p.ID] = p
	}
	return out, rows.Err()
}

func searchSpacePeople(ctx context.Context, tx pgx.Tx, spaceID int64, query string) ([]PersonRef, error) {
	rows, err := tx.Query(ctx, `SELECT `+personColumns+" "+activeSpacePeople+`
        AND (strpos(p.handle,$2)>0 OR strpos(lower(p.display_name),$2)>0)
        ORDER BY CASE WHEN p.handle=$2 THEN 0 WHEN strpos(p.handle,$2)=1 THEN 1 ELSE 2 END,p.handle,p.account_id LIMIT 20`, spaceID, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PersonRef{}
	for rows.Next() {
		p, err := scanPerson(rows, spaceID)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Service) registerProfiles(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth/profile", s.getProfile)
	mux.HandleFunc("PUT /api/auth/profile", s.sameOrigin(s.updateProfile))
	mux.HandleFunc("GET /api/auth/profile/avatar", s.getOwnAvatar)
	mux.HandleFunc("POST /api/auth/profile/avatar", s.sameOrigin(s.updateAvatar))
	mux.HandleFunc("DELETE /api/auth/profile/avatar", s.sameOrigin(s.updateAvatar))
	mux.HandleFunc("GET /api/spaces/{space}/people/{person}/avatar", s.libraryRoute(s.getSpaceAvatar))
	mux.HandleFunc("GET /api/spaces/{space}/people/mention-targets", s.libraryRoute(s.spaceMentionTargets))
}

func profileError(w http.ResponseWriter, err error) {
	var dbErr *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		respond(w, http.StatusNotFound, map[string]string{"error": "profile-unavailable"})
	case errors.Is(err, errProfileConflict):
		respond(w, http.StatusConflict, map[string]string{"error": "profile-conflict"})
	case errors.Is(err, errAvatarRate):
		respond(w, http.StatusTooManyRequests, map[string]string{"error": "avatar-rate"})
	case errors.As(err, &dbErr) && dbErr.Code == "23505":
		respond(w, http.StatusConflict, map[string]string{"error": "profile-handle-taken"})
	default:
		internalError(w, err)
	}
}

func (s *Service) getProfile(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	p, err := ownProfile(r.Context(), s.db, account.ID)
	if err != nil {
		profileError(w, err)
		return
	}
	respond(w, http.StatusOK, p)
}

func (s *Service) updateProfile(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var input struct {
		Handle, DisplayName string
		Version             int64
	}
	if !readJSON(w, r, &input, 4096) {
		return
	}
	handle, name, valid := normalizeProfile(input.Handle, input.DisplayName)
	if !valid || input.Version < 1 {
		invalidLibraryInput(w, "profile-fields")
		return
	}
	ctx := r.Context()
	var p accountProfile
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, `UPDATE phara_account_profiles SET handle=$2,display_name=$3,version=version+1,updated_at=$4 WHERE account_id=$1 AND version=$5`, account.ID, handle, name, s.now(), input.Version)
		if err != nil {
			return err
		}
		if result.RowsAffected() == 0 {
			return errProfileConflict
		}
		p, err = ownProfile(ctx, tx, account.ID)
		if err != nil {
			return err
		}
		return recordAudit(ctx, tx, s.now(), auditEvent{actor: account.ID, object: account.ID, kind: "account", action: "account.profile.update", origin: "web"})
	})
	if err != nil {
		profileError(w, err)
		return
	}
	respond(w, http.StatusOK, p)
}

func (s *Service) spaceMentionTargets(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	query := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("q")), "@"))
	if utf8.RuneCountInString(query) > 80 || strings.ContainsRune(query, 0) {
		invalidLibraryInput(w, "mention-search")
		return
	}
	var people []PersonRef
	err := s.withLibraryRole(r.Context(), accountID, spaceID, false, func(tx pgx.Tx, role string) error {
		if role != "editor" {
			return errLibraryReadOnly
		}
		var err error
		if err := s.permitMentionSearch(accountID); err != nil {
			return err
		}
		people, err = searchSpacePeople(r.Context(), tx, spaceID, query)
		return err
	})
	if err != nil {
		if errors.Is(err, errMentionRate) {
			respond(w, http.StatusTooManyRequests, map[string]string{"error": "mention-rate"})
			return
		}
		libraryError(w, err)
		return
	}
	respond(w, http.StatusOK, people)
}

func imageStatic(data []byte, format string) bool {
	if format == "jpeg" {
		return len(data) >= 4 && data[len(data)-2] == 0xff && data[len(data)-1] == 0xd9
	}
	if format != "png" || len(data) < 8 {
		return false
	}
	for offset := 8; offset+12 <= len(data); {
		n := int64(binary.BigEndian.Uint32(data[offset : offset+4]))
		end := int64(offset) + 12 + n
		if end > int64(len(data)) {
			return false
		}
		switch string(data[offset+4 : offset+8]) {
		case "acTL", "fcTL", "fdAT":
			return false
		case "IEND":
			return n == 0 && end == int64(len(data))
		}
		offset = int(end)
	}
	return false
}

func normalizeAvatar(data []byte) ([]byte, error) {
	if len(data) == 0 || len(data) > maxAvatarBytes {
		return nil, errors.New("invalid avatar size")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || !imageStatic(data, format) || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 || cfg.Width*cfg.Height > 8_000_000 {
		return nil, errors.New("invalid avatar format")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	bounds := src.Bounds()
	size := min(bounds.Dx(), bounds.Dy())
	x0 := bounds.Min.X + (bounds.Dx()-size)/2
	y0 := bounds.Min.Y + (bounds.Dy()-size)/2
	dst := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	// Area averaging for downsampling, nearest for tiny source images. Compose in
	// premultiplied RGBA to avoid dark edges at translucent boundaries.
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			l, t := x0+x*size/256, y0+y*size/256
			r, b := max(l+1, x0+(x+1)*size/256), max(t+1, y0+(y+1)*size/256)
			var rr, gg, bb, aa uint64
			for yy := t; yy < b; yy++ {
				for xx := l; xx < r; xx++ {
					R, G, B, A := src.At(xx, yy).RGBA()
					rr += uint64(R)
					gg += uint64(G)
					bb += uint64(B)
					aa += uint64(A)
				}
			}
			count := uint64((r - l) * (b - t))
			a := aa / count
			var c color.NRGBA
			if aa > 0 {
				c = color.NRGBA{uint8(rr * 255 / aa), uint8(gg * 255 / aa), uint8(bb * 255 / aa), uint8(a >> 8)}
			}
			dst.SetNRGBA(x, y, c)
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return nil, err
	}
	if out.Len() > 512<<10 {
		return nil, errors.New("avatar output too large")
	}
	return out.Bytes(), nil
}

func (s *Service) updateAvatar(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	version, err := strconv.ParseInt(r.URL.Query().Get("version"), 10, 64)
	if err != nil || version < 1 {
		invalidLibraryInput(w, "profile-version")
		return
	}
	ctx := r.Context()
	p, err := ownProfile(ctx, s.db, account.ID)
	if err != nil {
		profileError(w, err)
		return
	}
	if p.Version != version {
		profileError(w, errProfileConflict)
		return
	}
	var imageBytes []byte
	if r.Method == http.MethodPost {
		var tooSoon bool
		if err := s.db.QueryRow(ctx, `SELECT COALESCE(avatar_updated_at > $2::timestamptz - interval '1 second',false) FROM phara_account_profiles WHERE account_id=$1`, account.ID, s.now()).Scan(&tooSoon); err != nil {
			profileError(w, err)
			return
		}
		if tooSoon {
			profileError(w, errAvatarRate)
			return
		}
		if r.ContentLength > maxAvatarBytes {
			respond(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "avatar-size"})
			return
		}
		select {
		case avatarDecodeSlots <- struct{}{}:
			defer func() { <-avatarDecodeSlots }()
		default:
			profileError(w, errAvatarRate)
			return
		}
		data, err := io.ReadAll(io.LimitReader(r.Body, maxAvatarBytes+1))
		if err != nil {
			invalidLibraryInput(w, "avatar-image")
			return
		}
		if len(data) > maxAvatarBytes {
			respond(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "avatar-size"})
			return
		}
		imageBytes, err = normalizeAvatar(data)
		if err != nil {
			invalidLibraryInput(w, "avatar-image")
			return
		}
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var current int64
		var tooSoon bool
		if err := tx.QueryRow(ctx, `SELECT version,COALESCE(avatar_updated_at > $2::timestamptz - interval '1 second',false) FROM phara_account_profiles WHERE account_id=$1 FOR UPDATE`, account.ID, s.now()).Scan(&current, &tooSoon); err != nil {
			return err
		}
		if current != version {
			return errProfileConflict
		}
		if r.Method == http.MethodPost && tooSoon {
			return errAvatarRate
		}
		if imageBytes == nil {
			if _, err := tx.Exec(ctx, `DELETE FROM phara_account_avatars WHERE account_id=$1`, account.ID); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(ctx, `INSERT INTO phara_account_avatars(account_id,image_bytes) VALUES($1,$2) ON CONFLICT(account_id) DO UPDATE SET image_bytes=excluded.image_bytes`, account.ID, imageBytes); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE phara_account_profiles SET avatar_revision=avatar_revision+1,version=version+1,avatar_updated_at=$2,updated_at=$2 WHERE account_id=$1`, account.ID, s.now()); err != nil {
			return err
		}
		p, err = ownProfile(ctx, tx, account.ID)
		if err != nil {
			return err
		}
		return recordAudit(ctx, tx, s.now(), auditEvent{actor: account.ID, object: account.ID, kind: "account", action: "account.avatar.update", origin: "web"})
	})
	if err != nil {
		profileError(w, err)
		return
	}
	respond(w, http.StatusOK, p)
}

func readAvatar(r *http.Request, db profileQuerier, id int64) ([]byte, error) {
	var data []byte
	var revision int64
	err := db.QueryRow(r.Context(), `SELECT av.image_bytes,p.avatar_revision FROM phara_account_avatars av JOIN phara_account_profiles p USING(account_id) WHERE account_id=$1`, id).Scan(&data, &revision)
	if err != nil {
		return nil, err
	}
	if raw := r.URL.Query().Get("rev"); raw != "" && raw != strconv.FormatInt(revision, 10) {
		return nil, pgx.ErrNoRows
	}
	return data, nil
}
func serveAvatar(w http.ResponseWriter, data []byte) {
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	_, _ = w.Write(data)
}
func (s *Service) getOwnAvatar(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	data, err := readAvatar(r, s.db, account.ID)
	if err != nil {
		profileError(w, err)
		return
	}
	serveAvatar(w, data)
}
func (s *Service) getSpaceAvatar(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, err := positiveID(r.PathValue("person"))
	if err != nil {
		libraryError(w, err)
		return
	}
	var data []byte
	err = s.withLibraryRole(r.Context(), accountID, spaceID, false, func(tx pgx.Tx, _ string) error {
		visible, err := loadSpacePeople(r.Context(), tx, spaceID, []int64{id})
		if err != nil {
			return err
		}
		if _, ok := visible[id]; !ok {
			return pgx.ErrNoRows
		}
		data, err = readAvatar(r, tx, id)
		return err
	})
	if err != nil {
		libraryError(w, err)
		return
	}
	serveAvatar(w, data)
}
