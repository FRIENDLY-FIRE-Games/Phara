#!/usr/bin/env python3
"""Focused ordinary delta gate tests. No production vps/SSH or root marker."""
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
    def run_guard(self,path=None,source=SOURCE,receipt=RECEIPT):
        prefix='set -euo pipefail\numask 077\ncd -- "$1"\nstage="$2"\ncommit="$3"\nreceipt_sha="$4"\n'
        return subprocess.run(['bash','-ec',prefix+self.guard,'--',str(self.root),str(path or self.full),source,receipt],stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=5)
    def test_default_off_and_exact_only_transition(self):
        self.assertEqual(self.run_guard().returncode,0)
        self.delta.mkdir(mode=0o700)
        self.assertNotEqual(self.run_guard().returncode,0);self.assertNotEqual(self.run_guard(self.delta).returncode,0)
        stage.write_new(self.marker,stage.transition_bytes(self.delta,self.ident))
        self.assertEqual(self.run_guard(self.delta).returncode,0)
        for path,source,receipt in ((self.full,SOURCE,RECEIPT),(self.delta,'f'*64,RECEIPT),(self.delta,SOURCE,'e'*64)):
            self.assertNotEqual(self.run_guard(path,source,receipt).returncode,0)
        other=stage.stage_path(self.root,'e'*32);other.mkdir(mode=0o700)
        self.assertNotEqual(self.run_guard(self.delta).returncode,0);other.rmdir()
        self.marker.unlink();self.delta.rmdir();self.assertEqual(self.run_guard().returncode,0)
    def test_malformed_marker_and_lock_refused(self):
        self.delta.mkdir(mode=0o700);stage.write_new(self.marker,b'wrong marker\n')
        self.assertNotEqual(self.run_guard(self.delta).returncode,0);self.marker.unlink()
        foreign=self.root/'foreign';stage.write_new(foreign,stage.transition_bytes(self.delta,self.ident));self.marker.symlink_to(foreign)
        self.assertNotEqual(self.run_guard(self.delta).returncode,0);self.assertEqual(foreign.read_bytes(),stage.transition_bytes(self.delta,self.ident));self.marker.unlink()
        stage.write_new(self.marker,stage.transition_bytes(self.delta,self.ident));self.marker.chmod(0o644)
        self.assertNotEqual(self.run_guard(self.delta).returncode,0);self.marker.unlink();self.delta.rmdir()
        lock=self.root/'.deploy.lock';lock.unlink();lock.symlink_to(foreign)
        self.assertNotEqual(self.run_guard().returncode,0);self.assertEqual(foreign.read_bytes(),stage.transition_bytes(self.delta,self.ident));lock.unlink()
        with stage.deploy_lock(self.root):self.assertNotEqual(self.run_guard().returncode,0)
        self.assertEqual(self.run_guard().returncode,0)


if __name__=='__main__':unittest.main()
