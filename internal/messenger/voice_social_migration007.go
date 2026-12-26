package messenger

// M007 follows F message actions (M005) and H moderation (M006) when those
// branches integrate. Only a recipient's own policy and short-lived ring
// metadata are durable; voice emoji and all media remain transient.
const migration007 = `
CREATE TABLE messenger_voice_social_preferences (
 account_id bigint PRIMARY KEY CHECK(account_id>0),
 version bigint NOT NULL CHECK(version>0),
 ring_enabled boolean NOT NULL,
 do_not_disturb boolean NOT NULL,
 ignored_account_ids bigint[] NOT NULL DEFAULT '{}'::bigint[] CHECK(cardinality(ignored_account_ids)<=100)
);
CREATE TABLE messenger_voice_ring_requests (
 sender_account_id bigint NOT NULL CHECK(sender_account_id>0),
 request_id uuid NOT NULL,
 recipient_account_id bigint NOT NULL CHECK(recipient_account_id>0 AND recipient_account_id<>sender_account_id),
 channel_id uuid NOT NULL REFERENCES messenger_channels(id),
 sender_session_hash bytea NOT NULL CHECK(octet_length(sender_session_hash)=32),
 recipient_session_hash bytea NOT NULL CHECK(octet_length(recipient_session_hash)=32),
 created_at timestamptz NOT NULL,
 expires_at timestamptz NOT NULL CHECK(expires_at>created_at),
 PRIMARY KEY(sender_account_id,request_id)
);
CREATE INDEX messenger_voice_ring_sender_time ON messenger_voice_ring_requests(sender_account_id,created_at DESC);
CREATE INDEX messenger_voice_ring_pair_time ON messenger_voice_ring_requests(sender_account_id,recipient_account_id,created_at DESC);
CREATE INDEX messenger_voice_ring_recipient_time ON messenger_voice_ring_requests(recipient_account_id,created_at DESC);
CREATE INDEX messenger_voice_ring_retention ON messenger_voice_ring_requests(created_at);
INSERT INTO messenger_schema_migrations(version) VALUES(7);
`
