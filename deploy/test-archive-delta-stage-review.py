#!/usr/bin/env python3
"""Actual local POSIX subprocess stage framing; NO SSH server or real vps."""
import importlib.util
import io
import os
from pathlib import Path
import shlex
import subprocess
import sys
import tarfile
import tempfile
import unittest


def load(name,file):
    spec=importlib.util.spec_from_file_location(name,Path(__file__).with_name(file));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);return m

sender=load('stage_sender','archive-delta-ssh-review.py')
stage=sender.stage
delta=sender.delta
fixture=load('archive_fixture','test-archive-delta-review.py')
SOURCE=fixture.SOURCE


class LocalProcessTransport:
    """Same exact embedded argv/direct pipes, local fixture root only."""
    def __init__(self,root,bootstrap,tamper=None,fail_after_marker=False):
        self.root=root;self.bootstrap=bootstrap;self.tamper=tamper;self.fail_after_marker=fail_after_marker;self.ops=[];self.last_ident=None
    def start(self,op,ident,size=None):
        self.ops.append(op);self.last_ident=ident
        if self.tamper==op:
            path=stage.stage_path(self.root,ident['token'])/'deploy/vps.sh'
            path.write_bytes(b'changed source')
        if self.tamper=='extra-'+op:
            path=stage.stage_path(self.root,ident['token'])/'extra-source';path.write_bytes(b'unknown');path.chmod(0o600)
        args=sender.operation_args(self.bootstrap,op,ident,size)
        args[0]=sys.executable;args+=['--fixture-root',str(self.root)]
        env={**os.environ,'PHARA_ARCHIVE_STAGE_FIXTURE':'1'}
        if self.fail_after_marker:env['PHARA_ARCHIVE_STAGE_FIXTURE_FAIL_AFTER_MARKER']='1'
        return subprocess.Popen(args,stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,env=env)


