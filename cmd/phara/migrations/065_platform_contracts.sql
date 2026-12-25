-- Identity-owned infrastructure, not messenger data. Disabled by default:
-- existing deployments do not enqueue webhook traffic until explicitly enabled.
CREATE TABLE phara_platform_config (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    server_scope uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    capture_enabled boolean NOT NULL DEFAULT false
);
INSERT INTO phara_platform_config DEFAULT VALUES;

ALTER TABLE phara_web_sessions ADD COLUMN platform_session_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE;
ALTER TABLE phara_web_sessions ADD COLUMN platform_session_epoch bigint NOT NULL DEFAULT 1 CHECK (platform_session_epoch > 0);

CREATE TABLE phara_platform_aggregate_versions (
    aggregate_id text PRIMARY KEY CHECK (char_length(aggregate_id) BETWEEN 1 AND 100),
    version bigint NOT NULL CHECK (version > 0)
);

CREATE TABLE phara_platform_outbox (
    event_id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    server_scope uuid NOT NULL,
    event_type text NOT NULL CHECK (event_type IN ('identity.profile.updated','identity.account.disabled','identity.session.revoked','identity.team.updated','platform.emoji.updated')),
    aggregate_id text NOT NULL,
    aggregate_version bigint NOT NULL CHECK (aggregate_version > 0),
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    payload jsonb NOT NULL CHECK (octet_length(payload::text) <= 1024),
    target text NOT NULL DEFAULT 'messenger' CHECK (target = 'messenger'),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    lease_id uuid,
    lease_until timestamptz,
    delivered_at timestamptz,
    dead_at timestamptz,
    UNIQUE (target, aggregate_id, aggregate_version),
    CHECK ((lease_id IS NULL) = (lease_until IS NULL)),
    CHECK (delivered_at IS NULL OR dead_at IS NULL)
);
CREATE INDEX phara_platform_outbox_pending ON phara_platform_outbox (next_attempt_at,event_id)
WHERE delivered_at IS NULL AND dead_at IS NULL;

CREATE FUNCTION phara_platform_enqueue(kind text, aggregate text, minimal jsonb) RETURNS void
LANGUAGE plpgsql AS $$
DECLARE revision bigint; scope_id uuid; capture boolean;
BEGIN
    SELECT server_scope,capture_enabled INTO scope_id,capture FROM phara_platform_config WHERE singleton;
    IF NOT capture AND kind='identity.session.revoked' THEN RETURN; END IF;
    INSERT INTO phara_platform_aggregate_versions(aggregate_id,version) VALUES (aggregate,1)
    ON CONFLICT (aggregate_id) DO UPDATE SET version=phara_platform_aggregate_versions.version+1
    RETURNING version INTO revision;
    IF capture THEN
        INSERT INTO phara_platform_outbox(server_scope,event_type,aggregate_id,aggregate_version,payload)
        VALUES(scope_id,kind,aggregate,revision,minimal);
    END IF;
END $$;

CREATE FUNCTION phara_platform_profile_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE account bigint;
BEGIN
    account := CASE WHEN TG_OP='DELETE' THEN OLD.account_id ELSE NEW.account_id END;
    PERFORM phara_platform_enqueue('identity.profile.updated','account:'||account,jsonb_build_object('accountId',account));
    RETURN NULL;
END $$;
CREATE TRIGGER phara_platform_profile_event AFTER INSERT OR UPDATE OR DELETE ON phara_account_profiles
FOR EACH ROW EXECUTE FUNCTION phara_platform_profile_event();

