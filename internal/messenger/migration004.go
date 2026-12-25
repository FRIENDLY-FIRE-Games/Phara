package messenger

// M004 records only explicit recipient acknowledgements, never rows for all
// possible recipients at send time. Compact int8 multiranges preserve gaps
// from partially visible pages, and append-only first-ack ranges preserve the
// exact server timestamp even when devices acknowledge out of sequence.
const migration004 = `
CREATE TABLE messenger_receipt_checkpoints (
 membership_id bigint PRIMARY KEY,
 channel_id uuid NOT NULL,
 account_id bigint NOT NULL CHECK(account_id>0),
 delivered int8multirange NOT NULL DEFAULT '{}'::int8multirange,
 read_ranges int8multirange NOT NULL DEFAULT '{}'::int8multirange,
 CHECK(read_ranges <@ delivered),
 FOREIGN KEY(membership_id,channel_id,account_id) REFERENCES messenger_channel_members(id,channel_id,account_id)
);
CREATE INDEX messenger_receipt_channel ON messenger_receipt_checkpoints(channel_id,account_id);
CREATE TABLE messenger_receipt_ranges (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 membership_id bigint NOT NULL REFERENCES messenger_receipt_checkpoints(membership_id),
 state text NOT NULL CHECK(state IN ('delivered','read')),
 ranges int8multirange NOT NULL CHECK(NOT isempty(ranges)),
 acknowledged_at timestamptz NOT NULL
);
CREATE INDEX messenger_receipt_range_member ON messenger_receipt_ranges(membership_id,state,acknowledged_at);
CREATE INDEX messenger_receipt_range_contains ON messenger_receipt_ranges USING gist(ranges);
CREATE TABLE messenger_message_reactions (
 message_id uuid NOT NULL,
 channel_id uuid NOT NULL,
 membership_id bigint NOT NULL,
 account_id bigint NOT NULL CHECK(account_id>0),
 emoji text NOT NULL CHECK(char_length(emoji) BETWEEN 1 AND 80),
 reacted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(message_id,account_id,emoji),
 FOREIGN KEY(channel_id,message_id) REFERENCES messenger_messages(channel_id,id),
 FOREIGN KEY(membership_id,channel_id,account_id) REFERENCES messenger_channel_members(id,channel_id,account_id)
);
CREATE INDEX messenger_reactions_membership ON messenger_message_reactions(membership_id,message_id);
-- Receipt and reaction events contain bounded opaque affected message IDs only.
-- At replay, intersect with the current viewer's visible message interval.
ALTER TABLE messenger_channel_event_log ADD COLUMN message_ids uuid[] NOT NULL DEFAULT '{}'::uuid[] CHECK(cardinality(message_ids)<=100);
CREATE INDEX messenger_message_search ON messenger_messages USING gin(to_tsvector('simple'::regconfig,plain_text));
CREATE INDEX messenger_message_unread ON messenger_messages(channel_id,created_at,message_seq);
INSERT INTO messenger_schema_migrations(version) VALUES(4);
`
