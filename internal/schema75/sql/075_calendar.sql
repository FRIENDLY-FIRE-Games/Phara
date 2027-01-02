-- Exact forward addition after the admitted M074 owner.
CREATE TABLE public.phara_calendar_categories (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner_id bigint REFERENCES public.phara_accounts(id) ON DELETE CASCADE,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    color text NOT NULL CHECK (color ~ '^#[0-9a-f]{6}$'),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0)
);
CREATE INDEX phara_calendar_categories_owner ON public.phara_calendar_categories (owner_id);

-- A category without an owner is common to the server.
CREATE TABLE public.phara_calendar_editors (
    category_id bigint NOT NULL REFERENCES public.phara_calendar_categories(id) ON DELETE CASCADE,
    account_id bigint NOT NULL REFERENCES public.phara_accounts(id) ON DELETE CASCADE,
    PRIMARY KEY (category_id, account_id)
);

CREATE TABLE public.phara_calendar_items (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    category_id bigint NOT NULL REFERENCES public.phara_calendar_categories(id) ON DELETE CASCADE,
    title text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 100),
    note text NOT NULL DEFAULT '' CHECK (char_length(note) <= 4000),
    priority smallint NOT NULL DEFAULT 0 CHECK (priority BETWEEN 0 AND 3),
    start_date date,
    end_date date,
    starts_at timestamptz,
    ends_at timestamptz,
    time_zone text CHECK (char_length(time_zone) BETWEEN 1 AND 100),
    rule jsonb CHECK (jsonb_typeof(rule) = 'object'),
    series_id bigint REFERENCES public.phara_calendar_items(id) ON DELETE SET NULL,
    occurrence_date date,
    completed_at timestamptz,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    CHECK ((start_date IS NULL) = (end_date IS NULL) AND end_date >= start_date),
    CHECK ((starts_at IS NULL) = (ends_at IS NULL) AND ends_at > starts_at),
    CHECK (start_date IS NULL OR starts_at IS NULL),
    CHECK (rule IS NULL OR (time_zone IS NOT NULL AND series_id IS NULL AND completed_at IS NULL
        AND (start_date IS NOT NULL OR starts_at IS NOT NULL))),
    CHECK (series_id IS NULL OR occurrence_date IS NOT NULL)
);
CREATE INDEX phara_calendar_items_category ON public.phara_calendar_items (category_id);
CREATE UNIQUE INDEX phara_calendar_items_occurrence ON public.phara_calendar_items (series_id, occurrence_date);

-- Occurrences that the series no longer produces: completed, moved or deleted.
CREATE TABLE public.phara_calendar_skips (
    series_id bigint NOT NULL REFERENCES public.phara_calendar_items(id) ON DELETE CASCADE,
    occurrence_date date NOT NULL,
    PRIMARY KEY (series_id, occurrence_date)
);

CREATE TABLE public.phara_calendar_blocks (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    account_id bigint NOT NULL REFERENCES public.phara_accounts(id) ON DELETE CASCADE,
    task_id bigint NOT NULL REFERENCES public.phara_tasks(id) ON DELETE CASCADE,
    start_date date,
    starts_at timestamptz,
    ends_at timestamptz,
    completed_at timestamptz,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    CHECK ((starts_at IS NULL) = (ends_at IS NULL) AND ends_at > starts_at),
    CHECK ((start_date IS NULL) <> (starts_at IS NULL))
);
CREATE INDEX phara_calendar_blocks_account ON public.phara_calendar_blocks (account_id, task_id);

CREATE TABLE public.phara_calendar_priorities (
    account_id bigint NOT NULL REFERENCES public.phara_accounts(id) ON DELETE CASCADE,
    task_id bigint NOT NULL REFERENCES public.phara_tasks(id) ON DELETE CASCADE,
    priority smallint NOT NULL CHECK (priority BETWEEN 1 AND 3),
    PRIMARY KEY (account_id, task_id)
);

-- Replayed offline writes return the first result instead of applying twice.
CREATE TABLE public.phara_calendar_operations (
    account_id bigint NOT NULL REFERENCES public.phara_accounts(id) ON DELETE CASCADE,
    key uuid NOT NULL,
    request_hash bytea NOT NULL CHECK (octet_length(request_hash) = 32),
    response jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    PRIMARY KEY (account_id, key)
);

INSERT INTO public.phara_schema_migrations(version) VALUES(75);
