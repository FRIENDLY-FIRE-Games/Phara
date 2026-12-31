package messenger

// Shared preference contract. The legacy review DDL below exists only for isolated tests; registered M011 owns actual schema.
import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

const channelPreferenceReviewMaxVersion int64 = 9007199254740991
const channelPreferenceReviewDDL = `CREATE TABLE messenger_channel_personal_preferences (
 membership_id bigint PRIMARY KEY REFERENCES messenger_channel_members(id) ON DELETE CASCADE,
 version bigint NOT NULL CHECK(version BETWEEN 1 AND 9007199254740991),
 favorite boolean NOT NULL,
 mute_requested boolean NOT NULL,
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);`

// The caller obtains actor/server/session from the existing channelRequest,
// never from JSON. The proof is issuance/current membership, not permission.
// A future bootstrap derives this key separately from the service credential.
func channelPreferenceReviewKey(secret []byte) []byte {
	if len(secret) != 32 {
		return nil
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("phara-messenger-channel-personal-preference-v1"))
	return mac.Sum(nil)
}
func channelPreferenceReviewProof(key []byte, cap platform.Capability, membership int64, channel string) string {
	if len(key) != 32 || cap.Subject <= 0 || cap.SessionEpoch <= 0 || membership <= 0 || !platform.ValidID(cap.ServerScope) || !platform.ValidID(cap.SessionID) || !platform.ValidID(channel) {
		return ""
	}
	mac := hmac.New(sha256.New, key)
	payload, _ := json.Marshal([]any{"channel-personal-preference-membership-v1", cap.ServerScope, cap.Subject, cap.SessionID, cap.SessionEpoch, membership, channel})
	mac.Write(payload)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
func channelPreferenceReviewMatches(want, got string) bool {
	return len(want) == 43 && len(got) == 43 && hmac.Equal([]byte(want), []byte(got))
}

type channelPreferenceReviewValue struct {
	AccountID       int64  `json:"accountId"`
	ServerScope     string `json:"serverScope"`
	ChannelID       string `json:"channelId"`
	MembershipProof string `json:"membershipProof"`
	Version         int64  `json:"version"`
	Favorite        bool   `json:"favorite"`
	MuteRequested   bool   `json:"muteRequested"` // persistence proposal, never an effective mute receipt
}
type channelPreferenceReviewInput struct {
	MembershipProof string `json:"membershipProof"`
	Version         *int64 `json:"version"`
	Favorite        *bool  `json:"favorite,omitempty"`
	MuteRequested   *bool  `json:"muteRequested,omitempty"`
}

func channelPreferenceReviewChange(current channelPreferenceReviewValue, in channelPreferenceReviewInput) (channelPreferenceReviewValue, bool, error) {
	if in.Version == nil || *in.Version < 0 || *in.Version > channelPreferenceReviewMaxVersion || len(in.MembershipProof) != 43 || (in.Favorite == nil && in.MuteRequested == nil) {
		return current, false, errChannelInput
	}
	if in.MuteRequested != nil {
		return current, false, errChannelForbidden
	}
	if !channelPreferenceReviewMatches(current.MembershipProof, in.MembershipProof) || current.Version != *in.Version {
		return current, false, errChannelConflict
	}
	next := current
	if in.Favorite != nil {
		next.Favorite = *in.Favorite
	}
	if in.MuteRequested != nil {
		next.MuteRequested = *in.MuteRequested
	}
	if next.Favorite == current.Favorite && next.MuteRequested == current.MuteRequested {
		return current, false, nil
	}
	if current.Version >= channelPreferenceReviewMaxVersion {
		return current, false, errChannelConflict
	}
	next.Version++
	return next, true, nil
}

// Read and write are independent of category/order preferences, receipts, and
// message history. Membership row identity changes on leave/rejoin. Retain the
// versioned row even when both flags revert to false (no version-zero ABA).
// Ordinary mounting always requires exact schema11 in this transaction.
func (s Store) channelPreferenceReviewWithSchema(ctx context.Context, key []byte, cap platform.Capability, channel string, in *channelPreferenceReviewInput, exactSchema bool) (channelPreferenceReviewValue, error) {
	var out channelPreferenceReviewValue
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if exactSchema {
			if e := s.ready(ctx, tx); e != nil {
				return e
			}
		}
		// Existing lockChannel/messageChannelAccess serializes membership/archive
		// changes with preference CAS. No public-directory access or admin override.
		if e := s.checkActionSession(ctx, tx, cap); e != nil {
			return e
		}
		access, e := messageChannelAccess(ctx, tx, cap.Subject, channel, in != nil)
		if e != nil {
			return e
		}
		if e = s.checkActionSession(ctx, tx, cap); e != nil {
			return e
		}
		currentChannel, e := memberChannel(ctx, tx, cap.Subject, channel)
		if e != nil {
			return e
		}
		if currentChannel.Kind == "direct" {
			return errChannelNotFound
		}
		proof := channelPreferenceReviewProof(key, cap, access.MembershipID, channel)
		if proof == "" {
			return errIdentityDenied
		}
		current := channelPreferenceReviewValue{AccountID: cap.Subject, ServerScope: cap.ServerScope, ChannelID: channel, MembershipProof: proof}
		e = tx.QueryRow(ctx, `SELECT version,favorite,mute_requested FROM messenger_channel_personal_preferences WHERE membership_id=$1`, access.MembershipID).Scan(&current.Version, &current.Favorite, &current.MuteRequested)
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if errors.Is(e, pgx.ErrNoRows) {
			current.Version = 0
			current.Favorite = false
			current.MuteRequested = false
		}
		if in != nil {
			next, changed, e := channelPreferenceReviewChange(current, *in)
			if e != nil {
				return e
			}
			if changed {
				if current.Version == 0 {
					tag, e := tx.Exec(ctx, `INSERT INTO messenger_channel_personal_preferences(membership_id,version,favorite,mute_requested) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, access.MembershipID, next.Version, next.Favorite, next.MuteRequested)
					if e != nil {
						return e
					}
					if tag.RowsAffected() != 1 {
						return errChannelConflict
					}
				} else {
					tag, e := tx.Exec(ctx, `UPDATE messenger_channel_personal_preferences SET version=$2,favorite=$3,mute_requested=$4,updated_at=clock_timestamp() WHERE membership_id=$1 AND version=$5`, access.MembershipID, next.Version, next.Favorite, next.MuteRequested, current.Version)
					if e != nil {
						return e
					}
					if tag.RowsAffected() != 1 {
						return errChannelConflict
					}
				}
				current = next
			}
		}
		if e = s.checkActionSession(ctx, tx, cap); e != nil {
			return e
		}
		out = current
		return nil
	})
	if err != nil {
		return channelPreferenceReviewValue{}, err
	}
	return out, nil
}
