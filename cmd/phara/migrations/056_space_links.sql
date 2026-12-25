CREATE TABLE phara_space_links (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    space_id bigint NOT NULL REFERENCES phara_spaces(id) ON DELETE CASCADE,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 150),
    url text NOT NULL CHECK (octet_length(url) BETWEEN 1 AND 2048),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0)
);

CREATE INDEX phara_space_links_by_space ON phara_space_links(space_id, id);
INSERT INTO phara_schema_migrations (version) VALUES (56);