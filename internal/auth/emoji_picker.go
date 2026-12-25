package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/text/unicode/norm"
)

const maxEmojiUploadBytes = 1 << 20

var emojiNamePattern = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}_-]{0,31}$`)
var emojiRefPattern = regexp.MustCompile(`^:emoji:([A-Za-z0-9_-]{22}):$`)
var errEmojiInvalid = errors.New("invalid emoji")
var errEmojiLimit = errors.New("emoji quota")
var errEmojiUnavailable = errors.New("emoji unavailable")

type customEmoji struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CanManage bool   `json:"canManage"`
	Archived  bool   `json:"archived"`
}
type emojiCategory struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Items []string `json:"items"`
}
type emojiUsage struct {
	Value string `json:"value"`
	Uses  int    `json:"uses"`
}
type emojiCatalog struct {
	Custom     []customEmoji   `json:"custom"`
	Categories []emojiCategory `json:"categories"`
	Recent     []emojiUsage    `json:"recent"`
	Tone       int             `json:"tone"`
}

func (s *Service) registerEmojiPicker(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/emojis", s.getEmojiCatalog)
	mux.HandleFunc("POST /api/emojis", s.sameOrigin(s.uploadEmoji))
	mux.HandleFunc("GET /api/emojis/{emoji}/image", s.getEmojiImage)
	mux.HandleFunc("PUT /api/emojis/{emoji}", s.sameOrigin(s.editEmoji))
	mux.HandleFunc("POST /api/emojis/categories", s.sameOrigin(s.createEmojiCategory))
	mux.HandleFunc("PUT /api/emojis/categories/{category}", s.sameOrigin(s.editEmojiCategory))
	mux.HandleFunc("DELETE /api/emojis/categories/{category}", s.sameOrigin(s.editEmojiCategory))
	mux.HandleFunc("PUT /api/emojis/categories/{category}/items", s.sameOrigin(s.editEmojiCategoryItem))
	mux.HandleFunc("POST /api/emojis/used", s.sameOrigin(s.useEmoji))
	mux.HandleFunc("PUT /api/emojis/tone", s.sameOrigin(s.setEmojiTone))
}

func customEmojiID(value string) (string, bool) {
	parts := emojiRefPattern.FindStringSubmatch(value)
	if len(parts) != 2 {
		return "", false
	}
	return parts[1], true
}

type emojiQuery interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func validateEmojiValue(ctx context.Context, db emojiQuery, value string, allowArchived bool) error {
	if id, ok := customEmojiID(value); ok {
		var exists bool
		if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM phara_custom_emojis WHERE public_id=$1 AND ($2 OR NOT archived))`, id, allowArchived).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return nil
		}
	} else if value != "" && validSpaceEmoji(value) && strings.TrimSpace(value) == value {
		return nil
	}
	return errEmojiInvalid
}

func emojiError(w http.ResponseWriter, err error) {
	var dbErr *pgconn.PgError
	switch {
	case errors.Is(err, errEmojiInvalid):
		invalidLibraryInput(w, "emoji-invalid")
	case errors.Is(err, errEmojiUnavailable), errors.Is(err, pgx.ErrNoRows):
		respond(w, http.StatusNotFound, map[string]string{"error": "emoji-unavailable"})
	case errors.Is(err, errEmojiLimit):
		respond(w, http.StatusConflict, map[string]string{"error": "emoji-limit"})
	case errors.As(err, &dbErr) && dbErr.Code == "23505":
		respond(w, http.StatusConflict, map[string]string{"error": "emoji-name-taken"})
	default:
		internalError(w, err)
	}
}

