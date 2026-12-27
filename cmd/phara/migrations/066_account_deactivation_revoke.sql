-- A disabled human identity must never regain a previously issued credential
-- merely because an operator reactivates the account. The account UPDATE
-- already holds its row lock; login, recovery and personal PKCE issuance
-- serialize against that same row. The existing platform account/session
-- event triggers remain intact and publish their normal transactional events.
CREATE FUNCTION phara_account_deactivation_revoke() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=NEW.id) THEN
        RETURN NULL;
    END IF;
    DELETE FROM phara_account_recovery WHERE account_id=NEW.id;
    DELETE FROM phara_web_sessions WHERE account_id=NEW.id;
    DELETE FROM phara_login_challenges WHERE account_id=NEW.id;
    DELETE FROM phara_cli_codes WHERE account_id=NEW.id;
    -- Service credentials are preserved by the identity check above. A
    -- malformed non-expiring credential on a human is not a service identity.
    DELETE FROM phara_cli_connections WHERE account_id=NEW.id;
    RETURN NULL;
END $$;
REVOKE EXECUTE ON FUNCTION phara_account_deactivation_revoke() FROM PUBLIC;
CREATE TRIGGER phara_account_deactivation_revoke
AFTER UPDATE OF activated_at ON phara_accounts
FOR EACH ROW WHEN (OLD.activated_at IS NOT NULL AND NEW.activated_at IS NULL)
EXECUTE FUNCTION phara_account_deactivation_revoke();

-- Forward cleanup of previously disabled humans only. Pending invitations,
-- profiles, grants, audit history, service identities and active users remain.
DELETE FROM phara_account_recovery c USING phara_accounts a
WHERE c.account_id=a.id AND a.activated_at IS NULL
AND NOT EXISTS (SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id);
DELETE FROM phara_web_sessions c USING phara_accounts a
WHERE c.account_id=a.id AND a.activated_at IS NULL
AND NOT EXISTS (SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id);
DELETE FROM phara_login_challenges c USING phara_accounts a
WHERE c.account_id=a.id AND a.activated_at IS NULL
AND NOT EXISTS (SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id);
DELETE FROM phara_cli_codes c USING phara_accounts a
WHERE c.account_id=a.id AND a.activated_at IS NULL
AND NOT EXISTS (SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id);
DELETE FROM phara_cli_connections c USING phara_accounts a
WHERE c.account_id=a.id AND a.activated_at IS NULL
AND NOT EXISTS (SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id);

INSERT INTO phara_schema_migrations(version) VALUES(66);
