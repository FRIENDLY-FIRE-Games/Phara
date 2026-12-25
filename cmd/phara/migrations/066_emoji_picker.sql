CREATE TABLE phara_custom_emojis (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    public_id text NOT NULL UNIQUE CHECK (public_id ~ '^[A-Za-z0-9_-]{22}$'),
    owner_id bigint REFERENCES phara_accounts(id) ON DELETE SET NULL,
    name text NOT NULL UNIQUE CHECK (char_length(name) BETWEEN 1 AND 32),
    image_bytes bytea NOT NULL CHECK (octet_length(image_bytes) BETWEEN 1 AND 100000),
    archived boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Keep archived IDs and images: existing documents must never lose an icon.
CREATE INDEX phara_custom_emojis_owner ON phara_custom_emojis(owner_id);

CREATE TABLE phara_emoji_categories (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 48),
    name_key text NOT NULL,
    items text[] NOT NULL DEFAULT '{}' CHECK (cardinality(items) <= 128)
);
CREATE UNIQUE INDEX phara_emoji_category_name ON phara_emoji_categories(account_id, name_key);

CREATE TABLE phara_emoji_preferences (
    account_id bigint PRIMARY KEY REFERENCES phara_accounts(id) ON DELETE CASCADE,
    tone smallint NOT NULL DEFAULT 0 CHECK (tone BETWEEN 0 AND 6)
);
CREATE TABLE phara_emoji_usage (
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    value text NOT NULL CHECK (char_length(value) BETWEEN 1 AND 32),
    uses integer NOT NULL CHECK (uses > 0),
    last_used timestamptz NOT NULL,
    PRIMARY KEY (account_id, value)
);
INSERT INTO phara_schema_migrations(version) VALUES (66);
