CREATE TABLE phara_task_spaces (
    space_id bigint PRIMARY KEY REFERENCES phara_spaces(id) ON DELETE CASCADE,
    code text NOT NULL CONSTRAINT phara_task_space_code_unique UNIQUE
        CHECK (code ~ '^[A-Z][A-Z0-9]{0,15}$'),
    last_number bigint NOT NULL DEFAULT 0 CHECK (last_number >= 0)
);

CREATE TABLE phara_task_statuses (
    space_id bigint NOT NULL REFERENCES phara_task_spaces(space_id) ON DELETE CASCADE,
    id bigint GENERATED ALWAYS AS IDENTITY,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    position integer NOT NULL CHECK (position > 0),
    is_start boolean NOT NULL DEFAULT false,
    PRIMARY KEY (space_id, id),
    UNIQUE (space_id, position)
);

CREATE UNIQUE INDEX phara_task_status_one_start ON phara_task_statuses (space_id) WHERE is_start;

CREATE TABLE phara_tasks (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    space_id bigint NOT NULL REFERENCES phara_task_spaces(space_id) ON DELETE CASCADE,
    number bigint NOT NULL CHECK (number > 0),
    status_id bigint NOT NULL,
    title text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 100),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    FOREIGN KEY (space_id, status_id) REFERENCES phara_task_statuses(space_id, id),
    UNIQUE (space_id, number)
);

CREATE TABLE phara_task_versions (
    task_id bigint NOT NULL REFERENCES phara_tasks(id) ON DELETE CASCADE,
    version bigint NOT NULL,
    title text NOT NULL,
    author_id bigint NOT NULL REFERENCES phara_accounts(id),
    created_at timestamptz NOT NULL,
    PRIMARY KEY (task_id, version)
);

INSERT INTO phara_schema_migrations (version) VALUES (17);
