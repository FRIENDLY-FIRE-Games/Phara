#!/usr/bin/env python3
"""Focused ordinary delta gate tests. No production vps/SSH or root marker."""
import contextlib
import errno
import importlib.util
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

spec=importlib.util.spec_from_file_location('ordinary_delta',Path(__file__).with_name('archive-delta-ordinary.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
stage=m.sender.stage
SOURCE='a'*64
RECEIPT='b'*64


class FallbackTests(unittest.TestCase):
    def run_reviewed(self,main=lambda:SOURCE):return m.run_reviewed(None,None,SOURCE,RECEIPT,b'', 'c'*64,'d'*64,main)
    def test_explicit_disabled_only_full_route(self):
        with patch.object(m.sender,'capability_probe',return_value=False),patch.object(m.sender,'orchestrate') as run:
            self.assertEqual(self.run_reviewed(),10);run.assert_not_called()
    def test_success_and_safe_prewrite_only(self):
        with patch.object(m.sender,'capability_probe',return_value=True),patch.object(m.sender,'orchestrate',return_value=123) as run:
            self.assertEqual(self.run_reviewed(),0);run.assert_called_once()
        with patch.object(m.sender,'capability_probe',return_value=True),patch.object(m.sender,'orchestrate',side_effect=m.sender.PrewriteFailure('cleaned',safe_full_fallback=True)):
            self.assertEqual(self.run_reviewed(),10)
        with patch.object(m.sender,'capability_probe',return_value=True),patch.object(m.sender,'orchestrate',side_effect=m.sender.PrewriteFailure('unclean')):
            with self.assertRaises(m.sender.PrewriteFailure):self.run_reviewed()
    def test_late_superseded_or_uncertain_never_fallback(self):
        with patch.object(m.sender,'capability_probe',return_value=True),patch.object(m.sender,'orchestrate',side_effect=m.sender.PrewriteFailure('cleaned',safe_full_fallback=True)),patch.object(m.time,'monotonic',side_effect=[0,121]):
            with self.assertRaises(m.sender.PrewriteFailure):self.run_reviewed()
        with patch.object(m.sender,'capability_probe',return_value=True),patch.object(m.sender,'orchestrate',side_effect=m.sender.PrewriteFailure('cleaned',safe_full_fallback=True)):
            values=iter([SOURCE,'f'*64])
            with self.assertRaises(m.sender.PrewriteFailure):self.run_reviewed(lambda:next(values))
        with patch.object(m.sender,'capability_probe',return_value=True),patch.object(m.sender,'orchestrate',side_effect=m.sender.UncertainRelease('uncertain')):
            with self.assertRaises(m.sender.UncertainRelease):self.run_reviewed()
    def test_capability_error_not_treated_as_disabled(self):
        with patch.object(m.sender,'capability_probe',side_effect=stage.Invalid('unresolved transition')),patch.object(m.sender,'orchestrate') as run:
            with self.assertRaises(stage.Invalid):self.run_reviewed()
            run.assert_not_called()


@unittest.skipUnless(os.name=='posix','actual Bash/Linux mutex guard required')
class GuardTests(unittest.TestCase):
    def setUp(self):
        self.temp=tempfile.TemporaryDirectory(prefix='phara-archive-guard-',dir='/tmp');self.addCleanup(self.temp.cleanup)
        self.root=Path(self.temp.name).resolve();self.assertEqual(self.root.parent,Path('/tmp'))
        self.full=self.root/'.release.full';self.full.mkdir(mode=0o700)
        self.ident=stage.identity('a'*32,SOURCE,RECEIPT,'c'*64,'d'*64)
        self.delta=stage.stage_path(self.root,self.ident['token']);self.marker=self.root/stage.TRANSITION
        source=Path(__file__).with_name('vps.sh').read_text();self.guard=source.split('# BEGIN exact archive-delta transition guard (same existing deployment mutex)',1)[1].split('# END exact archive-delta transition guard',1)[0]
    def run_guard(self,path=None,source=SOURCE,receipt=RECEIPT,inherit=False):
        prefix='set -euo pipefail\numask 077\ncd -- "$1"\nstage="$2"\ncommit="$3"\nreceipt_sha="$4"\n'
        return subprocess.run(['bash','-ec',prefix+self.guard,'--',str(self.root),str(path or self.full),source,receipt],stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=5,pass_fds=(9,) if inherit else ())
    def marked_stage(self):
        self.delta.mkdir(mode=0o700);stage.write_new(self.delta/'.transfer.lock',b'lock\n');stage.write_new(self.delta/stage.STATE,stage.canonical({**self.ident,'created':1,'phase':'committing'}));stage.write_new(self.marker,stage.transition_bytes(self.delta,self.ident))
    @contextlib.contextmanager
    def wrong_fd9(self,path):
        fd=os.open(path,os.O_RDWR|os.O_NOFOLLOW)
        try:
            if fd!=9:
                try:os.fstat(9)
                except OSError as exc:self.assertEqual(exc.errno,errno.EBADF)
                else:self.fail('fixture FD9 already occupied')
                os.dup2(fd,9,inheritable=True)
            try:yield
            finally:
                if fd!=9:os.close(9)
        finally:os.close(fd)
    def test_default_off_and_exact_only_inherited_transition(self):
        self.assertEqual(self.run_guard().returncode,0)
        self.delta.mkdir(mode=0o700);stage.write_new(self.delta/'.transfer.lock',b'lock\n')
        self.assertNotEqual(self.run_guard().returncode,0);self.assertNotEqual(self.run_guard(self.delta).returncode,0)
        stage.write_new(self.delta/stage.STATE,stage.canonical({**self.ident,'created':1,'phase':'committing'}))
        stage.write_new(self.marker,stage.transition_bytes(self.delta,self.ident))
        self.assertNotEqual(self.run_guard(self.delta).returncode,0)
        with stage.stage_lock(self.delta),stage.deploy_lock(self.root) as fd,stage.inherited_lock9(self.root,fd):
            self.assertEqual(self.run_guard(self.delta,inherit=True).returncode,0)
            (self.delta/stage.STATE).write_bytes(stage.canonical({**self.ident,'created':1,'phase':'uncertain'}))
            self.assertNotEqual(self.run_guard(self.delta,inherit=True).returncode,0)
            (self.delta/stage.STATE).write_bytes(stage.canonical({**self.ident,'created':1,'phase':'committing'}))
            for path,source,receipt in ((self.full,SOURCE,RECEIPT),(self.delta,'f'*64,RECEIPT),(self.delta,SOURCE,'e'*64)):
                self.assertNotEqual(self.run_guard(path,source,receipt,inherit=True).returncode,0)
            # Concurrent ordinary client with no inherited description cannot proceed.
            self.assertNotEqual(self.run_guard().returncode,0)
            other=stage.stage_path(self.root,'e'*32);other.mkdir(mode=0o700)
            self.assertNotEqual(self.run_guard(self.delta,inherit=True).returncode,0);other.rmdir()
        # Stale/uncertain marker with no owning stage lock cannot be resumed
        # merely by taking a fresh otherwise valid original deployment lock.
        with stage.deploy_lock(self.root) as fd,stage.inherited_lock9(self.root,fd):
            self.assertNotEqual(self.run_guard(self.delta,inherit=True).returncode,0)
        self.marker.unlink();(self.delta/'.transfer.lock').unlink();(self.delta/stage.STATE).unlink();self.delta.rmdir();self.assertEqual(self.run_guard().returncode,0)
    def test_wrong_fd_and_unheld_or_unrelated_lock_refused(self):
        self.marked_stage();lock=self.root/'.deploy.lock';stage.write_new(lock,b'')
        foreign=self.root/'foreign-lock';stage.write_new(foreign,b'x')
        with stage.stage_lock(self.delta):
            with self.wrong_fd9(foreign):self.assertNotEqual(self.run_guard(self.delta,inherit=True).returncode,0)
            with self.wrong_fd9(lock):self.assertNotEqual(self.run_guard(self.delta,inherit=True).returncode,0)
            with stage.deploy_lock(self.root):
                # Same inode, different open description; other owner's real
                # lock is held, but FD9 cannot adopt it.
                with self.wrong_fd9(lock):self.assertNotEqual(self.run_guard(self.delta,inherit=True).returncode,0)
        self.assertEqual(foreign.read_bytes(),b'x')
    def test_malformed_marker_and_lock_refused(self):
        self.delta.mkdir(mode=0o700);stage.write_new(self.delta/'.transfer.lock',b'lock\n');stage.write_new(self.marker,b'wrong marker\n')
        self.assertNotEqual(self.run_guard(self.delta).returncode,0);self.marker.unlink()
        foreign=self.root/'foreign';stage.write_new(foreign,stage.transition_bytes(self.delta,self.ident));self.marker.symlink_to(foreign)
        self.assertNotEqual(self.run_guard(self.delta).returncode,0);self.assertEqual(foreign.read_bytes(),stage.transition_bytes(self.delta,self.ident));self.marker.unlink()
        stage.write_new(self.marker,stage.transition_bytes(self.delta,self.ident));self.marker.chmod(0o644)
        self.assertNotEqual(self.run_guard(self.delta).returncode,0);self.marker.unlink();(self.delta/'.transfer.lock').unlink();self.delta.rmdir()
        lock=self.root/'.deploy.lock'
        if lock.exists():lock.unlink()
        lock.symlink_to(foreign)
        self.assertNotEqual(self.run_guard().returncode,0);self.assertEqual(foreign.read_bytes(),stage.transition_bytes(self.delta,self.ident));lock.unlink()
        with stage.deploy_lock(self.root):self.assertNotEqual(self.run_guard().returncode,0)
        self.assertEqual(self.run_guard().returncode,0)


if __name__=='__main__':unittest.main()
