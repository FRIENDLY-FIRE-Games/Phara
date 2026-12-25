package messenger

// M003 stores the canonical message and its durable realtime outbox in one
// transaction. Separate event/message sequences allow E/F to add other event
// types without shifting a message cursor. No cross-database foreign keys.
const migration003 = `
CREATE TABLE messenger_channel_streams (
 channel_id uuid PRIMARY KEY REFERENCES messenger_channels(id),
 message_seq bigint NOT NULL DEFAULT 0 CHECK(message_seq>=0 AND message_seq<=9007199254740991),
 event_seq bigint NOT NULL DEFAULT 0 CHECK(event_seq>=message_seq AND event_seq<=9007199254740991)
);
CREATE TABLE messenger_messages (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 channel_id uuid NOT NULL REFERENCES messenger_channels(id),
 message_seq bigint NOT NULL CHECK(message_seq>0 AND message_seq<=9007199254740991),
 author_id bigint NOT NULL CHECK(author_id>0),
 client_message_id uuid NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 version bigint NOT NULL DEFAULT 1 CHECK(version>0),
 schema_version integer NOT NULL CHECK(schema_version=1),
 body_json jsonb NOT NULL CHECK(octet_length(body_json::text)<=65536),
 plain_text text NOT NULL CHECK(char_length(plain_text) BETWEEN 1 AND 4000),
 request_hash bytea NOT NULL CHECK(octet_length(request_hash)=32),
 UNIQUE(channel_id,message_seq),
 UNIQUE(author_id,client_message_id),
 UNIQUE(channel_id,id)
);
CREATE TABLE messenger_channel_event_log (
 channel_id uuid NOT NULL REFERENCES messenger_channels(id),
 event_seq bigint NOT NULL CHECK(event_seq>0 AND event_seq<=9007199254740991),
 event_type text NOT NULL CHECK(char_length(event_type) BETWEEN 1 AND 64),
 message_id uuid,
 occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(channel_id,event_seq),
 CHECK(event_type<>'message.created' OR message_id IS NOT NULL),
 FOREIGN KEY(channel_id,message_id) REFERENCES messenger_messages(channel_id,id)
);
CREATE UNIQUE INDEX messenger_one_created_event ON messenger_channel_event_log(message_id) WHERE event_type='message.created';
ALTER TABLE messenger_channel_members ADD CONSTRAINT messenger_member_scope_unique UNIQUE(id,channel_id,account_id);
-- D only persists actual subscriber cursor ACKs; it never claims earlier
-- history or individual recipient read receipts. Exact ranges/lists are M004.
CREATE TABLE messenger_stream_acknowledgements (
 membership_id bigint PRIMARY KEY,
 channel_id uuid NOT NULL REFERENCES messenger_channels(id),
 account_id bigint NOT NULL CHECK(account_id>0),
 event_seq bigint NOT NULL CHECK(event_seq>=0 AND event_seq<=9007199254740991),
 acknowledged_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 FOREIGN KEY(membership_id,channel_id,account_id) REFERENCES messenger_channel_members(id,channel_id,account_id)
);
CREATE INDEX messenger_ack_by_channel ON messenger_stream_acknowledgements(channel_id,account_id);
-- Wake subscribers immediately on committed ACL changes, with polling as
-- recovery. No message content or identity data appears in NOTIFY.
CREATE FUNCTION messenger_channel_membership_wake() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 PERFORM pg_notify('messenger_channel_events',NEW.channel_id::text);
 RETURN NULL;
END $$;
CREATE TRIGGER messenger_channel_membership_wake AFTER INSERT OR UPDATE OF left_at ON messenger_channel_members
FOR EACH ROW EXECUTE FUNCTION messenger_channel_membership_wake();
CREATE FUNCTION messenger_channel_archive_wake() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 PERFORM pg_notify('messenger_channel_events',NEW.id::text);
 RETURN NULL;
END $$;
CREATE TRIGGER messenger_channel_archive_wake AFTER UPDATE OF archived_at ON messenger_channels
FOR EACH ROW EXECUTE FUNCTION messenger_channel_archive_wake();
INSERT INTO messenger_schema_migrations(version) VALUES(3);
`
