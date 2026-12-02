CREATE TABLE phara_openai_policy (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    enabled boolean NOT NULL DEFAULT false,
    models text[] NOT NULL DEFAULT '{}',
    image_models text[] NOT NULL DEFAULT '{}' CHECK (image_models <@ models)
);

INSERT INTO phara_openai_policy DEFAULT VALUES;

ALTER TABLE phara_spaces ADD COLUMN openai_model text;

INSERT INTO phara_schema_migrations (version) VALUES (16);
