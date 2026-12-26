package messenger

// M006 follows E/F M004/M005. Wire into Store.Migrate only after those exact
// predecessors are integrated; this independent H branch never deploys alone.
const migration006 = `
CREATE TABLE messenger_voice_moderation (
 channel_id uuid NOT NULL REFERENCES messenger_channels(id),
 account_id bigint NOT NULL CHECK(account_id>0),
 muted boolean NOT NULL,
 actor_id bigint NOT NULL CHECK(actor_id>0),
 version bigint NOT NULL DEFAULT 1 CHECK(version>0),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(channel_id,account_id)
);
CREATE TABLE messenger_voice_moderation_audit (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 channel_id uuid NOT NULL REFERENCES messenger_channels(id),
 account_id bigint NOT NULL CHECK(account_id>0),
 actor_id bigint NOT NULL CHECK(actor_id>0),
 muted boolean NOT NULL,
 version bigint NOT NULL CHECK(version>0),
 committed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(channel_id,account_id,version)
);
CREATE INDEX messenger_voice_moderation_audit_channel ON messenger_voice_moderation_audit(channel_id,id DESC);
INSERT INTO messenger_schema_migrations(version) VALUES(6);
`
