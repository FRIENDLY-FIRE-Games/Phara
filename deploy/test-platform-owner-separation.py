"""Pure source contract: no DB, Docker, credentials or runtime access."""
import pathlib,re,unittest
ROOT=pathlib.Path(__file__).resolve().parent.parent
PROVISION=(ROOT/'deploy/provision-platform.sh').read_text(encoding='utf-8')
VERIFY=(ROOT/'deploy/verify-platform.sh').read_text(encoding='utf-8')
COMPOSE=(ROOT/'compose.messenger.yaml').read_text(encoding='utf-8')
class PlatformOwner(unittest.TestCase):
    def test_exact_prior_grant_allowlist(self):
        full=set();columns=set()
        for action,qual,relations in re.findall(r'^GRANT (SELECT|UPDATE)(?: \(([^)]+)\))? ON (phara_[a-z_]+(?:,phara_[a-z_]+)*) TO phara_platform;$',PROVISION,re.M):
            for relation in relations.split(','):
                if qual:
                    columns.update((relation,c,action) for c in qual.split(','))
                else:full.add((relation,action))
        self.assertEqual(len(full),4);self.assertEqual(len(columns),25)
        full_source=VERIFY.split('WITH full_access(relation,privilege) AS (VALUES',1)[1].split('column_access(',1)[0]
        col_source=VERIFY.split('column_access(relation,column_name,privilege) AS (VALUES',1)[1].split('rel AS (',1)[0]
        self.assertEqual(full,set(re.findall(r"\('([^']+)','([^']+)'\)",full_source)))
        self.assertEqual(columns,set(re.findall(r"\('([^']+)','([^']+)','([^']+)'\)",col_source)))
        self.assertIn('IS DISTINCT FROM EXISTS',VERIFY);self.assertIn('WITH GRANT OPTION',VERIFY)
    def test_ordinary_verifier_no_admin_or_mutation(self):
        init=COMPOSE.split('  platform-init:',1)[1].split('\n  platform:',1)[0]
        self.assertIn('PGUSER: phara_platform',init)
        self.assertIn('PGPASSWORD: ${PHARA_PLATFORM_DB_PASSWORD:',init)
        self.assertIn('verify-platform.sh',init)
        self.assertIn('PHARA_PLATFORM_SCOPE:',init)
        self.assertIn("server_scope::text=:'expected_scope'",VERIFY)
        for forbidden in ('POSTGRES_PASSWORD','phara_cluster_admin','provision-platform.sh'):
            self.assertNotIn(forbidden,init)
        self.assertIn('REPEATABLE READ READ ONLY',VERIFY)
        self.assertIn("current_user='phara_platform'",VERIFY)
        self.assertNotRegex(VERIFY,r'(?im)^\s*(CREATE|ALTER|GRANT|REVOKE|DROP|TRUNCATE|INSERT|UPDATE|DELETE)\b')
        self.assertIn('[ "$result" = t ]',VERIFY)
    def test_admin_only_socket_transaction(self):
        self.assertIn('PGHOST:-}" = /var/run/postgresql',PROVISION)
        self.assertIn("current_user<>'phara_cluster_admin'",PROVISION)
        self.assertIn('inet_client_addr() IS NOT NULL',PROVISION)
        self.assertLess(PROVISION.index('BEGIN;'),PROVISION.index('CREATE ROLE phara_platform'))
        self.assertLess(PROVISION.index('ALTER ROLE phara_platform'),PROVISION.index('COMMIT;'))
        self.assertNotIn('PASSWORD NULL',PROVISION)
    def test_fixed_phara_fixture_only(self):
        source=(ROOT/'deploy/load/workspace-owner-fixture.sh').read_text(encoding='utf-8')
        self.assertIn('GITHUB_ACTIONS',source);self.assertIn('github-hosted',source)
        self.assertIn('POSTGRES_USER: phara_cluster_admin',source)
        self.assertIn('ALTER DATABASE phara OWNER TO phara',source)
        self.assertIn('CREATE ROLE phara LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS',source)
        self.assertIn('PortBindings',source)
        for name in ('platform-compose.sh','messenger-media-compose.sh'):
            text=(ROOT/'deploy/load'/name).read_text(encoding='utf-8')
            self.assertLess(text.index('workspace_owner_fixture_bootstrap'),text.index('run --rm --no-deps -e PHARA_WORKSPACE_M069_APPROVAL='))
            self.assertLess(text.index('run --rm --no-deps -e PHARA_WORKSPACE_M069_APPROVAL='),text.index('workspace_owner_fixture_provision_platform'))
if __name__=='__main__':unittest.main()