func (s *Service) getEmojiCatalog(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	result := emojiCatalog{Custom: []customEmoji{}, Categories: []emojiCategory{}, Recent: []emojiUsage{}}
	rows, err := s.db.Query(ctx, `SELECT public_id,name,($2 OR COALESCE(owner_id=$1,false)),archived FROM phara_custom_emojis WHERE NOT archived OR $2 OR owner_id=$1 ORDER BY archived,name,id`, account.ID, account.Admin)
	if err != nil {
		emojiError(w, err)
		return
	}
	result.Custom, err = pgx.CollectRows(rows, pgx.RowToStructByPos[customEmoji])
	if err != nil {
		emojiError(w, err)
		return
	}
	rows, err = s.db.Query(ctx, `SELECT id::text,name,items FROM phara_emoji_categories WHERE account_id=$1 ORDER BY id`, account.ID)
	if err != nil {
		emojiError(w, err)
		return
	}
	result.Categories, err = pgx.CollectRows(rows, pgx.RowToStructByPos[emojiCategory])
	if err != nil {
		emojiError(w, err)
		return
	}
	rows, err = s.db.Query(ctx, `SELECT value,uses FROM phara_emoji_usage WHERE account_id=$1 ORDER BY last_used DESC,value LIMIT 64`, account.ID)
	if err != nil {
		emojiError(w, err)
		return
	}
	result.Recent, err = pgx.CollectRows(rows, pgx.RowToStructByPos[emojiUsage])
	if err != nil {
		emojiError(w, err)
		return
	}
	if err = s.db.QueryRow(ctx, `SELECT COALESCE((SELECT tone FROM phara_emoji_preferences WHERE account_id=$1),0)`, account.ID).Scan(&result.Tone); err != nil {
		emojiError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}

// A bounded still PNG/JPEG is decoded and re-encoded as a 128px transparent tile,
// retaining the complete aspect ratio without any user-supplied metadata.
func normalizeCustomEmoji(data []byte) ([]byte, error) {
	if len(data) == 0 || len(data) > maxEmojiUploadBytes {
		return nil, errEmojiInvalid
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || !imageStatic(data, format) || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 2048 || cfg.Height > 2048 || cfg.Width*cfg.Height > 2_000_000 {
		return nil, errEmojiInvalid
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errEmojiInvalid
	}
	b := src.Bounds()
	size := 128
	width, height := max(1, b.Dx()*size/max(b.Dx(), b.Dy())), max(1, b.Dy()*size/max(b.Dx(), b.Dy()))
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			l, t := b.Min.X+x*b.Dx()/width, b.Min.Y+y*b.Dy()/height
			r, bot := max(l+1, b.Min.X+(x+1)*b.Dx()/width), max(t+1, b.Min.Y+(y+1)*b.Dy()/height)
			var rr, gg, bb, aa uint64
			for yy := t; yy < bot; yy++ {
				for xx := l; xx < r; xx++ {
					R, G, B, A := src.At(xx, yy).RGBA()
					rr += uint64(R)
					gg += uint64(G)
					bb += uint64(B)
					aa += uint64(A)
				}
			}
			var c color.NRGBA
			if aa > 0 {
				c = color.NRGBA{uint8(rr * 255 / aa), uint8(gg * 255 / aa), uint8(bb * 255 / aa), uint8((aa / uint64((r-l)*(bot-t))) >> 8)}
			}
			dst.SetNRGBA((size-width)/2+x, (size-height)/2+y, c)
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return nil, err
	}
	if out.Len() > 100000 {
		return nil, errEmojiInvalid
	}
	return out.Bytes(), nil
}

func (s *Service) uploadEmoji(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var input struct {
		Name  string
		Image []byte
	}
	if !readJSON(w, r, &input, (maxEmojiUploadBytes+2)/3*4+1024) {
		return
	}
	name := norm.NFC.String(strings.ToLower(strings.TrimSpace(input.Name)))
	if !emojiNamePattern.MatchString(name) || len(input.Image) > maxEmojiUploadBytes {
		emojiError(w, errEmojiInvalid)
		return
	}
	select {
	case avatarDecodeSlots <- struct{}{}:
		defer func() { <-avatarDecodeSlots }()
	default:
		respond(w, http.StatusTooManyRequests, map[string]string{"error": "emoji-upload-busy"})
		return
	}
	data, err := normalizeCustomEmoji(input.Image)
	if err != nil {
		emojiError(w, err)
		return
	}
	ctx := r.Context()
	var result customEmoji
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Serialise quota and name admission across simultaneous uploads.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('emoji-upload',0))`); err != nil {
			return err
		}
		var total, owned int
		if err := tx.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE owner_id=$1) FROM phara_custom_emojis`, account.ID).Scan(&total, &owned); err != nil {
			return err
		}
		if total >= 1024 || owned >= 128 {
			return errEmojiLimit
		}
		var id int64
		var publicID [16]byte
		if _, err := rand.Read(publicID[:]); err != nil {
			return err
		}
		stableID := base64.RawURLEncoding.EncodeToString(publicID[:])
		if err := tx.QueryRow(ctx, `INSERT INTO phara_custom_emojis(public_id,owner_id,name,image_bytes,created_at) VALUES($1,$2,$3,$4,$5) RETURNING id`, stableID, account.ID, name, data, s.now()).Scan(&id); err != nil {
			return err
		}
		result = customEmoji{ID: stableID, Name: name, CanManage: true}
		return recordAudit(ctx, tx, s.now(), auditEvent{actor: account.ID, object: id, kind: "emoji", action: "emoji.create", origin: "web"})
	})
	if err != nil {
		emojiError(w, err)
		return
	}
	respond(w, http.StatusCreated, result)
}

