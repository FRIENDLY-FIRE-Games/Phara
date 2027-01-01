-- Discussions review candidate, unregistered. Apply ONLY to a disposable review
-- fixture until a separately numbered schema and exact catalog/restore gate exist.
CREATE TABLE messenger_draft_discussion_follows (
 membership_id bigint NOT NULL,
 channel_id uuid NOT NULL,
 account_id bigint NOT NULL CHECK(account_id>0),
 root_id uuid NOT NULL,
 followed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(membership_id,root_id),
 FOREIGN KEY(membership_id,channel_id,account_id) REFERENCES messenger_channel_members(id,channel_id,account_id),
 FOREIGN KEY(channel_id,root_id) REFERENCES messenger_messages(channel_id,id)
);
CREATE INDEX messenger_draft_discussion_follows_account ON messenger_draft_discussion_follows(account_id,channel_id,root_id);
