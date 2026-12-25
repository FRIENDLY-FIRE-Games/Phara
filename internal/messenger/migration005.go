package messenger

// M005 records references, not copies of protected source messages. All
// source previews are evaluated against the current viewer on demand.
const migration005 = `
ALTER TABLE messenger_messages
 ADD COLUMN thread_root_id uuid,
 ADD COLUMN deleted_at timestamptz,
 ADD COLUMN deleted_by bigint CHECK(deleted_by>0),
 ADD CONSTRAINT messenger_deleted_pair CHECK((deleted_at IS NULL)=(deleted_by IS NULL)),
 ADD CONSTRAINT messenger_thread_not_self CHECK(thread_root_id IS DISTINCT FROM id),
 ADD CONSTRAINT messenger_thread_root_fk FOREIGN KEY(channel_id,thread_root_id) REFERENCES messenger_messages(channel_id,id);
ALTER TABLE messenger_messages DROP CONSTRAINT messenger_messages_plain_text_check;
ALTER TABLE messenger_messages ADD CONSTRAINT messenger_plain_length CHECK(char_length(plain_text) BETWEEN 0 AND 4000);
CREATE INDEX messenger_thread_history ON messenger_messages(channel_id,thread_root_id,message_seq DESC) WHERE deleted_at IS NULL;
CREATE TABLE messenger_message_refs (
 message_id uuid PRIMARY KEY REFERENCES messenger_messages(id),
 source_message_id uuid NOT NULL REFERENCES messenger_messages(id),
 kind text NOT NULL CHECK(kind IN ('reply','quote','forward')),
 source_version bigint NOT NULL CHECK(source_version>0),
 quote_start integer,
 quote_end integer,
 CHECK(source_message_id<>message_id),
 CHECK((kind='quote' AND quote_start IS NOT NULL AND quote_end IS NOT NULL AND quote_start>=0 AND quote_end>quote_start AND quote_end<=4000) OR (kind IN ('reply','forward') AND quote_start IS NULL AND quote_end IS NULL))
);
CREATE INDEX messenger_refs_by_source ON messenger_message_refs(source_message_id);
CREATE TABLE messenger_message_hides (
 message_id uuid NOT NULL REFERENCES messenger_messages(id),
 account_id bigint NOT NULL CHECK(account_id>0),
 hidden_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(message_id,account_id)
);
CREATE INDEX messenger_hides_by_account ON messenger_message_hides(account_id,message_id);
CREATE TABLE messenger_channel_pins (
 channel_id uuid NOT NULL,
 message_id uuid NOT NULL,
 pinned_by bigint NOT NULL CHECK(pinned_by>0),
 pinned_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(channel_id,message_id),
 FOREIGN KEY(channel_id,message_id) REFERENCES messenger_messages(channel_id,id)
);
CREATE INDEX messenger_pins_recent ON messenger_channel_pins(channel_id,pinned_at DESC,message_id);
CREATE TABLE messenger_message_action_audit (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 channel_id uuid NOT NULL,
 message_id uuid NOT NULL,
 actor_id bigint NOT NULL CHECK(actor_id>0),
 action text NOT NULL CHECK(action IN ('delete','pin','unpin')),
 message_version bigint NOT NULL CHECK(message_version>0),
 occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 FOREIGN KEY(channel_id,message_id) REFERENCES messenger_messages(channel_id,id)
);
ALTER TABLE messenger_channel_event_log ADD COLUMN viewer_account_id bigint CHECK(viewer_account_id>0);
-- Never copy source body, title, author or origin ID into events in another
-- channel. Recipients resolve an authorized reference separately every time.

CREATE TABLE messenger_context_revisions(
 account_id bigint PRIMARY KEY CHECK(account_id>0),
 revision bigint NOT NULL DEFAULT 1 CHECK(revision>0 AND revision<=9007199254740991)
);
CREATE FUNCTION messenger_invalidate_member_context() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO messenger_context_revisions(account_id) VALUES(NEW.account_id)
 ON CONFLICT(account_id) DO UPDATE SET revision=messenger_context_revisions.revision+1;
 PERFORM pg_notify('messenger_context_revision',NEW.account_id::text);
 RETURN NULL;
END $$;
CREATE TRIGGER messenger_invalidate_member_context AFTER INSERT OR UPDATE OF left_at ON messenger_channel_members
FOR EACH ROW EXECUTE FUNCTION messenger_invalidate_member_context();
CREATE TRIGGER messenger_invalidate_hide_context AFTER INSERT ON messenger_message_hides
FOR EACH ROW EXECUTE FUNCTION messenger_invalidate_member_context();
CREATE FUNCTION messenger_invalidate_channel_context() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE channel uuid;
DECLARE target bigint;
DECLARE cutoff timestamptz;
DECLARE private_channel boolean;
BEGIN
 IF TG_TABLE_NAME='messenger_channels' THEN channel=NEW.id; ELSE channel=NEW.channel_id; cutoff=NEW.created_at; END IF;
 SELECT visibility='private' INTO private_channel FROM messenger_channels WHERE id=channel;
 FOR target IN SELECT DISTINCT account_id FROM messenger_channel_members WHERE channel_id=channel AND left_at IS NULL AND (NOT private_channel OR cutoff IS NULL OR joined_at<=cutoff) ORDER BY account_id LOOP
  INSERT INTO messenger_context_revisions(account_id) VALUES(target)
  ON CONFLICT(account_id) DO UPDATE SET revision=messenger_context_revisions.revision+1;
  PERFORM pg_notify('messenger_context_revision',target::text);
 END LOOP;
 RETURN NULL;
END $$;
CREATE TRIGGER messenger_invalidate_archive_context AFTER UPDATE OF archived_at,name ON messenger_channels
FOR EACH ROW WHEN(OLD.archived_at IS DISTINCT FROM NEW.archived_at OR OLD.name IS DISTINCT FROM NEW.name) EXECUTE FUNCTION messenger_invalidate_channel_context();
CREATE TRIGGER messenger_invalidate_delete_context AFTER UPDATE OF deleted_at ON messenger_messages
FOR EACH ROW WHEN(OLD.deleted_at IS DISTINCT FROM NEW.deleted_at) EXECUTE FUNCTION messenger_invalidate_channel_context();

INSERT INTO messenger_schema_migrations(version) VALUES(5);
`