func (s *Service) getEmojiImage(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAccount(w, r); !ok {
		return
	}
	id, valid := customEmojiID(":emoji:" + r.PathValue("emoji") + ":")
	if !valid {
		emojiError(w, errEmojiUnavailable)
		return
	}
	var data []byte
	if err := s.db.QueryRow(r.Context(), `SELECT image_bytes FROM phara_custom_emojis WHERE public_id=$1`, id).Scan(&data); err != nil {
		emojiError(w, err)
		return
	}
	serveAvatar(w, data)
}

func (s *Service) editEmoji(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	id, valid := customEmojiID(":emoji:" + r.PathValue("emoji") + ":")
	if !valid {
		emojiError(w, errEmojiUnavailable)
		return
	}
	var input struct {
		Name     *string
		Archived *bool
	}
	if !readRequest(w, r, &input) {
		return
	}
	if input.Name == nil && input.Archived == nil {
		emojiError(w, errEmojiInvalid)
		return
	}
	if input.Name != nil {
		name := norm.NFC.String(strings.ToLower(strings.TrimSpace(*input.Name)))
		if !emojiNamePattern.MatchString(name) {
			emojiError(w, errEmojiInvalid)
			return
		}
		input.Name = &name
	}
	ctx := r.Context()
	var result customEmoji
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var auditID int64
		if err := tx.QueryRow(ctx, `UPDATE phara_custom_emojis SET name=COALESCE($3,name),archived=COALESCE($4,archived) WHERE public_id=$1 AND (owner_id=$2 OR $5) RETURNING id,public_id,name,true,archived`, id, account.ID, input.Name, input.Archived, account.Admin).Scan(&auditID, &result.ID, &result.Name, &result.CanManage, &result.Archived); err != nil {
			return err
		}
		return recordAudit(ctx, tx, s.now(), auditEvent{actor: account.ID, object: auditID, kind: "emoji", action: "emoji.update", origin: "web"})
	})
	if err != nil {
		emojiError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}