CREATE FUNCTION phara_platform_account_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE account bigint;
BEGIN
    IF TG_OP='DELETE' THEN
        account:=OLD.id;
        PERFORM phara_platform_enqueue('identity.account.disabled','account:'||account,jsonb_build_object('accountId',account));
    ELSIF OLD.activated_at IS NOT NULL AND NEW.activated_at IS NULL THEN
        PERFORM phara_platform_enqueue('identity.account.disabled','account:'||NEW.id,jsonb_build_object('accountId',NEW.id));
    ELSIF OLD.activated_at IS DISTINCT FROM NEW.activated_at OR OLD.is_first_admin IS DISTINCT FROM NEW.is_first_admin THEN
        PERFORM phara_platform_enqueue('identity.profile.updated','account:'||NEW.id,jsonb_build_object('accountId',NEW.id));
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER phara_platform_account_event AFTER UPDATE OF activated_at,is_first_admin OR DELETE ON phara_accounts
FOR EACH ROW EXECUTE FUNCTION phara_platform_account_event();

CREATE FUNCTION phara_platform_session_epoch() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.platform_session_id IS DISTINCT FROM OLD.platform_session_id OR NEW.account_id IS DISTINCT FROM OLD.account_id THEN
        RAISE EXCEPTION 'platform session identity is immutable';
    END IF;
    IF NEW.token_hash IS DISTINCT FROM OLD.token_hash OR NEW.expires_at IS DISTINCT FROM OLD.expires_at OR NEW.mfa_verified IS DISTINCT FROM OLD.mfa_verified THEN
        NEW.platform_session_epoch:=OLD.platform_session_epoch+1;
    ELSE
        NEW.platform_session_epoch:=OLD.platform_session_epoch;
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER phara_platform_session_epoch BEFORE UPDATE ON phara_web_sessions
FOR EACH ROW EXECUTE FUNCTION phara_platform_session_epoch();

CREATE FUNCTION phara_platform_session_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP='DELETE' AND OLD.expires_at <= clock_timestamp() THEN RETURN NULL; END IF;
    IF TG_OP='DELETE' OR OLD.platform_session_epoch IS DISTINCT FROM NEW.platform_session_epoch THEN
        PERFORM phara_platform_enqueue('identity.session.revoked','session:'||OLD.platform_session_id,
            jsonb_build_object('sessionId',OLD.platform_session_id,'accountId',OLD.account_id,'sessionEpoch',OLD.platform_session_epoch));
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER phara_platform_session_event AFTER UPDATE OR DELETE ON phara_web_sessions
FOR EACH ROW EXECUTE FUNCTION phara_platform_session_event();

CREATE FUNCTION phara_platform_team_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE team bigint;
BEGIN
    IF TG_TABLE_NAME='phara_teams' THEN
        team:=CASE WHEN TG_OP='DELETE' THEN OLD.id ELSE NEW.id END;
    ELSE
        team:=CASE WHEN TG_OP='DELETE' THEN OLD.team_id ELSE NEW.team_id END;
    END IF;
    PERFORM phara_platform_enqueue('identity.team.updated','team:'||team,jsonb_build_object('teamId',team));
    RETURN NULL;
END $$;
CREATE TRIGGER phara_platform_team_event AFTER INSERT OR UPDATE OR DELETE ON phara_teams
FOR EACH ROW EXECUTE FUNCTION phara_platform_team_event();
CREATE TRIGGER phara_platform_member_event AFTER INSERT OR UPDATE OR DELETE ON phara_team_members
FOR EACH ROW EXECUTE FUNCTION phara_platform_team_event();

CREATE FUNCTION phara_platform_emoji_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE emoji text;
BEGIN
    emoji:=CASE WHEN TG_OP='DELETE' THEN OLD.public_id ELSE NEW.public_id END;
    PERFORM phara_platform_enqueue('platform.emoji.updated','emoji:'||emoji,jsonb_build_object('emojiId',emoji));
    RETURN NULL;
END $$;
CREATE TRIGGER phara_platform_emoji_event AFTER INSERT OR UPDATE OR DELETE ON phara_custom_emojis
FOR EACH ROW EXECUTE FUNCTION phara_platform_emoji_event();

INSERT INTO phara_schema_migrations(version) VALUES(65);
