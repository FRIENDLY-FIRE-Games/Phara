package messenger

// M002 belongs exclusively to the messenger database. Account IDs are stable
// platform references, deliberately not foreign keys into workspace tables.
const migration002 = `
CREATE TABLE messenger_channels (
 id uuid PRIMARY KEY,
 kind text NOT NULL CHECK(kind IN ('text','voice','direct')),
 visibility text NOT NULL CHECK(visibility IN ('public','private','direct')),
 name text NOT NULL CHECK(char_length(name)<=100),
 description text NOT NULL DEFAULT '' CHECK(char_length(description)<=500),
 emoji text NOT NULL DEFAULT '' CHECK(char_length(emoji)<=80),
 creator_id bigint NOT NULL CHECK(creator_id>0),
 version bigint NOT NULL DEFAULT 1 CHECK(version>0),
 archived_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK((kind='direct' AND visibility='direct' AND name='' AND description='' AND emoji='') OR
       (kind IN ('text','voice') AND visibility IN ('public','private') AND char_length(btrim(name))>0))
);
CREATE INDEX messenger_public_directory ON messenger_channels(lower(name),id) WHERE visibility='public' AND archived_at IS NULL;
CREATE TABLE messenger_channel_members (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 channel_id uuid NOT NULL REFERENCES messenger_channels(id),
 account_id bigint NOT NULL CHECK(account_id>0),
 role text NOT NULL CHECK(role IN ('creator','member')),
 joined_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 left_at timestamptz,
 CHECK(left_at IS NULL OR left_at>=joined_at)
);
CREATE UNIQUE INDEX messenger_channel_member_current ON messenger_channel_members(channel_id,account_id) WHERE left_at IS NULL;
CREATE INDEX messenger_channel_member_account ON messenger_channel_members(account_id,channel_id) WHERE left_at IS NULL;
CREATE INDEX messenger_channel_member_history ON messenger_channel_members(channel_id,account_id,joined_at);
CREATE TABLE messenger_direct_pairs (
 account_low bigint NOT NULL CHECK(account_low>0),
 account_high bigint NOT NULL CHECK(account_high>account_low),
 channel_id uuid NOT NULL UNIQUE REFERENCES messenger_channels(id),
 PRIMARY KEY(account_low,account_high)
);
CREATE TABLE messenger_navigation_preferences (
 account_id bigint PRIMARY KEY CHECK(account_id>0),
 version bigint NOT NULL DEFAULT 0 CHECK(version>=0)
);
CREATE TABLE messenger_categories (
 account_id bigint NOT NULL REFERENCES messenger_navigation_preferences(account_id) ON DELETE CASCADE,
 id text NOT NULL CHECK(char_length(id) BETWEEN 1 AND 64),
 name text NOT NULL CHECK(char_length(btrim(name)) BETWEEN 1 AND 80),
 collapsed boolean NOT NULL DEFAULT false,
 position integer NOT NULL CHECK(position>=0),
 PRIMARY KEY(account_id,id), UNIQUE(account_id,position)
);
CREATE TABLE messenger_category_items (
 account_id bigint NOT NULL,
 category_id text NOT NULL,
 channel_id uuid NOT NULL REFERENCES messenger_channels(id),
 position integer NOT NULL CHECK(position>=0),
 PRIMARY KEY(account_id,channel_id), UNIQUE(account_id,category_id,position),
 FOREIGN KEY(account_id,category_id) REFERENCES messenger_categories(account_id,id) ON DELETE CASCADE
);
CREATE TABLE messenger_direct_preferences (
 account_id bigint NOT NULL REFERENCES messenger_navigation_preferences(account_id) ON DELETE CASCADE,
 channel_id uuid NOT NULL REFERENCES messenger_channels(id),
 position integer NOT NULL CHECK(position>=0),
 PRIMARY KEY(account_id,channel_id), UNIQUE(account_id,position)
);
INSERT INTO messenger_schema_migrations(version) VALUES(2);
`
