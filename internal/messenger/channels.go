package messenger

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

var (
	errChannelNotFound  = errors.New("channel not found")
	errChannelConflict  = errors.New("channel changed")
	errChannelInput     = errors.New("invalid channel request")
	errChannelForbidden = errors.New("channel operation forbidden")
)

const maxMemberIDs = 1000

// Person is the privacy-limited platform identity reference, not a local account.
type Person struct {
	AccountID   int64  `json:"accountId"`
	DisplayName string `json:"displayName"`
	Handle      string `json:"handle"`
	AvatarURL   string `json:"avatarUrl,omitempty"`
}
type Channel struct {
	ID          string  `json:"id"`
	Kind        string  `json:"kind"`
	Visibility  string  `json:"visibility"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Emoji       string  `json:"emoji"`
	CreatorID   int64   `json:"creatorId"`
	Version     int64   `json:"version"`
	CanManage   bool    `json:"canManage"`
	Member      bool    `json:"member"`
	Peer        *Person `json:"peer,omitempty"`
	Unread      *int64  `json:"unread,omitempty"`
	peerID      int64
}
type channelInput struct {
	Kind        string `json:"kind"`
	Visibility  string `json:"visibility"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Emoji       string `json:"emoji"`
}
type updateChannelInput struct {
	Version     int64  `json:"version"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Emoji       string `json:"emoji"`
}

func plainText(value string, max int, allowEmpty bool) bool {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > max || (!allowEmpty && strings.TrimSpace(value) == "") {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
func normalizeChannel(in channelInput) (channelInput, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	in.Emoji = strings.TrimSpace(in.Emoji)
	if (in.Kind != "text" && in.Kind != "voice") || (in.Visibility != "public" && in.Visibility != "private") || !plainText(in.Name, 100, false) || !plainText(in.Description, 500, true) || !plainText(in.Emoji, 80, true) {
		return in, errChannelInput
	}
	return in, nil
}

const selectChannels = `SELECT c.id::text,c.kind,c.visibility,c.name,c.description,c.emoji,c.creator_id,c.version,
 COALESCE(m.role='creator' AND c.kind<>'direct',false),m.account_id IS NOT NULL,
 COALESCE(CASE WHEN d.account_low=$1 THEN d.account_high WHEN d.account_high=$1 THEN d.account_low ELSE 0 END,0)
 FROM messenger_channels c LEFT JOIN messenger_channel_members m ON m.channel_id=c.id AND m.account_id=$1 AND m.left_at IS NULL
 LEFT JOIN messenger_direct_pairs d ON d.channel_id=c.id `

func scanChannel(row interface{ Scan(...any) error }) (Channel, error) {
	var c Channel
	err := row.Scan(&c.ID, &c.Kind, &c.Visibility, &c.Name, &c.Description, &c.Emoji, &c.CreatorID, &c.Version, &c.CanManage, &c.Member, &c.peerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, errChannelNotFound
	}
	return c, err
}
func (s Store) Channel(ctx context.Context, account int64, id string) (Channel, error) {
	if !platform.ValidID(id) || account <= 0 {
		return Channel{}, errChannelNotFound
	}
	return scanChannel(s.DB.QueryRow(ctx, selectChannels+`WHERE c.id=$2::uuid AND c.archived_at IS NULL AND (m.account_id IS NOT NULL OR c.visibility='public')`, account, id))
}
func memberChannel(ctx context.Context, tx pgx.Tx, account int64, id string) (Channel, error) {
	return scanChannel(tx.QueryRow(ctx, selectChannels+`WHERE c.id=$2::uuid AND c.archived_at IS NULL AND m.account_id IS NOT NULL`, account, id))
}
func (s Store) Channels(ctx context.Context, account int64, directory bool, q string) ([]Channel, error) {
	result := make([]Channel, 0)
	if account <= 0 || !plainText(q, 100, true) {
		return result, errChannelInput
	}
	where := `WHERE c.archived_at IS NULL AND m.account_id IS NOT NULL ORDER BY c.created_at,c.id LIMIT 1000`
	args := []any{account}
	if directory {
		where = `WHERE c.archived_at IS NULL AND c.visibility='public' AND (strpos(lower(c.name),lower($2))>0 OR strpos(lower(c.description),lower($2))>0 OR $2='') ORDER BY lower(c.name),c.id LIMIT 100`
		args = append(args, strings.TrimSpace(q))
	}
	rows, err := s.DB.Query(ctx, selectChannels+where, args...)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		c, e := scanChannel(rows)
		if e != nil {
			return nil, e
		}
		result = append(result, c)
	}
	return result, rows.Err()
}
func (s Store) CreateChannel(ctx context.Context, account int64, in channelInput) (Channel, error) {
	in, err := normalizeChannel(in)
	if err != nil || account <= 0 {
		return Channel{}, errChannelInput
	}
	id := platform.RandomID()
	var c Channel
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, `INSERT INTO messenger_channels(id,kind,visibility,name,description,emoji,creator_id) VALUES($1::uuid,$2,$3,$4,$5,$6,$7)`, id, in.Kind, in.Visibility, in.Name, in.Description, in.Emoji, account); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `INSERT INTO messenger_channel_members(channel_id,account_id,role) VALUES($1::uuid,$2,'creator')`, id, account); e != nil {
			return e
		}
		if e := bumpNavigation(ctx, tx, account); e != nil {
			return e
		}
		c, err = memberChannel(ctx, tx, account, id)
		return err
	})
	return c, err
}

// All changes for one channel serialize on the same row. Current membership is
// evaluated AFTER obtaining the lock; a stale creator/request cannot mutate a
// channel that was archived or removed from its accessible set.
func lockChannel(ctx context.Context, tx pgx.Tx, id string) error {
	if !platform.ValidID(id) {
		return errChannelNotFound
	}
	var found string
	err := tx.QueryRow(ctx, `SELECT id::text FROM messenger_channels WHERE id=$1::uuid AND archived_at IS NULL FOR UPDATE`, id).Scan(&found)
	if errors.Is(err, pgx.ErrNoRows) {
		return errChannelNotFound
	}
	return err
}
func (s Store) UpdateChannel(ctx context.Context, account int64, id string, in updateChannelInput) (Channel, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	in.Emoji = strings.TrimSpace(in.Emoji)
	if in.Version <= 0 || !plainText(in.Name, 100, false) || !plainText(in.Description, 500, true) || !plainText(in.Emoji, 80, true) {
		return Channel{}, errChannelInput
	}
	var c Channel
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if e := lockChannel(ctx, tx, id); e != nil {
			return e
		}
		old, e := memberChannel(ctx, tx, account, id)
		if e != nil {
			return e
		}
		if !old.CanManage {
			return errChannelForbidden
		}
		if old.Version != in.Version {
			return errChannelConflict
		}
		if _, e = tx.Exec(ctx, `UPDATE messenger_channels SET name=$2,description=$3,emoji=$4,version=version+1 WHERE id=$1::uuid`, id, in.Name, in.Description, in.Emoji); e != nil {
			return e
		}
		c, e = memberChannel(ctx, tx, account, id)
		return e
	})
	return c, err
}
func memberCapacity(ctx context.Context, tx pgx.Tx, id string, account int64) error {
	var count int
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT count(*),COALESCE(bool_or(account_id=$2),false) FROM messenger_channel_members WHERE channel_id=$1::uuid AND left_at IS NULL`, id, account).Scan(&count, &exists); err != nil {
		return err
	}
	if count >= maxMemberIDs && !exists {
		return errChannelConflict
	}
	return nil
}
func (s Store) JoinChannel(ctx context.Context, account int64, id string) (Channel, error) {
	var c Channel
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if e := lockChannel(ctx, tx, id); e != nil {
			return e
		}
		var visibility string
		if e := tx.QueryRow(ctx, `SELECT visibility FROM messenger_channels WHERE id=$1::uuid`, id).Scan(&visibility); e != nil {
			return e
		}
		if visibility != "public" {
			return errChannelNotFound
		}
		if e := memberCapacity(ctx, tx, id, account); e != nil {
			return e
		}
		tag, e := tx.Exec(ctx, `INSERT INTO messenger_channel_members(channel_id,account_id,role) VALUES($1::uuid,$2,'member') ON CONFLICT(channel_id,account_id) WHERE left_at IS NULL DO NOTHING`, id, account)
		if e != nil {
			return e
		}
		if tag.RowsAffected() > 0 {
			if _, e = tx.Exec(ctx, `UPDATE messenger_channels SET version=version+1 WHERE id=$1::uuid`, id); e != nil {
				return e
			}
			if e = bumpNavigation(ctx, tx, account); e != nil {
				return e
			}
		}
		c, e = memberChannel(ctx, tx, account, id)
		return e
	})
	return c, err
}
func (s Store) MemberIDs(ctx context.Context, account int64, id string) ([]int64, error) {
	if !platform.ValidID(id) {
		return nil, errChannelNotFound
	}
	out := make([]int64, 0)
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if e := lockChannel(ctx, tx, id); e != nil {
			return e
		}
		if _, e := memberChannel(ctx, tx, account, id); e != nil {
			return e
		}
		rows, e := tx.Query(ctx, `SELECT account_id FROM messenger_channel_members WHERE channel_id=$1::uuid AND left_at IS NULL ORDER BY account_id LIMIT $2`, id, maxMemberIDs)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var v int64
			if e = rows.Scan(&v); e != nil {
				return e
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return out, err
}
func (s Store) ChangeMember(ctx context.Context, account int64, id string, target int64, add bool) error {
	if target <= 0 {
		return errChannelInput
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if e := lockChannel(ctx, tx, id); e != nil {
			return e
		}
		c, e := memberChannel(ctx, tx, account, id)
		if errors.Is(e, errChannelNotFound) && !add && target == account {
			var public bool
			if x := tx.QueryRow(ctx, `SELECT visibility='public' FROM messenger_channels WHERE id=$1::uuid`, id).Scan(&public); x != nil {
				return x
			}
			if public {
				return nil
			}
		}
		if e != nil {
			return e
		}
		if c.Kind == "direct" || target == c.CreatorID || (add && c.Visibility != "private") {
			return errChannelForbidden
		}
		if !c.CanManage && !(!add && c.Visibility == "public" && target == account) {
			return errChannelForbidden
		}
		var changed bool
		if add {
			if e = memberCapacity(ctx, tx, id, target); e != nil {
				return e
			}
			tag, x := tx.Exec(ctx, `INSERT INTO messenger_channel_members(channel_id,account_id,role) VALUES($1::uuid,$2,'member') ON CONFLICT(channel_id,account_id) WHERE left_at IS NULL DO NOTHING`, id, target)
			if x != nil {
				return x
			}
			changed = tag.RowsAffected() > 0
		} else {
			tag, x := tx.Exec(ctx, `UPDATE messenger_channel_members SET left_at=clock_timestamp() WHERE channel_id=$1::uuid AND account_id=$2 AND left_at IS NULL`, id, target)
			if x != nil {
				return x
			}
			changed = tag.RowsAffected() > 0
		}
		if changed {
			if _, e = tx.Exec(ctx, `UPDATE messenger_channels SET version=version+1 WHERE id=$1::uuid`, id); e != nil {
				return e
			}
			return bumpNavigation(ctx, tx, target)
		}
		return nil
	})
}
func (s Store) Direct(ctx context.Context, account, target int64) (Channel, error) {
	if account <= 0 || target <= 0 || account == target {
		return Channel{}, errChannelInput
	}
	lo, hi := account, target
	if lo > hi {
		lo, hi = hi, lo
	}
	var c Channel
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		// Pair lock is independent of actor order. Collisions only serialize unrelated pairs.
		if _, e := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('messenger:direct:'||$1::bigint::text||':'||$2::bigint::text,0))`, lo, hi); e != nil {
			return e
		}
		var id string
		e := tx.QueryRow(ctx, `SELECT channel_id::text FROM messenger_direct_pairs WHERE account_low=$1 AND account_high=$2`, lo, hi).Scan(&id)
		if errors.Is(e, pgx.ErrNoRows) {
			id = platform.RandomID()
			if _, e = tx.Exec(ctx, `INSERT INTO messenger_channels(id,kind,visibility,name,creator_id) VALUES($1::uuid,'direct','direct','',$2)`, id, account); e != nil {
				return e
			}
			if _, e = tx.Exec(ctx, `INSERT INTO messenger_direct_pairs(account_low,account_high,channel_id) VALUES($1,$2,$3::uuid)`, lo, hi, id); e != nil {
				return e
			}
			if _, e = tx.Exec(ctx, `INSERT INTO messenger_channel_members(channel_id,account_id,role) VALUES($1::uuid,$2,'member'),($1::uuid,$3,'member')`, id, lo, hi); e != nil {
				return e
			}
			if e = bumpNavigation(ctx, tx, lo); e != nil {
				return e
			}
			if e = bumpNavigation(ctx, tx, hi); e != nil {
				return e
			}
		} else if e != nil {
			return e
		}
		c, e = memberChannel(ctx, tx, account, id)
		return e
	})
	return c, err
}
