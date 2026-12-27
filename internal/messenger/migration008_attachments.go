package messenger

// M008 keeps small message attachments inside the independent messenger DB.
// A message and its files commit atomically; there is no staged upload or
// filesystem object to orphan. A global delete transaction purges the bytes.
const migration008 = `
CREATE TABLE messenger_message_attachments (
 id uuid PRIMARY KEY,
 channel_id uuid NOT NULL,
 message_id uuid NOT NULL,
 position smallint NOT NULL CHECK(position BETWEEN 1 AND 4),
 filename text NOT NULL CHECK(octet_length(filename) BETWEEN 1 AND 192),
 content_type text NOT NULL CHECK(content_type IN ('application/octet-stream','application/pdf','image/png','image/jpeg','image/gif','image/webp','text/plain','audio/mpeg','audio/ogg','audio/wav','video/mp4','video/webm')),
 size integer NOT NULL CHECK(size BETWEEN 1 AND 5242880),
 data bytea NOT NULL CHECK(octet_length(data)=size),
 FOREIGN KEY(channel_id,message_id) REFERENCES messenger_messages(channel_id,id) ON DELETE CASCADE,
 UNIQUE(message_id,position)
);
CREATE INDEX messenger_attachment_channel ON messenger_message_attachments(channel_id);
CREATE FUNCTION messenger_delete_message_attachments() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 DELETE FROM messenger_message_attachments WHERE channel_id=NEW.channel_id AND message_id=NEW.id;
 RETURN NULL;
END $$;
CREATE TRIGGER messenger_delete_message_attachments AFTER UPDATE OF deleted_at ON messenger_messages
FOR EACH ROW WHEN(OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL) EXECUTE FUNCTION messenger_delete_message_attachments();
INSERT INTO messenger_schema_migrations(version) VALUES(8);
`
