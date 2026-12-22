CREATE FUNCTION phara_default_space_time_zone() RETURNS text LANGUAGE sql STABLE AS $$
    SELECT COALESCE((SELECT name FROM pg_timezone_names
        WHERE name = current_setting('TimeZone') AND name <> 'localtime'), 'UTC');
$$;

ALTER TABLE phara_spaces ADD COLUMN time_zone text NOT NULL DEFAULT phara_default_space_time_zone();

INSERT INTO phara_schema_migrations (version) VALUES (34);