@unittest.skipUnless(os.name=='posix','actual POSIX local stage fixture required')
class StageTests(unittest.TestCase):
    def setUp(self):
        self.temp=tempfile.TemporaryDirectory(prefix='phara-archive-stage-fixture-',dir='/tmp');self.addCleanup(self.temp.cleanup)
        self.root=Path(self.temp.name).resolve();self.assertEqual(self.root.parent,Path('/tmp'))
        self.deploy=self.root/'deployment-root';self.deploy.mkdir(mode=0o700)
        self.artifact=self.root/'artifact';self.artifact.mkdir(mode=0o700);self.pin=fixture.stage_fixture(self.artifact)
        query='internal/schema71/sql/fixture.query'
        self.files={name:b'# synthetic source file\n' for name in stage.BASE_FILES}
        self.files[query]=b'SELECT 1;\n'
        self.files['deploy/schema-maintenance-registry.py']=('print('+repr(query)+')\n').encode()
        self.files['deploy/vps.sh']=Path(__file__).with_name('vps.sh').read_bytes()
        for name in ('archive-delta-stage-review.py','archive-delta-review.py','verify-deploy-images.py'):
            self.files['deploy/'+name]=Path(__file__).with_name(name).read_bytes()
        self.files[stage.RECEIPT]=(self.artifact/stage.RECEIPT).read_bytes()
        self.bundle,self.manifest,self.bundle_pin=stage.make_bundle(self.files,SOURCE,self.pin)
        self.bootstrap=self.files['deploy/archive-delta-stage-review.py']
    def transport(self,tamper=None,fail_after_marker=False):return LocalProcessTransport(self.deploy,self.bootstrap,tamper,fail_after_marker)
    def run_stage(self,transport,check=lambda:SOURCE):
        return sender.orchestrate(transport,self.artifact,SOURCE,self.pin,self.bundle,self.manifest,self.bundle_pin,check,fixture=True)
    def assert_no_stage(self):
        self.assertFalse(stage.delta_stages(self.deploy))
        self.assertFalse((self.deploy/stage.TRANSITION).exists())
    def test_current_registered_schema_path_shapes(self):
        for path in ('cmd/phara/migrations/072_quiet_authority.sql','internal/messenger/migrations/010_quiet_authority.sql','internal/schema72/sql/owner-catalog.query','deploy/schema-guards/m071-m072-m010-backup-compatibility.json','internal/messenger/migrations/011_channel_info.sql','internal/schema11/sql/messenger-catalog11.query','internal/schema11/sql/messenger-acl11.query','internal/schema11/sql/messenger-quiet-catalog11.query'):
            self.assertTrue(stage.allowed(path),path)
        for path in ('internal/schema73/sql/owner-catalog.query','internal/messenger/migrations/../../foreign.sql','internal/messenger/other.sql','internal/schema72/sql/secret.json','internal/schema11/sql/messenger-quiet-retire11.query','internal/schema11/sql/arbitrary.query','/etc/passwd','../other'):
            self.assertFalse(stage.allowed(path),path)

    def test_exact_cold_then_warm_local_process(self):
        t=self.transport();sent=self.run_stage(t)
        self.assertEqual(t.ops,['prepare','transfer','finalize','cleanup'])
        self.assertEqual(sent,sum((self.artifact/name).stat().st_size for _,name in delta.NAMES));self.assert_no_stage()
        cache=self.deploy/'.release-transfer-cache';cache.mkdir(mode=0o700)
        # Explicit synthetic previous proof; never ordinary vps/cache promotion.
        delta.retain_after_successful_release(cache,self.artifact,SOURCE,self.pin)
        t=self.transport();self.assertEqual(self.run_stage(t),0);self.assertEqual(t.ops,['prepare','transfer','finalize','cleanup']);self.assert_no_stage()
    def test_expired_main_no_finalize_and_exact_cleanup(self):
        t=self.transport();values=iter([SOURCE,'f'*64])
        with self.assertRaises(sender.PrewriteFailure) as err:self.run_stage(t,lambda:next(values))
        self.assertFalse(err.exception.safe_full_fallback);self.assertEqual(t.ops,['prepare','transfer','cleanup']);self.assert_no_stage()
        t=self.transport()
        with self.assertRaises(sender.PrewriteFailure) as err:self.run_stage(t,lambda:'f'*64)
        self.assertFalse(err.exception.safe_full_fallback);self.assertEqual(t.ops,[])
    def test_source_tamper_before_transfer_cleaned(self):
        for change in ('transfer','extra-transfer'):
            t=self.transport(change)
            with self.assertRaises(sender.PrewriteFailure) as err:self.run_stage(t)
            self.assertTrue(err.exception.safe_full_fallback);self.assertEqual(t.ops,['prepare','transfer','cleanup']);self.assert_no_stage()
    def test_finalization_failure_never_fallback_or_cleanup(self):
        t=self.transport('finalize')
        with self.assertRaises(sender.UncertainRelease):self.run_stage(t)
        self.assertEqual(t.ops,['prepare','transfer','finalize']);p=stage.stage_path(self.deploy,t.last_ident['token']);self.assertTrue(p.is_dir())
        # Test-only explicit inspection/cleanup; orchestrator did not auto-clean.
        self.assertEqual(stage.state(p,t.last_ident,{'verified'})['phase'],'verified')
        stage.cleanup(self.deploy,t.last_ident);self.assert_no_stage()
    def test_wrong_bundle_and_unsafe_tar_refused_before_stage(self):
        ident=stage.identity('a'*32,SOURCE,self.pin,self.manifest,self.bundle_pin)
        with self.assertRaises(stage.Invalid):stage.prepare(self.deploy,ident,self.bundle+b'x')
        out=io.BytesIO()
        with tarfile.open(fileobj=out,mode='w') as tar:
            info=tarfile.TarInfo('../outside');info.size=1;tar.addfile(info,io.BytesIO(b'x'))
        bad=out.getvalue();ident=stage.identity('b'*32,SOURCE,self.pin,self.manifest,stage.sha(bad))
        with self.assertRaises(stage.Invalid):stage.prepare(self.deploy,ident,bad)
        self.assert_no_stage();self.assertFalse((self.root/'outside').exists())
    def test_fixed_ssh_argv_and_live_guard(self):
        # Only dummy empty local files; no credential material or ssh execution.
        key=self.root/'placeholder-key';known=self.root/'placeholder-hosts'
        for p in (key,known):p.touch(mode=0o600);p.chmod(0o600)
        spec=sender.SshTransport('fixture.invalid','fixture',22,key,known,self.bootstrap)
        ident=stage.identity('a'*32,SOURCE,self.pin,self.manifest,self.bundle_pin)
        argv=spec.argv('prepare',ident,len(self.bundle))
        self.assertEqual(argv[-2],'fixture.invalid');self.assertEqual(shlex.split(argv[-1]),sender.operation_args(self.bootstrap,'prepare',ident,len(self.bundle)))
        for flag in ('StrictHostKeyChecking=yes','BatchMode=yes','IdentitiesOnly=yes','IdentityAgent=none','ProxyCommand=none','ForwardAgent=no','GlobalKnownHostsFile=/dev/null'):self.assertIn(flag,argv)
        with self.assertRaises(stage.Invalid):sender.SshTransport('fixture.invalid;echo','fixture',22,key,known,self.bootstrap)
        # Absence is explicitly disabled, wrong owner cannot authorize live.
        self.assertFalse(stage.capability(self.deploy))
        marker=self.deploy/stage.CAPABILITY_MARKER;marker.write_bytes(stage.CAPABILITY_BYTES);marker.chmod(0o444)
        with self.assertRaises((stage.Invalid,FileNotFoundError)):stage.capability(self.deploy)
        marker.unlink();self.assert_no_stage()
    def test_uncertain_marker_blocks_new_capability_and_cleanup(self):
        t=self.transport(fail_after_marker=True)
        with self.assertRaises(sender.UncertainRelease):self.run_stage(t)
        self.assertEqual(t.ops,['prepare','transfer','finalize'])
        p=stage.stage_path(self.deploy,t.last_ident['token'])
        self.assertEqual(stage.state(p,t.last_ident,{'uncertain'})['phase'],'uncertain')
        stage.check_transition(self.deploy,p,t.last_ident)
        with self.assertRaises(stage.Invalid):stage.capability(self.deploy)
        with self.assertRaises(stage.Invalid):stage.cleanup(self.deploy,t.last_ident)
        self.assertTrue(p.is_dir());self.assertTrue((self.deploy/stage.TRANSITION).is_file())
        # Explicit synthetic fixture cleanup only, never automatic recovery.
        with stage.deploy_lock(self.deploy):
            stage.check_transition(self.deploy,p,t.last_ident);stage.safe_remove(p);(self.deploy/stage.TRANSITION).unlink()
        self.assert_no_stage()


if __name__=='__main__':unittest.main()
