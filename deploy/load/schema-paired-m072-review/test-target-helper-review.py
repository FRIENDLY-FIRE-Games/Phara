#!/usr/bin/env python3
"""Pure exact source tests only; no PostgreSQL, Docker, credentials or encryption claim."""
import importlib.util,pathlib,tempfile,unittest,sys,hashlib,os,stat,subprocess,io
from contextlib import redirect_stderr
from unittest.mock import patch
HERE=pathlib.Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('quiet_pair_runner',HERE/'run-paired-review.py');m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
class ReviewTest(unittest.TestCase):
 def test_materialized_exact_source_and_guards(self):
    # Use ephemeral Linux tmpfs for POSIX mode semantics (DrvFS may ignore chmod).
    with tempfile.TemporaryDirectory(prefix='.quiet-source-test-',dir='/dev/shm') as name:
        out=pathlib.Path(name)/'target';previous=os.umask(0o077)
        try:pins=m.materialize.build(out)
        finally:os.umask(previous)
        self.assertEqual(stat.S_IMODE(out.stat().st_mode),0o700)
        for helper in ('backup.py','workspace-local-backup.py','messenger-backup.py'):
            self.assertEqual(stat.S_IMODE((out/helper).stat().st_mode),0o644)
            self.assertEqual(hashlib.sha256((out/helper).read_bytes()).hexdigest(),pins[helper])
        self.assertEqual(pins['backup.py'],m.materialize.BASE['backup.py'])
        self.assertEqual(pins['messenger-backup.py'],'63f34fe94c9312290b24e2fc06e5f0ef52baf6432b0d7bdbc480e71610f47ef6')
        self.assertEqual(pins['workspace-local-backup.py'],'bd02b189c0b77e9da15e506f176e53f1b2fb9a4cd053a94c9fd48b5cbb158bee')
        owner=m.load('test_owner_generated',out/'workspace-local-backup.py');messenger=m.load('test_messenger_generated',out/'messenger-backup.py')
        self.assertEqual(len(owner.QUIET_OWNER_VOLATILE),4);self.assertEqual(len(owner.QUIET_OWNER_DURABLE)+4,31);self.assertEqual(len(messenger.QUIET_MESSENGER_DURABLE),10)
        self.assertIn('phara_presence_review_app_socket_bindings',owner.QUIET_OWNER_VOLATILE)
        self.assertIn('generate_series(1,72)',owner.quiet_catalog_sql('owner'));self.assertIn('generate_series(1,10)',messenger.quiet_catalog_sql('messenger'))
        with patch.object(owner,'quiet_pins',return_value={}):
            owner.require_reviewed_restore_schema(72)
            for version in (71,73,True):
                with self.assertRaises(owner.common.BackupError):owner.require_reviewed_restore_schema(version)
        for version in (9,11,True):
            with self.assertRaises(messenger.common.BackupError):messenger.meta_expression(version)
        self.assertTrue(messenger.meta_expression(10))
        self.assertIn('phase=\'retired\'',owner.QUIET_RESTORE_OWNER)
        self.assertIn('phase=\'unknown\'',messenger.QUIET_RESTORE_MESSENGER)
        self.assertIn('72 IN(72)',owner._repin72(owner.M071_BOARD_ACL));self.assertIn('generate_series(1,72)',owner._repin72(owner.M071_BOARD_ACL))
        self.assertNotEqual(pins['messenger-backup.py'],m.materialize.BASE['messenger-backup.py']);self.assertNotEqual(pins['workspace-local-backup.py'],m.materialize.BASE['workspace-local-backup.py'])
 def test_independent_pair_cross_substitution_refused(self):
    key=bytes(range(1,33));schemas={'workspace':72,'messenger':10};catalogs={'workspace':'a'*64,'messenger':'b'*64}
    receipts={k:{'service':k,'schema':n,'postgresMajor':17,'point':'20261230T100000Z-0123456789ab','ciphertextSHA256':'a'*64,'authenticatedMarkerSHA256':'b'*64,'helperStackSHA256':'c'*64} for k,n in schemas.items()}
    receipts['messenger']['scopeSHA256']=m.sha(m.SCOPE.encode('ascii'))
    marker=m.pair_marker(receipts,schemas,catalogs,key);m.verify_pair(marker,receipts,schemas,catalogs,key)
    altered={**receipts,'messenger':{**receipts['messenger'],'point':'20261230T100001Z-0123456789ab'}}
    with self.assertRaises(m.base.Refused):m.verify_pair(marker,altered,schemas,catalogs,key)
    with self.assertRaises(m.base.Refused):m.verify_pair(marker,receipts,schemas,{**catalogs,'workspace':'d'*64},key)
    with self.assertRaises(m.base.Refused):m.verify_pair(marker,receipts,schemas,catalogs,bytes(range(2,34)))
 def test_redacted_failure_diagnostic(self):
    p=subprocess.CompletedProcess(['secret-command'],1,b'',b'permission denied sensitive-value=fixture-secret')
    self.assertEqual(m.command_diagnostic(('exec','secret-argument'),p),('exec','synthetic-command-permission-denied',1))
    stream=io.StringIO();fixture=type('Fixture',(),{'phase':'target-restore-helper-workspace'})()
    with redirect_stderr(stream):m.report_phase_failure(fixture,m.base.Refused('synthetic-command-permission-denied'))
    self.assertEqual(stream.getvalue(),'quiet fixture failed phase=target-restore-helper-workspace category=synthetic-command-permission-denied\n')
    self.assertNotIn('secret',stream.getvalue())
    self.assertEqual(m.safe_phase('unsafe value'), 'unknown-phase')
if __name__=='__main__':unittest.main()