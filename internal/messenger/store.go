package messenger

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
	"phara/internal/schema11"
	"phara/internal/schema13"
	"phara/internal/schema72"
	"phara/internal/schema73"
)

const schemaVersion = schema13.MessengerVersion

//go:embed migrations/010_quiet_authority.sql
var migration010Quiet string

//go:embed migrations/011_channel_info.sql
var migration011ChannelInfo string

func requireM013Approval() error {
	if len(schema13.CatalogPin) != 64 || os.Getenv("PHARA_MESSENGER_M013_APPROVAL") != schema13.CatalogPin {
		return errors.New("M013 migration requires separately reviewed paired maintenance approval")
	}
	return nil
}

func requireM012Approval() error {
	if os.Getenv("PHARA_MESSENGER_M012_APPROVAL") != schema73.MessengerPin {
		return errors.New("M012 migration requires separately reviewed paired maintenance approval")
	}
	return nil
}

func requireM011Approval() error {
	if len(schema11.CatalogPin) != 64 || os.Getenv("PHARA_MESSENGER_M011_APPROVAL") != schema11.CatalogPin {
		return errors.New("M011 channel info migration requires separately reviewed maintenance approval")
	}
	return nil
}

func requireM010Approval() error {
	if os.Getenv("PHARA_MESSENGER_M010_APPROVAL") != schema72.MessengerPin {
		return errors.New("M010 quiet migration requires separately reviewed paired maintenance approval")
	}
	return nil
}

const migration001 = `
CREATE TABLE messenger_schema_migrations(version integer PRIMARY KEY);
CREATE TABLE messenger_platform_config(singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),server_scope uuid NOT NULL UNIQUE);
CREATE TABLE messenger_webhook_inbox(
 source text NOT NULL CHECK(source='identity'),event_id uuid NOT NULL,body_hash bytea NOT NULL CHECK(octet_length(body_hash)=32),
 event_type text NOT NULL,aggregate_id text NOT NULL,aggregate_version bigint NOT NULL CHECK(aggregate_version>0),
 received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(source,event_id),UNIQUE(source,aggregate_id,aggregate_version)
);
CREATE TABLE messenger_webhook_nonces(
 source text NOT NULL CHECK(source='identity'),key_id text NOT NULL,nonce uuid NOT NULL,
 event_id uuid NOT NULL,body_hash bytea NOT NULL CHECK(octet_length(body_hash)=32),expires_at timestamptz NOT NULL,
 PRIMARY KEY(source,key_id,nonce)
);
CREATE INDEX messenger_webhook_nonce_expiry ON messenger_webhook_nonces(expires_at);
CREATE TABLE messenger_identity_projection(
 aggregate_id text PRIMARY KEY,aggregate_version bigint NOT NULL CHECK(aggregate_version>0),event_type text NOT NULL,
 payload jsonb NOT NULL CHECK(octet_length(payload::text)<=1024),updated_at timestamptz NOT NULL,
 needs_snapshot boolean NOT NULL DEFAULT false,snapshot_attempts integer NOT NULL DEFAULT 0,next_snapshot_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX messenger_identity_pending_snapshot ON messenger_identity_projection(next_snapshot_at) WHERE needs_snapshot;
CREATE TABLE messenger_session_revocations(
 session_id uuid PRIMARY KEY,account_id bigint NOT NULL CHECK(account_id>0),session_epoch bigint NOT NULL CHECK(session_epoch>0)
);
INSERT INTO messenger_schema_migrations(version) VALUES(1);
`

type Store struct {
	DB                *pgxpool.Pool
	Scope             string
	discussionsReview bool
}

func (s Store) Migrate(ctx context.Context) error { return s.migrate(ctx, schemaVersion) }