func categoryName(raw string) (string, bool) {
	name := norm.NFC.String(strings.TrimSpace(raw))
	if utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 48 {
		return "", false
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", false
		}
	}
	return name, true
}
func lockEmojiAccount(ctx context.Context, tx pgx.Tx, account int64) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('emoji-account:'||$1::bigint,0))`, account)
	return err
}
func (s *Service) createEmojiCategory(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var input struct{ Name string }
	if !readRequest(w, r, &input) {
		return
	}
	name, ok := categoryName(input.Name)
	if !ok {
		emojiError(w, errEmojiInvalid)
		return
	}
	ctx := r.Context()
	var result emojiCategory
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockEmojiAccount(ctx, tx, account.ID); err != nil {
			return err
		}
		var total int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM phara_emoji_categories WHERE account_id=$1`, account.ID).Scan(&total); err != nil {
			return err
		}
		if total >= 24 {
			return errEmojiLimit
		}
		return tx.QueryRow(ctx, `INSERT INTO phara_emoji_categories(account_id,name,name_key) VALUES($1,$2,$3) RETURNING id::text,name,items`, account.ID, name, strings.ToLower(name)).Scan(&result.ID, &result.Name, &result.Items)
	})
	if err != nil {
		emojiError(w, err)
		return
	}
	respond(w, http.StatusCreated, result)
}
func (s *Service) editEmojiCategory(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	id, err := positiveID(r.PathValue("category"))
	if err != nil {
		emojiError(w, errEmojiUnavailable)
		return
	}
	ctx := r.Context()
	if r.Method == http.MethodDelete {
		result, err := s.db.Exec(ctx, `DELETE FROM phara_emoji_categories WHERE id=$1 AND account_id=$2`, id, account.ID)
		if err != nil {
			emojiError(w, err)
			return
		}
		if result.RowsAffected() == 0 {
			emojiError(w, errEmojiUnavailable)
			return
		}
		respond(w, http.StatusOK, map[string]bool{"deleted": true})
		return
	}
	var input struct{ Name string }
	if !readRequest(w, r, &input) {
		return
	}
	name, ok := categoryName(input.Name)
	if !ok {
		emojiError(w, errEmojiInvalid)
		return
	}
	var result emojiCategory
	err = s.db.QueryRow(ctx, `UPDATE phara_emoji_categories SET name=$3,name_key=$4 WHERE id=$1 AND account_id=$2 RETURNING id::text,name,items`, id, account.ID, name, strings.ToLower(name)).Scan(&result.ID, &result.Name, &result.Items)
	if err != nil {
		emojiError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}
func (s *Service) editEmojiCategoryItem(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	id, err := positiveID(r.PathValue("category"))
	if err != nil {
		emojiError(w, errEmojiUnavailable)
		return
	}
	var input struct {
		Value  string
		Remove bool
	}
	if !readRequest(w, r, &input) {
		return
	}
	ctx := r.Context()
	var result emojiCategory
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT id::text,name,items FROM phara_emoji_categories WHERE id=$1 AND account_id=$2 FOR UPDATE`, id, account.ID).Scan(&result.ID, &result.Name, &result.Items); err != nil {
			return err
		}
		if !input.Remove {
			if err := validateEmojiValue(ctx, tx, input.Value, false); err != nil {
				return err
			}
		}
		if input.Remove {
			return tx.QueryRow(ctx, `UPDATE phara_emoji_categories SET items=array_remove(items,$2) WHERE id=$1 RETURNING items`, id, input.Value).Scan(&result.Items)
		}
		for _, value := range result.Items {
			if value == input.Value {
				return nil
			}
		}
		if len(result.Items) >= 128 {
			return errEmojiLimit
		}
		return tx.QueryRow(ctx, `UPDATE phara_emoji_categories SET items=array_append(items,$2) WHERE id=$1 RETURNING items`, id, input.Value).Scan(&result.Items)
	})
	if err != nil {
		emojiError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}
func (s *Service) useEmoji(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var input struct{ Value string }
	if !readRequest(w, r, &input) {
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := validateEmojiValue(ctx, tx, input.Value, false); err != nil {
			return err
		}
		if err := lockEmojiAccount(ctx, tx, account.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO phara_emoji_usage(account_id,value,uses,last_used) VALUES($1,$2,1,$3) ON CONFLICT(account_id,value) DO UPDATE SET uses=LEAST(1000000,phara_emoji_usage.uses+1), last_used=excluded.last_used`, account.ID, input.Value, s.now()); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM phara_emoji_usage WHERE account_id=$1 AND value IN(SELECT value FROM phara_emoji_usage WHERE account_id=$1 ORDER BY last_used DESC,value OFFSET 64)`, account.ID)
		return err
	})
	if err != nil {
		emojiError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]bool{"used": true})
}
func (s *Service) setEmojiTone(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var input struct{ Tone *int }
	if !readRequest(w, r, &input) {
		return
	}
	if input.Tone == nil || *input.Tone < 0 || *input.Tone > 6 {
		emojiError(w, errEmojiInvalid)
		return
	}
	_, err := s.db.Exec(r.Context(), `INSERT INTO phara_emoji_preferences(account_id,tone) VALUES($1,$2) ON CONFLICT(account_id) DO UPDATE SET tone=excluded.tone`, account.ID, *input.Tone)
	if err != nil {
		emojiError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]int{"tone": *input.Tone})
}
