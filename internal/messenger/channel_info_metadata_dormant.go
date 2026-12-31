package messenger

// Durable channel Info. Existing title/name and purpose/description remain the actual Channel
// fields. No global/private handle resolver, no synthetic metadata.
import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"phara/internal/platform"
)

const channelInfoMetadataReviewDDL = `ALTER TABLE messenger_channels ADD CONSTRAINT messenger_channels_info_identity UNIQUE(id,kind,visibility);
CREATE TABLE messenger_channel_info_metadata (
 channel_id uuid PRIMARY KEY,
 kind text NOT NULL CHECK(kind IN ('text','voice')),
 visibility text NOT NULL CHECK(visibility IN ('public','private')),
 version bigint NOT NULL CHECK(version BETWEEN 1 AND 9007199254740991),
 header text NOT NULL CHECK(char_length(header)<=240 AND header !~ '[[:cntrl:]]'),
 handle text NOT NULL CHECK(handle='' OR handle ~ '^[a-z][a-z0-9_]{2,31}$'),
 public_handle text GENERATED ALWAYS AS (CASE WHEN visibility='public' AND handle<>'' THEN handle ELSE NULL END) STORED,
 FOREIGN KEY(channel_id,kind,visibility) REFERENCES messenger_channels(id,kind,visibility) ON DELETE CASCADE,
 CONSTRAINT messenger_channel_info_metadata_public_handle UNIQUE(public_handle)
);`

// A private handle is a channel-local editable label; UUID remains the unique
// canonical ID. Public uniqueness is only across public aliases, so a failed
// public rename cannot reveal that a hidden private channel owns a handle.
var channelInfoHandle = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{2,31}$`)

func channelInfoMetadataReviewKey(secret []byte) []byte {
	if len(secret) != 32 {
		return nil
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("phara-messenger-channel-info-metadata-v1"))
	return mac.Sum(nil)
}

type channelInfoMetadataReviewValue struct {
	AccountID       int64  `json:"accountId"`
	ServerScope     string `json:"serverScope"`
	ChannelID       string `json:"channelId"`
	MembershipProof string `json:"membershipProof"`
	ChannelVersion  int64  `json:"channelVersion"`
	Version         int64  `json:"version"`
	Header          string `json:"header"`
	Handle          string `json:"handle"`
	CanManage       bool   `json:"canManage"`
}
type channelInfoMetadataReviewInput struct {
	MembershipProof string  `json:"membershipProof"`
	ChannelVersion  *int64  `json:"channelVersion"`
	Version         *int64  `json:"version"`
	Header          *string `json:"header,omitempty"`
	Handle          *string `json:"handle,omitempty"`
}

func changeChannelInfoMetadataReview(current channelInfoMetadataReviewValue, in channelInfoMetadataReviewInput) (channelInfoMetadataReviewValue, bool, error) {
	if !current.CanManage {
		return current, false, errChannelForbidden
	}
	if in.ChannelVersion == nil || *in.ChannelVersion <= 0 || *in.ChannelVersion > channelPreferenceReviewMaxVersion || in.Version == nil || *in.Version < 0 || *in.Version > channelPreferenceReviewMaxVersion || len(in.MembershipProof) != 43 || (in.Header == nil && in.Handle == nil) {
		return current, false, errChannelInput
	}
	if !channelPreferenceReviewMatches(current.MembershipProof, in.MembershipProof) || current.ChannelVersion != *in.ChannelVersion || current.Version != *in.Version {
		return current, false, errChannelConflict
	}
	next := current
	if in.Header != nil {
		next.Header = strings.TrimSpace(*in.Header)
		if !plainText(next.Header, 240, true) {
			return current, false, errChannelInput
		}
	}
	if in.Handle != nil {
		raw := strings.TrimSpace(*in.Handle)
		if raw != "" {
			raw = strings.TrimPrefix(raw, "@")
			if !channelInfoHandle.MatchString(raw) {
				return current, false, errChannelInput
			}
		}
		next.Handle = strings.ToLower(raw)
	}
	if next.Header == current.Header && next.Handle == current.Handle {
		return current, false, nil
	}
	if current.Version >= channelPreferenceReviewMaxVersion {
		return current, false, errChannelConflict
	}
	next.Version++
	return next, true, nil
}

func channelInfoMetadataConflict(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "messenger_channel_info_metadata_public_handle" {
		return errChannelConflict
	}
	return err
}

func (s Store) channelInfoMetadataReviewWithSchema(ctx context.Context, key []byte, cap platform.Capability, id string, expectedChannelVersion int64, in *channelInfoMetadataReviewInput, exactSchema bool) (channelInfoMetadataReviewValue, error) {
	var out channelInfoMetadataReviewValue
	if expectedChannelVersion <= 0 || expectedChannelVersion > channelPreferenceReviewMaxVersion {
		return out, errChannelInput
	}
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if exactSchema {
			if e := s.ready(ctx, tx); e != nil {
				return e
			}
		}
		if e := s.checkActionSession(ctx, tx, cap); e != nil {
			return e
		}
		access, e := messageChannelAccess(ctx, tx, cap.Subject, id, in != nil)
		if e != nil {
			return e
		}
		if e = s.checkActionSession(ctx, tx, cap); e != nil {
			return e
		}
		channel, e := memberChannel(ctx, tx, cap.Subject, id)
		if e != nil {
			return e
		}
		if channel.Kind == "direct" {
			return errChannelNotFound
		}
		if access.ChannelVersion != expectedChannelVersion || channel.Version != access.ChannelVersion {
			return errChannelConflict
		}
		proof := channelPreferenceReviewProof(key, cap, access.MembershipID, id)
		if proof == "" {
			return errIdentityDenied
		}
		current := channelInfoMetadataReviewValue{AccountID: cap.Subject, ServerScope: cap.ServerScope, ChannelID: id, MembershipProof: proof, ChannelVersion: access.ChannelVersion, CanManage: channel.CanManage}
		e = tx.QueryRow(ctx, `SELECT version,header,handle FROM messenger_channel_info_metadata WHERE channel_id=$1::uuid`, id).Scan(&current.Version, &current.Header, &current.Handle)
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if in != nil {
			next, changed, e := changeChannelInfoMetadataReview(current, *in)
			if e != nil {
				return e
			}
			if changed {
				var tag pgconn.CommandTag
				if current.Version == 0 {
					tag, e = tx.Exec(ctx, `INSERT INTO messenger_channel_info_metadata(channel_id,kind,visibility,version,header,handle) VALUES($1::uuid,$2,$3,$4,$5,$6) ON CONFLICT(channel_id) DO NOTHING`, id, channel.Kind, channel.Visibility, next.Version, next.Header, next.Handle)
				} else {
					tag, e = tx.Exec(ctx, `UPDATE messenger_channel_info_metadata SET version=$2,header=$3,handle=$4 WHERE channel_id=$1::uuid AND version=$5`, id, next.Version, next.Header, next.Handle, current.Version)
				}
				if e != nil {
					return channelInfoMetadataConflict(e)
				}
				if tag.RowsAffected() != 1 {
					return errChannelConflict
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
		return channelInfoMetadataReviewValue{}, err
	}
	return out, nil
}
