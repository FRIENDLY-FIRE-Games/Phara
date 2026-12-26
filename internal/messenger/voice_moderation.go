package messenger

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
)

// Only the messenger DB holds moderation and append-only non-media audit.
// A platform administrator does not implicitly gain private channel access.
type VoiceModerationStore interface {
	VoiceMuted(context.Context, string, int64) (bool, error)
	SetVoiceMuted(context.Context, int64, string, int64, bool, bool) error
}

func (s Store) VoiceMuted(ctx context.Context, channel string, account int64) (bool, error) {
	var muted bool
	err := s.DB.QueryRow(ctx, `SELECT COALESCE(vm.muted,false) FROM messenger_channels c JOIN messenger_channel_members m ON m.channel_id=c.id AND m.account_id=$2 AND m.left_at IS NULL LEFT JOIN messenger_voice_moderation vm ON vm.channel_id=c.id AND vm.account_id=m.account_id WHERE c.id=$1::uuid AND c.kind='voice' AND c.archived_at IS NULL`, channel, account).Scan(&muted)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, errVoiceDenied
	}
	if err != nil {
		return false, errVoiceUnavailable
	}
	return muted, nil
}
func (s Store) SetVoiceMuted(ctx context.Context, actor int64, channel string, target int64, muted, platformAdmin bool) error {
	if actor <= 0 || target <= 0 || actor == target {
		return errVoiceDenied
	}
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if e := lockChannel(ctx, tx, channel); e != nil {
			return e
		}
		c, e := memberChannel(ctx, tx, actor, channel)
		if e != nil {
			return e
		}
		if c.Kind != "voice" || (!c.CanManage && !platformAdmin) {
			return errVoiceDenied
		}
		if _, e = memberChannel(ctx, tx, target, channel); e != nil {
			return e
		}
		var version int64
		e = tx.QueryRow(ctx, `INSERT INTO messenger_voice_moderation(channel_id,account_id,muted,actor_id) VALUES($1::uuid,$2,$3,$4) ON CONFLICT(channel_id,account_id) DO UPDATE SET muted=EXCLUDED.muted,actor_id=EXCLUDED.actor_id,version=messenger_voice_moderation.version+1,updated_at=clock_timestamp() WHERE messenger_voice_moderation.muted IS DISTINCT FROM EXCLUDED.muted RETURNING version`, channel, target, muted, actor).Scan(&version)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO messenger_voice_moderation_audit(channel_id,account_id,actor_id,muted,version) VALUES($1::uuid,$2,$3,$4,$5)`, channel, target, actor, muted, version)
		return e
	})
	if errors.Is(err, errVoiceDenied) || errors.Is(err, errChannelForbidden) || errors.Is(err, errChannelNotFound) {
		return errVoiceDenied
	}
	if err != nil {
		return errVoiceUnavailable
	}
	return nil
}
