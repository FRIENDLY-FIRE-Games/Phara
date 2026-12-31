import importlib.util,pathlib,sys,unittest,hashlib
from unittest.mock import patch
ROOT=pathlib.Path(__file__).resolve().parents[3]
def load(name,path):
 s=importlib.util.spec_from_file_location(name,path);m=importlib.util.module_from_spec(s);s.loader.exec_module(m);return m
W=load('normal_workspace',ROOT/'deploy/workspace-local-backup.py');M=load('normal_messenger',ROOT/'deploy/messenger-backup.py')
class NormalHelper(unittest.TestCase):
 def test_exact_pins_legacy_guard_and_four_volatile_tables(self):
    self.assertEqual(W.M072_PIN,'31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02');self.assertEqual(M.M010_PIN,'548dd9d324a8488550ebe447ea35180020fbc6faf33693fe03f89af3040cefec')
    self.assertEqual(len(W.M072_VOLATILE),4);self.assertEqual(len(W.M072_DURABLE)+4,31);self.assertEqual(len(M.M010_DURABLE),10)
    self.assertIn('phara_presence_review_app_socket_bindings',W.M072_VOLATILE)
    self.assertEqual(W.M071_VOLATILE,('phara_presence_review_activity','phara_presence_review_leases','phara_presence_review_connection_handles'))
    for i in (49,68,69,71,72):W.require_reviewed_restore_schema(i)
    for i in (70,73,True):
        with self.assertRaises(W.common.BackupError):W.require_reviewed_restore_schema(i)
    self.assertTrue(all(M.reviewed_schema(x) for x in (7,8,9,10)));self.assertFalse(any(M.reviewed_schema(x) for x in (6,11,True)))
 def test_generalized_retirement_and_canonical_query_identity(self):
    for source in (W.M072_RETIRE,M.M010_RETIRE):
        self.assertIn('gen_random_uuid()',source);self.assertNotIn('72727272-7272-4272-8272-727272727272',source);self.assertIn("phase='unknown'",source)
    self.assertIn("phase='retired'",W.M072_RETIRE);self.assertIn("state='denied'",W.M072_RETIRE);self.assertIn("state='suppressed'",M.M010_RETIRE)
    self.assertEqual(W.M072_CATALOG,(ROOT/'internal/schema72/sql/owner-catalog.query').read_text());self.assertEqual(M.M010_CATALOG,(ROOT/'internal/schema72/sql/messenger-catalog.query').read_text())
    self.assertEqual(M.M009_SHAPE10,(ROOT/'internal/schema72/sql/messenger-prior-shape10.query').read_text());self.assertEqual(M.M009_ACL10,(ROOT/'internal/schema72/sql/messenger-prior-acl10.query').read_text())
if __name__=='__main__':unittest.main()