#!/usr/bin/env python3
"""Focused actual POSIX lock-only independent maintenance gate tests.

No Docker, PG, service, network or production path. Actual existing functions
receive private synthetic root, original lock file and held FD9 only.
"""
import contextlib
import errno
import importlib.util
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


def load(name,file):
    spec=importlib.util.spec_from_file_location(name,Path(__file__).with_name(file));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);return m

stage=load('delta_stage','archive-delta-stage-review.py')
schema=load('schema_guard','schema-maintenance-runner.py')
voice=load('voice_guard','voice-regular-managed-executor.py')
presence=load('presence_guard','presence-private-managed-adapter.py')
SOURCE='a'*64;TOKEN='b'*32


@unittest.skipUnless(os.name=='posix','kernel POSIX lock-only fixture required')
class GuardTests(unittest.TestCase):
    def setUp(self):
        temp=tempfile.TemporaryDirectory(prefix='phara-delta-maintenance-guard-',dir='/tmp');self.addCleanup(temp.cleanup);self.root=Path(temp.name).resolve();self.assertEqual(self.root.parent,Path('/tmp'))
        schema.ROOT=self.root;voice.ROOT=self.root;voice.OWNER=os.geteuid()
        self.lock=self.root/'.deploy.lock';stage.write_new(self.lock,b'')
        self.marker=self.root/stage.TRANSITION;self.path=stage.stage_path(self.root,TOKEN)
        self.receipt=stage.sha(b'{"synthetic-receipt":true}')
        self.ident=stage.identity(TOKEN,SOURCE,self.receipt,'c'*64,'d'*64)
    def schema_call(self,allowed):
        try:os.fstat(9)
        except OSError as exc:self.assertEqual(exc.errno,errno.EBADF)
        else:self.fail('test FD9 occupied')
        try:
            if allowed:schema.lock()
            else:
                with self.assertRaisesRegex(schema.Refused,'archive-delta-continuation-required'):schema.lock()
        finally:
            try:os.close(9)
            except OSError:pass
    def independent_voice(self,allowed):
        with stage.deploy_lock(self.root) as fd,stage.inherited_lock9(self.root,fd):
            if allowed:voice.lock()
            else:
                with self.assertRaisesRegex(voice.Refusal,'archive-delta-continuation-required'):voice.lock()
    def make_delta(self,marker=True):
        self.path.mkdir(mode=0o700);stage.write_new(self.path/'.transfer.lock',b'lock\n');stage.write_new(self.path/stage.RECEIPT,b'{"synthetic-receipt":true}');stage.write_new(self.path/stage.STATE,stage.canonical({**self.ident,'created':1,'phase':'committing'}))
        if marker:stage.write_new(self.marker,stage.transition_bytes(self.path,self.ident))
    @contextlib.contextmanager
    def wrong_fd9(self,path):
        fd=os.open(path,os.O_RDWR|os.O_NOFOLLOW)
        try:
            if fd!=9:
                try:os.fstat(9)
                except OSError as exc:self.assertEqual(exc.errno,errno.EBADF)
                else:self.fail('test FD9 already occupied')
                os.dup2(fd,9,inheritable=True)
            try:yield
            finally:
                if fd!=9:os.close(9)
        finally:os.close(fd)
    def test_independent_absent_and_ordinary_stage_allowed(self):
        self.schema_call(True);self.independent_voice(True)
        (self.root/'.release.Ab123456').mkdir(mode=0o700)
        self.schema_call(True);self.independent_voice(True)
    def test_independent_uncertain_marker_or_unresolved_stage_refused(self):
        stage.write_new(self.marker,b'uncertain synthetic marker')
        self.schema_call(False);self.independent_voice(False);self.marker.unlink()
        self.path.mkdir(mode=0o700)
        self.schema_call(False);self.independent_voice(False);self.path.rmdir()
        old=self.root/'.release-delta.old';old.mkdir(mode=0o700)
        self.schema_call(False);self.independent_voice(False)
    def test_exact_vps_voice_and_presence_continuation_under_same_held_fd9(self):
        self.make_delta()
        with stage.stage_lock(self.path),stage.deploy_lock(self.root) as fd,stage.inherited_lock9(self.root,fd):
            voice.lock(False,self.path,SOURCE,self.receipt)
            voice.lock(False,self.path,SOURCE)  # derive exact staged receipt when ordinary voice has no explicit receipt arg
            host=object.__new__(presence.Host);host.v=voice;host.stage=self.path;host.release=SOURCE;host.receipt_sha=self.receipt
            host.lock()
            (self.path/stage.STATE).write_bytes(stage.canonical({**self.ident,'created':1,'phase':'uncertain'}))
            with self.assertRaisesRegex(voice.Refusal,'archive-delta-stage-not-committing'):voice.lock(False,self.path,SOURCE,self.receipt)
            with self.assertRaisesRegex(voice.Refusal,'archive-delta-stage-not-committing'):host.lock()
            (self.path/stage.STATE).write_bytes(stage.canonical({**self.ident,'created':1,'phase':'committing'}))
            for path,release,pin in ((self.path,'f'*64,self.receipt),(self.path,SOURCE,'e'*64),(self.root/'.release.Ab123456',SOURCE,self.receipt)):
                with self.assertRaises(voice.Refusal):voice.lock(False,path,release,pin)
            other=stage.stage_path(self.root,'e'*32);other.mkdir(mode=0o700)
            with self.assertRaises(voice.Refusal):voice.lock(False,self.path,SOURCE,self.receipt)
            other.rmdir()
            self.marker.write_bytes(b'wrong marker\n')
            with self.assertRaisesRegex(voice.Refusal,'archive-delta-marker-mismatch'):voice.lock(False,self.path,SOURCE,self.receipt)
            self.marker.write_bytes(stage.transition_bytes(self.path,self.ident))
    def test_wrong_fd_and_unheld_or_stale_stage_never_resume(self):
        self.make_delta();foreign=self.root/'foreign-lock';stage.write_new(foreign,b'x')
        with stage.stage_lock(self.path):
            with self.wrong_fd9(foreign):
                with self.assertRaisesRegex(voice.Refusal,'original-lock'):voice.lock(False,self.path,SOURCE,self.receipt)
            with self.wrong_fd9(self.lock):
                with self.assertRaisesRegex(voice.Refusal,'archive-delta-lock-not-held'):voice.lock(False,self.path,SOURCE,self.receipt)
            with stage.deploy_lock(self.root):
                with self.wrong_fd9(self.lock):
                    with self.assertRaises(BlockingIOError):voice.lock(False,self.path,SOURCE,self.receipt)
        with stage.deploy_lock(self.root) as fd,stage.inherited_lock9(self.root,fd):
            with self.assertRaisesRegex(voice.Refusal,'archive-delta-lock-not-held'):voice.lock(False,self.path,SOURCE,self.receipt)
        self.assertEqual(foreign.read_bytes(),b'x')
    def test_independent_messenger_cli_denied_before_service_or_workspace(self):
        deploy=self.root/'deploy';deploy.mkdir(mode=0o700)
        for name in ('messenger-vps.sh','voice-pilot-guard.sh'):shutil.copyfile(Path(__file__).with_name(name),deploy/name)
        (self.root/'.env').write_text('# synthetic fixture; no config\n');(self.root/'compose.yaml').write_text('# synthetic fixture\n')
        def guard():return subprocess.run(['bash','-ec','cd -- "$1"; source "$2"; messenger_archive_delta_require_inactive','--',str(self.root),str(deploy/'messenger-vps.sh')],stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=5)
        self.assertEqual(guard().returncode,0)
        ordinary=self.root/'.release.Ab123456';ordinary.mkdir(mode=0o700);self.assertEqual(guard().returncode,0)
        for kind in ('marker','stage'):
            if kind=='marker':stage.write_new(self.marker,b'uncertain marker')
            else:self.path.mkdir(mode=0o700)
            result=subprocess.run(['bash',str(deploy/'messenger-vps.sh'),'prepare'],stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=5)
            self.assertNotEqual(result.returncode,0);self.assertIn(b'Archive delta',result.stderr);self.assertNotIn(b'Workspace cluster selector',result.stderr)
            self.assertNotEqual(guard().returncode,0)
            if kind=='marker':self.marker.unlink()
            else:self.path.rmdir()
        # Read/backup branch retains original wait-lock behavior and does not
        # invoke mutation guard; do not execute any actual backup command.
        text=(deploy/'messenger-vps.sh').read_text();tail=text.split('messenger_cli() {',1)[1]
        self.assertIn('if [[ "$action" == backup-* ]]; then\n    # Existing read/backup recovery path unchanged.\n    exec 9>.deploy.lock\n    flock -w 120 9',tail)
        self.assertLess(tail.index('messenger_archive_delta_require_inactive || exit 1'),tail.index('WORKSPACE_SERVICE='))


if __name__=='__main__':unittest.main()
