package messenger

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

var errVoiceSocialRate = errors.New("voice social rate limit")

const (
	voiceRingTTL          = 5 * time.Second
	voiceRingPairWindow   = 30 * time.Second
	voiceRingGlobalWindow = time.Minute
	voiceRingGlobalCap    = 5
	voiceRingRetention    = 7 * 24 * time.Hour
)

type VoiceSocialPreferences struct {
	Version           int64   `json:"version"`
	RingEnabled       bool    `json:"ringEnabled"`
	DoNotDisturb      bool    `json:"doNotDisturb"`
	IgnoredAccountIDs []int64 `json:"ignoredAccountIds"`
}
type voiceSocialPreferenceInput struct {
	Version           int64   `json:"version"`
	RingEnabled       *bool   `json:"ringEnabled"`
	DoNotDisturb      *bool   `json:"doNotDisturb"`
	IgnoredAccountIDs []int64 `json:"ignoredAccountIds"`
}

func defaultVoiceSocialPreferences() VoiceSocialPreferences {
	return VoiceSocialPreferences{RingEnabled: true, IgnoredAccountIDs: []int64{}}
}
func (p VoiceSocialPreferences) permits(sender int64) bool {
	if !p.RingEnabled || p.DoNotDisturb {
		return false
	}
	for _, id := range p.IgnoredAccountIDs {
		if id == sender {
			return false
		}
	}
	return true
}
func readVoiceSocialPreferences(ctx context.Context, q queryer, account int64) (VoiceSocialPreferences, error) {
	p := defaultVoiceSocialPreferences()
	err := q.QueryRow(ctx, `SELECT version,ring_enabled,do_not_disturb,ignored_account_ids FROM messenger_voice_social_preferences WHERE account_id=$1`, account).Scan(&p.Version, &p.RingEnabled, &p.DoNotDisturb, &p.IgnoredAccountIDs)
	if errors.Is(err, pgx.ErrNoRows) {
		return defaultVoiceSocialPreferences(), nil
	}
	if p.IgnoredAccountIDs == nil {
		p.IgnoredAccountIDs = []int64{}
	}
	return p, err
}
func (s Store) VoiceSocialPreferences(ctx context.Context, account int64) (VoiceSocialPreferences, error) {
	if account <= 0 {
		return VoiceSocialPreferences{}, errVoiceDenied
	}
	return readVoiceSocialPreferences(ctx, s.DB, account)
}
func (s Store) PutVoiceSocialPreferences(ctx context.Context, account int64, in voiceSocialPreferenceInput) (VoiceSocialPreferences, error) {
	var out VoiceSocialPreferences
	if account <= 0 || in.Version < 0 || in.RingEnabled == nil || in.DoNotDisturb == nil || len(in.IgnoredAccountIDs) > 100 || in.IgnoredAccountIDs == nil {
		return out, errChannelInput
	}
	seen := map[int64]bool{}
	for _, id := range in.IgnoredAccountIDs {
		if id <= 0 || id == account || seen[id] {
			return out, errChannelInput
		}
		seen[id] = true
	}
	sort.Slice(in.IgnoredAccountIDs, func(i, j int) bool { return in.IgnoredAccountIDs[i] < in.IgnoredAccountIDs[j] })
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		// Shared with ring reservation: a preference commit cannot race admission.
		if err := lockVoiceSocialAccount(ctx, tx, account); err != nil {
			return err
		}
		current, err := readVoiceSocialPreferences(ctx, tx, account)
		if err != nil {
			return err
		}
		if current.Version != in.Version {
			return errVoiceConflict
		}
		err = tx.QueryRow(ctx, `INSERT INTO messenger_voice_social_preferences(account_id,version,ring_enabled,do_not_disturb,ignored_account_ids) VALUES($1,1,$2,$3,$4) ON CONFLICT(account_id) DO UPDATE SET version=messenger_voice_social_preferences.version+1,ring_enabled=excluded.ring_enabled,do_not_disturb=excluded.do_not_disturb,ignored_account_ids=excluded.ignored_account_ids RETURNING version,ring_enabled,do_not_disturb,ignored_account_ids`, account, *in.RingEnabled, *in.DoNotDisturb, in.IgnoredAccountIDs).Scan(&out.Version, &out.RingEnabled, &out.DoNotDisturb, &out.IgnoredAccountIDs)
		return err
	})
	return out, err
}
func lockVoiceSocialAccount(ctx context.Context, tx pgx.Tx, account int64) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('messenger:voice-social:'||$1::bigint::text,0))`, account)
	return err
}
func voiceSessionDigest(id string) [32]byte {
	return sha256.Sum256([]byte("voice-ring-session-v1\x00" + id))
}

// Reserve a unique accepted request and enforce both sender and recipient
// abuse limits in PostgreSQL across concurrent tabs/processes. The record is
// anti-abuse/dedupe only, never a queue to replay. Policy suppression is not
// revealed to the caller; a valid request still consumes its rate budget.
func (s Store) reserveVoiceRing(ctx context.Context, source, target socialParticipant, requestID string) (bool, time.Time, int64, error) {
	var emit bool
	var expires time.Time
	var policyVersion int64 = -1
	if !platform.ValidID(requestID) || source.account <= 0 || target.account <= 0 || source.account == target.account || !platform.ValidID(source.channel) || source.channel != target.channel || source.id == "" || target.id == "" {
		return false, expires, -1, errVoiceDenied
	}
	sh, th := voiceSessionDigest(source.id), voiceSessionDigest(target.id)
	lo, hi := source.account, target.account
	if lo > hi {
		lo, hi = hi, lo
	}
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := lockVoiceSocialAccount(ctx, tx, lo); err != nil {
			return err
		}
		if err := lockVoiceSocialAccount(ctx, tx, hi); err != nil {
			return err
		}
		var recipient int64
		var channel string
		var previousSource, previousTarget []byte
		err := tx.QueryRow(ctx, `SELECT recipient_account_id,channel_id::text,sender_session_hash,recipient_session_hash FROM messenger_voice_ring_requests WHERE sender_account_id=$1 AND request_id=$2::uuid`, source.account, requestID).Scan(&recipient, &channel, &previousSource, &previousTarget)
		if err == nil {
			if recipient != target.account || channel != source.channel || !bytes.Equal(previousSource, sh[:]) || !bytes.Equal(previousTarget, th[:]) {
				return errVoiceConflict
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var now time.Time
		if err = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
			return err
		}
		var pair, sender, recipientCount int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM messenger_voice_ring_requests WHERE sender_account_id=$1 AND recipient_account_id=$2 AND created_at>$3`, source.account, target.account, now.Add(-voiceRingPairWindow)).Scan(&pair); err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM messenger_voice_ring_requests WHERE sender_account_id=$1 AND created_at>$2`, source.account, now.Add(-voiceRingGlobalWindow)).Scan(&sender); err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM messenger_voice_ring_requests WHERE recipient_account_id=$1 AND created_at>$2`, target.account, now.Add(-voiceRingGlobalWindow)).Scan(&recipientCount); err != nil {
			return err
		}
		// Recipient's aggregate cap is private; suppress generically instead of
		// revealing that other users have been ringing the recipient recently.
		if pair > 0 || sender >= voiceRingGlobalCap {
			return errVoiceSocialRate
		}
		prefs, err := readVoiceSocialPreferences(ctx, tx, target.account)
		if err != nil {
			return err
		}
		expires = now.Add(voiceRingTTL).UTC()
		if _, err = tx.Exec(ctx, `INSERT INTO messenger_voice_ring_requests(sender_account_id,request_id,recipient_account_id,channel_id,sender_session_hash,recipient_session_hash,created_at,expires_at) VALUES($1,$2::uuid,$3,$4::uuid,$5,$6,$7,$8)`, source.account, requestID, target.account, source.channel, sh[:], th[:], now, expires); err != nil {
			return err
		}
		policyVersion = prefs.Version
		emit = recipientCount < voiceRingGlobalCap && voiceRingPolicyMatches(prefs, source.account, policyVersion)
		return nil
	})
	return emit && err == nil, expires, policyVersion, err
}

