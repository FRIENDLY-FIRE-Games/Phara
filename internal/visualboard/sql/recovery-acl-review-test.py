"""Pure source policy checks. Actual PostgreSQL authorization is hosted-only."""
import pathlib
import re
import unittest

ROOT=pathlib.Path(__file__).resolve().parents[3]
SQL=ROOT/'internal/visualboard/sql'
REVIEW=(SQL/'recovery_acl_review.sql').read_text(encoding='utf-8')
RUNNER=(ROOT/'deploy/load/workspace-board-pilot-recovery.sh').read_text(encoding='utf-8')
EXPECTED={
    'phara_board_claim_sequence','phara_board_require_receipt_targets',
    'phara_board_presentation_guard','phara_board_policy_history_immutable',
    'phara_board_runtime_epoch_monotonic','phara_board_require_runtime_authority',
}
FILES=('schema_draft.sql','presentation_schema_draft.sql','policy_history_schema_draft.sql','comment_schema_draft.sql','runtime_authority_schema_draft.sql')

class RecoveryACLPolicy(unittest.TestCase):
    def test_exact_source_revokes_and_no_broad_reconciliation(self):
        source='\n'.join((SQL/f).read_text(encoding='utf-8') for f in FILES)
        intended=re.findall(r'^REVOKE EXECUTE ON FUNCTION (phara_board_\w+)\(\) FROM PUBLIC;$',source,re.M)
        actual=re.findall(r'^REVOKE EXECUTE ON FUNCTION public\.(phara_board_\w+)\(\) FROM PUBLIC;$',REVIEW,re.M)
        self.assertEqual(len(intended),6);self.assertEqual(set(intended),EXPECTED)
        self.assertEqual(len(actual),6);self.assertEqual(set(actual),EXPECTED)
        self.assertEqual(len(re.findall(r'^REVOKE\b',REVIEW,re.M)),6)
        self.assertNotRegex(REVIEW,r'(?im)^\s*(GRANT\b|ALTER DEFAULT PRIVILEGES|ALTER ROLE|CREATE ROLE|CREATE FUNCTION|DROP\b)')
    def test_fails_closed_before_exact_revokes(self):
        pre,post=REVIEW.split('-- Reviewed exact schema-qualified zero-argument signatures.',1)
        for guard in ('fixture/role mismatch','fixture identity mismatch','probe role mismatch','function set mismatch','function metadata mismatch','unexpected function ACL','reference table not private'):
            self.assertIn(guard,pre)
        self.assertIn('postcondition mismatch',post)
        self.assertIn('p.proowner<>owner_oid',pre)
        self.assertIn('p.pronargs<>0',pre)
        self.assertIn('p.prosecdef',pre)
        self.assertIn('pg_attribute c CROSS JOIN LATERAL aclexplode(c.attacl)',pre)
    def test_hosted_recovery_only_and_exact_negative_tests(self):
        self.assertIn('RUNNER_ENVIRONMENT:-}',RUNNER)
        self.assertIn('0:$nonce',RUNNER)
        self.assertIn('true:$nonce',RUNNER)
        self.assertIn('disposable-board-recovery-only',RUNNER)
        self.assertIn('SET LOCAL SESSION AUTHORIZATION phara',RUNNER)
        self.assertIn('public_exec_count "$source_db")" == 0',RUNNER)
        self.assertIn('public_exec_count "$restore_db")" == 6',RUNNER)
        self.assertIn('public_exec_count "$restore_db")" == 0',RUNNER)
        self.assertIn('EXCEPTION WHEN insufficient_privilege',RUNNER)
        self.assertIn('GRANT SELECT(slot)',RUNNER)
        self.assertIn('has_any_column_privilege',RUNNER)
        self.assertIn('fingerprint "$restore_db" | cmp -s -',RUNNER)
        self.assertIn('PHARA_VISUAL_BOARD_READ_ENABLED=0',RUNNER)
        self.assertIn('PHARA_VISUAL_BOARD_COMMENTS_ENABLED=0',RUNNER)
        self.assertIn('PHARA_VISUAL_BOARD_LIVE_ENABLED=0',RUNNER)

if __name__=='__main__': unittest.main()
