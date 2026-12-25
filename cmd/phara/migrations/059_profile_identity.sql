CREATE TABLE phara_account_profiles (
    account_id bigint PRIMARY KEY REFERENCES phara_accounts(id) ON DELETE CASCADE,
    handle text NOT NULL UNIQUE CHECK (handle ~ '^[a-z0-9][a-z0-9._-]{0,31}$' AND handle NOT IN ('all','everyone','here','channel','system','admin','phara')),
    display_name text NOT NULL CHECK (char_length(display_name) BETWEEN 1 AND 80),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    avatar_revision bigint NOT NULL DEFAULT 0 CHECK (avatar_revision >= 0),
    avatar_updated_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE phara_account_avatars (
    account_id bigint PRIMARY KEY REFERENCES phara_account_profiles(account_id) ON DELETE CASCADE,
    image_bytes bytea NOT NULL CHECK (octet_length(image_bytes) BETWEEN 1 AND 524288)
);

CREATE FUNCTION phara_profile_handle_base(email text) RETURNS text
LANGUAGE plpgsql IMMUTABLE STRICT AS $$
DECLARE base text;
BEGIN
    base := left(regexp_replace(regexp_replace(lower(regexp_replace(email, '@[^@]*$', '')), '[^a-z0-9._-]', '_', 'g'), '^[^a-z0-9]+', ''), 32);
    IF base = '' OR base IN ('all','everyone','here','channel','system','admin','phara') THEN
        base := 'user';
    END IF;
    RETURN base;
END;
$$;

-- Reserve natural names first, then assign suffixes to colliding users in ID order.
INSERT INTO phara_account_profiles (account_id,handle,display_name)
SELECT DISTINCT ON (base) id,base,base
FROM (
    SELECT a.id,phara_profile_handle_base(a.email) AS base
    FROM phara_accounts a
    WHERE a.activated_at IS NOT NULL AND NOT EXISTS (SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id)
) active
ORDER BY base,id;

CREATE FUNCTION phara_create_profile(account bigint, email text) RETURNS void
LANGUAGE plpgsql AS $$
DECLARE base text := phara_profile_handle_base(email);
        candidate text := base;
        suffix integer := 1;
BEGIN
    IF EXISTS (SELECT 1 FROM phara_account_profiles WHERE account_id=account) THEN RETURN; END IF;
    LOOP
        INSERT INTO phara_account_profiles(account_id,handle,display_name)
        VALUES(account,candidate,base) ON CONFLICT DO NOTHING;
        IF FOUND OR EXISTS (SELECT 1 FROM phara_account_profiles WHERE account_id=account) THEN RETURN; END IF;
        suffix := suffix + 1;
        candidate := left(base,32-char_length(suffix::text)-1) || '_' || suffix::text;
    END LOOP;
END;
$$;

DO $$
DECLARE existing record;
BEGIN
    FOR existing IN SELECT a.id,a.email FROM phara_accounts a
        WHERE a.activated_at IS NOT NULL AND NOT EXISTS (SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id)
        AND NOT EXISTS (SELECT 1 FROM phara_account_profiles p WHERE p.account_id=a.id)
        ORDER BY a.id
    LOOP
        PERFORM phara_create_profile(existing.id,existing.email);
    END LOOP;
END;
$$;

-- Pending accounts and service identities are not human profiles; this covers
-- first administrator activation, registration and synthetic/CLI fixture seeds.
CREATE FUNCTION phara_profile_on_activation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.activated_at IS NOT NULL AND NOT EXISTS (SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=NEW.id) THEN
        PERFORM phara_create_profile(NEW.id,NEW.email);
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER phara_profile_activation AFTER INSERT OR UPDATE OF activated_at ON phara_accounts
FOR EACH ROW EXECUTE FUNCTION phara_profile_on_activation();

-- Scoped, read-side DTO for existing visible people references. No new email
-- exposure; a historical reference to an inaccessible person remains null.
CREATE FUNCTION phara_space_person_json(p_space_id bigint, p_account_id bigint) RETURNS jsonb
LANGUAGE sql STABLE AS $$
    SELECT jsonb_build_object('id',p.account_id,'handle',p.handle,'displayName',p.display_name,
        'avatarRevision',p.avatar_revision,'avatarUrl',CASE WHEN av.account_id IS NOT NULL
            THEN '/api/spaces/' || p_space_id || '/people/' || p.account_id || '/avatar?rev=' || p.avatar_revision END)
    FROM phara_account_profiles p JOIN phara_space_member_access a ON a.account_id=p.account_id
    LEFT JOIN phara_account_avatars av ON av.account_id=p.account_id
    WHERE a.space_id=p_space_id AND p.account_id=p_account_id
    AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=p.account_id)
$$;

ALTER TABLE phara_task_comments ADD COLUMN body_mentions jsonb NOT NULL DEFAULT '[]'::jsonb
    CHECK (jsonb_typeof(body_mentions)='array' AND jsonb_array_length(body_mentions)<=100);

INSERT INTO phara_schema_migrations(version) VALUES(59);