// A known default revision zero is legitimate; unknown/error is never admitted.
// A changed revision invalidates the old ring even if DND was toggled back off.
func voiceRingPolicyMatches(p VoiceSocialPreferences, sender, expected int64) bool {
	return expected >= 0 && expected <= socialMaxSequence && p.Version == expected && p.permits(sender)
}

// Final optional ring admission shares the recipient's preference transaction
// lock. Never wait behind a preference update, and bound a socket write while
// holding the lock. A database/read failure suppresses the event; only a socket
// write failure closes the socket. Already emitted frames cannot be recalled.
func (s Store) deliverVoiceRing(ctx context.Context, recipient, sender, version int64, expires time.Time, write func(time.Time) error) error {
	if recipient <= 0 || sender <= 0 || recipient == sender || version < 0 || write == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	var writeErr error
	_ = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var locked bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended('messenger:voice-social:'||$1::bigint::text,0))`, recipient).Scan(&locked); err != nil || !locked {
			return err
		}
		p, err := readVoiceSocialPreferences(ctx, tx, recipient)
		if err != nil || !voiceRingPolicyMatches(p, sender, version) {
			return err
		}
		// Use the DB clock for permit expiry, then conservatively translate its
		// remaining duration to the local monotonic clock sampled before SELECT.
		// The final websocket write may not outlive either bound.
		sampled := time.Now()
		var now time.Time
		if err = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		end, _ := ctx.Deadline()
		deadline, valid := voiceRingWriteDeadline(sampled, now, expires, end)
		if !valid || !time.Now().Before(deadline) {
			return nil
		}
		writeErr = write(deadline)
		return writeErr
	})
	return writeErr
}

// A local deadline derived from a trusted DB expiry and a local sample taken
// before reading that clock. No wall-clock equality across services assumed.
func voiceRingWriteDeadline(sampled, dbNow, expires, contextEnd time.Time) (time.Time, bool) {
	if sampled.IsZero() || dbNow.IsZero() || expires.IsZero() || !expires.After(dbNow) || contextEnd.IsZero() {
		return time.Time{}, false
	}
	end := sampled.Add(min(500*time.Millisecond, expires.Sub(dbNow)))
	if contextEnd.Before(end) {
		end = contextEnd
	}
	return end, end.After(sampled)
}
func (s Store) cleanupVoiceRings(ctx context.Context, now time.Time) error {
	_, err := s.DB.Exec(ctx, `DELETE FROM messenger_voice_ring_requests WHERE ctid IN (SELECT ctid FROM messenger_voice_ring_requests WHERE created_at<$1 ORDER BY created_at LIMIT 1000)`, now.Add(-voiceRingRetention))
	return err
}
