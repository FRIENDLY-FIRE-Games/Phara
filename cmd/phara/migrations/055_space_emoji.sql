ALTER TABLE phara_spaces ADD COLUMN emoji text NOT NULL DEFAULT '' CHECK (char_length(emoji) <= 32);
INSERT INTO phara_schema_migrations (version) VALUES (55);