// Internal historical targets only for exact synthetic regressions of schema10, schema11 and schema12.
// No ordinary startup or exported caller can choose an older target.
func (s Store) migrate(ctx context.Context, target int) error {
	if target != schema72.MessengerVersion && target != schema11.MessengerVersion && target != schema73.MessengerVersion && target != schemaVersion {
		return errors.New("unsupported private migration target")
	}
	if !platform.ValidID(s.Scope) {
		return platform.ErrEvent
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(719780326240991)`); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT to_regclass('messenger_schema_migrations') IS NOT NULL`).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			if target == schemaVersion {
				if err := requireM013Approval(); err != nil {
					return err
				}
			}
			if target >= schema73.MessengerVersion {
				if err := requireM012Approval(); err != nil {
					return err
				}
			}
			if target >= schema11.MessengerVersion {
				if err := requireM011Approval(); err != nil {
					return err
				}
			}
			if err := requireM010Approval(); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, migration001); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO messenger_platform_config(server_scope) VALUES($1::uuid)`, s.Scope); err != nil {
				return err
			}
		}
		var version int
		var scope string
		if err := tx.QueryRow(ctx, `SELECT (SELECT COALESCE(max(version),0) FROM messenger_schema_migrations),server_scope::text FROM messenger_platform_config WHERE singleton`).Scan(&version, &scope); err != nil {
			return err
		}
		if scope != s.Scope || version < 1 || version > target {
			return errors.New("messenger database scope or schema mismatch")
		}
		if version == target {
			switch target {
			case schemaVersion:
				return schema13.CheckTx(ctx, tx, s.Scope)
			case schema73.MessengerVersion:
				return schema73.CheckMessengerTx(ctx, tx, s.Scope)
			case schema11.MessengerVersion:
				return schema11.CheckTx(ctx, tx, s.Scope)
			default:
				return schema72.CheckMessengerTx(ctx, tx, s.Scope)
			}
		}
		if target == schemaVersion {
			if err := requireM013Approval(); err != nil {
				return err
			}
		}
		if target >= schema73.MessengerVersion && version < schema73.MessengerVersion {
			if err := requireM012Approval(); err != nil {
				return err
			}
		}
		if target >= schema11.MessengerVersion && version < schema11.MessengerVersion {
			if err := requireM011Approval(); err != nil {
				return err
			}
		}
		if version == schema73.MessengerVersion {
			return schema13.MigrateTx(ctx, tx, s.Scope, os.Getenv("PHARA_MESSENGER_M013_APPROVAL"))
		}
		if version == schema11.MessengerVersion {
			return s.migrateAfter11(ctx, tx, target)
		}
		if version < schema72.MessengerVersion {
			if err := requireM010Approval(); err != nil {
				return err
			}
			if version == 1 {
				if _, err := tx.Exec(ctx, migration002); err != nil {
					return err
				}
			}
			if version <= 2 {
				if _, err := tx.Exec(ctx, migration003); err != nil {
					return err
				}
			}
			if version <= 3 {
				if _, err := tx.Exec(ctx, migration004); err != nil {
					return err
				}
			}
			if version <= 4 {
				if _, err := tx.Exec(ctx, migration005); err != nil {
					return err
				}
			}
			if version <= 5 {
				if _, err := tx.Exec(ctx, migration006); err != nil {
					return err
				}
			}
			if version <= 6 {
				if _, err := tx.Exec(ctx, migration007); err != nil {
					return err
				}
			}
			if version <= 7 {
				if _, err := tx.Exec(ctx, migration008); err != nil {
					return err
				}
			}
			if version <= 8 {
				if _, err := tx.Exec(ctx, migration009); err != nil {
					return err
				}
			}
			if err := schema72.CheckMessengerPredecessor(ctx, tx, s.Scope); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, migration010Quiet); err != nil {
				return err
			}
		}
		if err := schema72.CheckMessengerTx(ctx, tx, s.Scope); err != nil {
			return err
		}
		if target == schema72.MessengerVersion {
			return nil
		}
		if _, err := tx.Exec(ctx, migration011ChannelInfo); err != nil {
			return err
		}
		if err := schema11.CheckTx(ctx, tx, s.Scope); err != nil {
			return err
		}
		if target == schema11.MessengerVersion {
			return nil
		}
		return s.migrateAfter11(ctx, tx, target)
	})
}

// Historical fixture targets stop at their own exact catalogue. Only an explicit
// M013 approval enables admission of the new ledger; no capability is toggled.
func (s Store) migrateAfter11(ctx context.Context, tx pgx.Tx, target int) error {
	if err := schema73.MigrateMessengerTx(ctx, tx, s.Scope, os.Getenv("PHARA_MESSENGER_M012_APPROVAL")); err != nil {
		return err
	}
	if target == schema73.MessengerVersion {
		return nil
	}
	return schema13.MigrateTx(ctx, tx, s.Scope, os.Getenv("PHARA_MESSENGER_M013_APPROVAL"))
}

type queryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func (s Store) ready(ctx context.Context, tx pgx.Tx) error {
	return schema13.CheckTx(ctx, tx, s.Scope)
}
func (s Store) Ready(ctx context.Context) error {
	return schema13.Check(ctx, s.DB, s.Scope)
}

type Receipt struct {
	Duplicate bool `json:"duplicate"`
	Applied   bool `json:"applied"`
}

func (s Store) Receive(ctx context.Context, v platform.VerifiedEvent, now time.Time) (Receipt, error) {
	var result Receipt
	e := v.Event
	if e.ServerScope != s.Scope || !e.Valid(s.Scope, now) || !platform.ValidKeyID(v.KeyID) || !platform.ValidID(v.Nonce) || v.Timestamp.Before(now.Add(-platform.ReplayWindow)) || v.Timestamp.After(now.Add(platform.ReplayWindow)) {
		return result, platform.ErrEvent
	}
	digest := sha256.Sum256(v.Body)
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		// Bind nonce to the exact event and body. A genuine retry with a new nonce
		// is idempotent, while reuse for any other event/body fails.
		tag, err := tx.Exec(ctx, `INSERT INTO messenger_webhook_nonces(source,key_id,nonce,event_id,body_hash,expires_at)
  VALUES($1,$2,$3::uuid,$4::uuid,$5,$6) ON CONFLICT DO NOTHING`, e.Source, v.KeyID, v.Nonce, e.EventID, digest[:], v.Timestamp.Add(platform.ReplayWindow+time.Second))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var same bool
			if err = tx.QueryRow(ctx, `SELECT event_id=$4::uuid AND body_hash=$5 FROM messenger_webhook_nonces WHERE source=$1 AND key_id=$2 AND nonce=$3::uuid`, e.Source, v.KeyID, v.Nonce, e.EventID, digest[:]).Scan(&same); err != nil || !same {
				return platform.ErrEvent
			}
		}
		tag, err = tx.Exec(ctx, `INSERT INTO messenger_webhook_inbox(source,event_id,body_hash,event_type,aggregate_id,aggregate_version)
   VALUES($1,$2::uuid,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, e.Source, e.EventID, digest[:], e.Type, e.AggregateID, e.AggregateVersion)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var same bool
			if err = tx.QueryRow(ctx, `SELECT body_hash=$3 FROM messenger_webhook_inbox WHERE source=$1 AND event_id=$2::uuid`, e.Source, e.EventID, digest[:]).Scan(&same); err != nil || !same {
				return platform.ErrEvent
			}
			result.Duplicate = true
			return nil
		}
		tag, err = tx.Exec(ctx, `INSERT INTO messenger_identity_projection(aggregate_id,aggregate_version,event_type,payload,updated_at,needs_snapshot)
   VALUES($1,$2::bigint,$3,$4,$5,$2::bigint>1 AND $3<>'identity.session.revoked')
   ON CONFLICT (aggregate_id) DO UPDATE SET aggregate_version=excluded.aggregate_version,event_type=excluded.event_type,payload=excluded.payload,updated_at=excluded.updated_at,
    needs_snapshot=excluded.event_type<>'identity.session.revoked' AND (messenger_identity_projection.needs_snapshot OR excluded.aggregate_version>messenger_identity_projection.aggregate_version+1),
    next_snapshot_at=clock_timestamp(),snapshot_attempts=0
   WHERE messenger_identity_projection.aggregate_version<excluded.aggregate_version`, e.AggregateID, e.AggregateVersion, e.Type, e.Payload, e.OccurredAt)
		if err != nil {
			return err
		}
		result.Applied = tag.RowsAffected() == 1
		if e.Type == "identity.session.revoked" {
			var payload platform.SessionPayload
			if json.Unmarshal(e.Payload, &payload) != nil {
				return platform.ErrEvent
			}
			tag, err = tx.Exec(ctx, `INSERT INTO messenger_session_revocations(session_id,account_id,session_epoch) VALUES($1::uuid,$2,$3)
    ON CONFLICT (session_id) DO UPDATE SET session_epoch=GREATEST(messenger_session_revocations.session_epoch,excluded.session_epoch)
    WHERE messenger_session_revocations.account_id=excluded.account_id`, payload.SessionID, payload.AccountID, payload.SessionEpoch)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return platform.ErrEvent
			}
		}
		return nil
	})
	return result, err
}

func (s Store) Revoked(ctx context.Context, c platform.Capability) (bool, error) {
	return s.revoked(ctx, s.DB, c)
}
func (s Store) revoked(ctx context.Context, q queryer, c platform.Capability) (bool, error) {
	if c.ServerScope != s.Scope {
		return true, nil
	}
	var denied bool
	err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM messenger_session_revocations WHERE session_id=$1::uuid AND (account_id<>$2 OR session_epoch >= $3))
 OR EXISTS(SELECT 1 FROM messenger_identity_projection WHERE aggregate_id='account:'||$2::text AND event_type='identity.account.disabled')`, c.SessionID, c.Subject, c.SessionEpoch).Scan(&denied)
	return denied, err
}
func (s Store) CleanupNonces(ctx context.Context, now time.Time) error {
	_, err := s.DB.Exec(ctx, `DELETE FROM messenger_webhook_nonces WHERE expires_at < $1`, now)
	if err != nil {
		return err
	}
	return s.cleanupVoiceRings(ctx, now)
}
