"""Pure source-policy tests; actual old binary/PG recovery is hosted-only."""
import pathlib,re,unittest
ROOT=pathlib.Path(__file__).resolve().parents[3]
RUNNER=(ROOT/'deploy/load/workspace-board-migration-boundary.sh').read_text(encoding='utf-8')
WORKFLOW=(ROOT/'.github/workflows/board-migration-boundary-ci.yml').read_text(encoding='utf-8')
MIGRATE=(ROOT/'cmd/phara/migrate.go').read_text(encoding='utf-8')
PRIOR='6aa440e46bff9f54580e9696dd1fdc205a8e7ebe4839491f5c07a30110d0ac82'

class MigrationBoundary(unittest.TestCase):
    def test_no_live_migration_registration(self):
        self.assertIn('const schemaVersion = 67',MIGRATE)
        self.assertIn('if version != schemaVersion',MIGRATE)
        self.assertNotIn('migration068',MIGRATE)
        self.assertEqual(list((ROOT/'cmd/phara/migrations').glob('068*')),[])
        self.assertEqual(RUNNER.count('INSERT INTO phara_schema_migrations(version) VALUES(68)'),1)
        self.assertIn('schema version is 68, expected 67',RUNNER)
    def test_exact_prior_and_recovery_gate(self):
        self.assertIn(PRIOR,RUNNER);self.assertIn(PRIOR,WORKFLOW)
        self.assertIn('RUNNER_ENVIRONMENT:-}',RUNNER)
        self.assertIn('one committed workspace recovery point required',RUNNER)
        self.assertIn('workspace recovery point is stale',RUNNER)
        self.assertIn('workspace schema changed; a new point is required',RUNNER)
        self.assertIn('quiesced "$source_db" "$source_app"',RUNNER)
        self.assertIn('SET TRANSACTION READ WRITE',RUNNER)
        self.assertLess(RUNNER.index('review_gate "$point" "$prior_revision" "$cipher_sha"\n'),RUNNER.index('INSERT INTO phara_schema_migrations(version) VALUES(68)'))
        self.assertIn('25006',RUNNER)
    def test_exact_restore_prior_acl_and_no_write_reopen(self):
        self.assertIn('REVOKE EXECUTE ON FUNCTION public.phara_account_deactivation_revoke() FROM PUBLIC;',RUNNER)
        self.assertEqual(len(re.findall(r'^REVOKE\b',RUNNER,re.M)),1)
        self.assertNotRegex(RUNNER,r'(?im)^\s*(GRANT\b|ALTER DEFAULT PRIVILEGES|DELETE FROM phara_schema_migrations|DROP TABLE phara_board)')
        self.assertIn('restore "$point" < "$work/identity"',RUNNER)
        self.assertIn('start_old "$app" "$restore_net"',RUNNER)
        self.assertIn('stop_old "$app"; quiesced "$restore_db" "$app"; assert_no_writer',RUNNER)
        self.assertIn('schema_fingerprint "$restore_db" | cmp',RUNNER)
        self.assertIn('data_fingerprint "$restore_db" | cmp',RUNNER)
        self.assertIn('acl_fingerprint "$restore_db" | cmp',RUNNER)

if __name__=='__main__': unittest.main()
