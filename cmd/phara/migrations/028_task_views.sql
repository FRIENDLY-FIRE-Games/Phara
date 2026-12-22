CREATE TABLE phara_task_views (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    space_id bigint NOT NULL REFERENCES phara_task_spaces(space_id) ON DELETE CASCADE,
    owner_id bigint REFERENCES phara_accounts(id) ON DELETE CASCADE,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    settings jsonb NOT NULL,
    is_default boolean NOT NULL DEFAULT false CHECK (NOT is_default OR owner_id IS NULL),
    UNIQUE (space_id, id)
);

CREATE UNIQUE INDEX phara_task_view_name_unique
    ON phara_task_views (space_id, owner_id, lower(name)) NULLS NOT DISTINCT;
CREATE UNIQUE INDEX phara_task_view_default_unique ON phara_task_views (space_id) WHERE is_default;

CREATE TABLE phara_task_view_selections (
    space_id bigint NOT NULL REFERENCES phara_task_spaces(space_id) ON DELETE CASCADE,
    account_id bigint NOT NULL REFERENCES phara_accounts(id) ON DELETE CASCADE,
    view_id bigint,
    PRIMARY KEY (space_id, account_id),
    FOREIGN KEY (space_id, view_id) REFERENCES phara_task_views(space_id, id) ON DELETE CASCADE
);
CREATE INDEX phara_task_view_selections_by_view ON phara_task_view_selections (space_id, view_id);

INSERT INTO phara_schema_migrations (version) VALUES (28);
