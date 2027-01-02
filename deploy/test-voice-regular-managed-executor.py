import importlib.util
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import sys
import hashlib

spec=importlib.util.spec_from_file_location('managed_voice_executor',Path(__file__).with_name('voice-regular-managed-executor.py'))
m=importlib.util.module_from_spec(spec);sys.modules[spec.name]=m;spec.loader.exec_module(m)

class ManagedExecutor(unittest.TestCase):
    def setUp(self):
        self.tmp=tempfile.TemporaryDirectory()
        self.root=Path(self.tmp.name).resolve()
        m.ROOT=self.root;m.OWNER=os.geteuid();m.STAGE=self.root/'.release.fixture';m.STAGE.mkdir(mode=0o700);(m.STAGE/'deploy').mkdir();(m.STAGE/'deploy/release-schema-gate.py').write_bytes(Path(__file__).with_name('release-schema-gate.py').read_bytes())
        m.CONFIG=self.root/'config.json';m.CONFIG.write_bytes(b'{}')
        for d in (self.root,m.STAGE):
            for name in ('compose.yaml','compose.messenger.yaml'):(d/name).write_bytes((str(d)+name).encode())
        self.old={'release':'a'*64,'image':'sha256:'+'b'*64,'messenger':'9'*64,'messengerMounts':[],'schema':{'workspace':74,'messenger':13},
                  'anchors':{s:{'id':str(i)*64,'image':'sha256:'+'a'*64,'mounts':[],'networks':['phara_default'],'ports':{}} for i,s in enumerate(m.OTHER,1)}}
        self.release='c'*64;self.image='sha256:'+'d'*64;self.sfu='7'*64;self.current='8'*64;self.baseline='6'*64
        self.v={'PHARA_REGULAR_VOICE_CONTROL_IP':'172.29.244.2'}
        m.create(m.marker('enabled'),m.canonical(self.old))
        self.log=[]
        self.patches=[]
        def setmock(name,fn):
            p=patch.object(m,name,side_effect=fn);p.start();self.patches.append(p)
        def note(name,value=None):
            def call(*args,**kwargs): self.log.append((name,args,kwargs));return value
            return call
        for name,value in [('old_contract',None),('stored_release',None),('image_check',None),('expected_messenger_mounts',None),('private_config',None),('local_health',None),('site_health',None),('public_dns',None),('ledger',None),('compose',None),('halt',None),('exact_sfu',None),('recreate',None),('docker',None),('check_id',None),('live',None)]:
            setmock(name,note(name,value))
        setmock('config',note('config',({},self.v)))
        setmock('image_id',note('image_id',self.image))
        setmock('anchors',note('anchors',self.old['anchors']))
        setmock('current_messenger',lambda release,image,enabled:self.current if enabled else self.baseline)
        setmock('sfu_check',note('sfu_check',self.sfu))
        setmock('verify_anchors',note('verify_anchors',self.old['anchors']))
        setmock('view',lambda kind,i,what: False if what=='.State.Running' else self.old['anchors'][next(s for s in ('postgres','messenger-postgres','caddy') if self.old['anchors'][s]['id']==i)]['image'])
        setmock('ids',lambda s:self.current if s=='messenger' else self.old['anchors'][s]['id'])
        setmock('mounts',lambda i:[])
        setmock('nets',lambda i:{'phara_default':{}})
        setmock('ports',lambda i:{})
        setmock('run',lambda *a,**k: self.fail('unexpected external command'))
        p=patch.object(m.time,'sleep',lambda delay:None);p.start();self.patches.append(p)
    def tearDown(self):
        for p in reversed(self.patches):p.stop()
        self.tmp.cleanup()
    def trace(self):return [x[0] for x in self.log]
    def drain(self):m.drain(self.release,'https://fixture.invalid')
    def commit_files(self):
        for name in ('compose.yaml','compose.messenger.yaml'):(self.root/name).write_bytes((m.STAGE/name).read_bytes())
    def test_channel_info_private_literal_and_exact_enable_boundary(self):
        p=self.root/'.messenger.env'
        def write(raw):p.write_bytes(raw);p.chmod(0o600)
        write(b'PHARA_PLATFORM_SCOPE=fixture\n')
        with patch.dict(os.environ,{'PHARA_MESSENGER_CHANNEL_INFO_ENABLED':'true'}):self.assertEqual(m.channel_info_setting(),'false')
        self.assertNotIn('ledger',self.trace())
        write(b'PHARA_MESSENGER_CHANNEL_INFO_ENABLED=false\n');self.assertEqual(m.channel_info_setting(),'false')
        for raw in (b'PHARA_MESSENGER_CHANNEL_INFO_ENABLED=TRUE\n',b'PHARA_MESSENGER_CHANNEL_INFO_ENABLED=\n',b'PHARA_MESSENGER_CHANNEL_INFO_ENABLED=true\nPHARA_MESSENGER_CHANNEL_INFO_ENABLED=false\n'):
            write(raw)
            with self.assertRaisesRegex(m.Refusal,'channel-info-config'):m.channel_info_setting()
        write(b'PHARA_MESSENGER_CHANNEL_INFO_ENABLED=true\n')
        for marker in ('.schema-maintenance.transition','.schema-maintenance.recovery'):
            q=self.root/marker;q.write_bytes(b'fixture')
            with self.assertRaisesRegex(m.Refusal,'channel-info-maintenance-off'):m.channel_info_setting()
            q.unlink()
        with patch.object(m,'schema_gate') as gate:
            gate.return_value.ordinary_pin.return_value={'workspace':72,'messenger':10}
            with self.assertRaisesRegex(m.Refusal,'channel-info-schema-pin'):m.channel_info_setting()
        with patch.object(m,'ledger',side_effect=m.Refusal('schema-drift')):
            with self.assertRaisesRegex(m.Refusal,'schema-drift'):m.channel_info_setting()
        self.assertEqual(m.channel_info_setting(),'true');self.assertIn('ledger',self.trace())

    def test_same_release_verification_only_requires_exact_commit_and_health(self):
        with self.assertRaisesRegex(m.Refusal,'same-release'):m.check_current(self.old['release'],'https://fixture.invalid')
        with self.assertRaisesRegex(m.Refusal,'different-release'):m.verify_current(self.release,'https://fixture.invalid')
        with self.assertRaisesRegex(m.Refusal,'committed-source-drift'):m.verify_current(self.old['release'],'https://fixture.invalid')
        self.commit_files();self.log.clear();m.verify_current(self.old['release'],'https://fixture.invalid')
        self.assertEqual(m.markers(),['enabled']);self.assertEqual(m.smallfile(m.marker('enabled'),0o600),m.canonical(self.old))
        self.assertIn('ledger',self.trace());self.assertIn('local_health',self.trace());self.assertIn('site_health',self.trace())
        self.assertFalse(any(x in self.trace() for x in ('halt','recreate','docker')))
        for name in ('ledger','local_health','site_health'):
            with patch.object(m,name,side_effect=m.Refusal('fixture-refusal')),self.assertRaisesRegex(m.Refusal,'fixture-refusal'):
                m.verify_current(self.old['release'],'https://fixture.invalid')
        self.assertEqual(m.markers(),['enabled'])
        self.assertFalse(any(x in self.trace() for x in ('halt','recreate','docker')))

    def test_same_release_shell_branch_exits_before_mutating_ordinary_path(self):
        text=Path(__file__).with_name('vps.sh').read_text(encoding='utf-8')
        branch=text.split('# A retry of the exact official artifact',1)[1].split('managed_voice_op check',1)[0]
        for guard in ('verify-present','managed_voice_op verify-current','messenger_public_health enabled','cmp -s','exit 0'):
            self.assertIn(guard,branch)
        for forbidden in ('ensure-local','docker image load','managed_voice_op drain','stop app','run --rm --no-deps','messenger_install_files'):
            self.assertNotIn(forbidden,branch)

    def test_preflight_refusal_leaves_old_mode(self):
        with patch.object(m,'public_dns',side_effect=m.Refusal('public-ip-changed')):
            with self.assertRaises(m.Refusal):self.drain()
        self.assertEqual(m.markers(),['enabled'])
        self.assertNotIn('halt',self.trace())
    def test_old_or_partial_schema_marker_refuses_before_mutation(self):
        enabled=m.marker('enabled')
        for pin in ({'workspace':72,'messenger':11},{'workspace':73,'messenger':13},{'workspace':74,'messenger':12},{'workspace':75,'messenger':13},{'workspace':74,'messenger':True},{'workspace':72,'messenger':10},{'workspace':72,'messenger':12},{'workspace':71,'messenger':9},{'workspace':72,'messenger':9},{'workspace':71,'messenger':10},{'workspace':73,'messenger':10}):
            with self.subTest(pin=pin):
                raw=m.canonical(dict(self.old,schema=pin));enabled.write_bytes(raw);self.log.clear()
                # A non-integer schema is rejected by the exact source gate
                # before its mismatch predicate is reached. Both denial paths
                # must preserve the marker and perform no host mutation.
                if type(pin['messenger']) is not int:
                    with self.assertRaisesRegex(ValueError,'invalid enabled schema pin'):self.drain()
                else:
                    with self.assertRaisesRegex(m.Refusal,'numbered-schema-maintenance-required'):self.drain()
                self.assertEqual(m.markers(),['enabled']);self.assertEqual(m.smallfile(enabled,0o600),raw)
                self.assertFalse(any(x in self.trace() for x in ('ledger','halt','recreate','docker','compose')))
    def test_exact_drain_and_new_voice_commit(self):
        self.drain()
        self.assertEqual(m.markers(),['transition'])
        r=m.strict(m.smallfile(m.marker('transition'),0o600));self.assertEqual(r['phase'],'deploying-text')
        halts=[x[1] for x in self.log if x[0]=='halt'];self.assertEqual(halts,[(self.current,'messenger'),(self.sfu,'livekit')])
        self.commit_files();m.finish(self.release,'https://fixture.invalid')
        self.assertEqual(m.markers(),['enabled'])
        record=m.strict(m.smallfile(m.marker('enabled'),0o600))
        self.assertEqual(record['release'],self.release)
        self.assertEqual(record['messenger'],self.baseline)
        self.assertLess(self.trace().index('docker'),self.trace().index('recreate'))
    def test_postcommit_failure_recovers_new_text_and_sticky_marker(self):
        self.drain();self.commit_files()
        with patch.object(m,'recreate',side_effect=m.Refusal('simulated-restart')):
            with self.assertRaises(m.Refusal):m.finish(self.release,'https://fixture.invalid')
        r=m.strict(m.smallfile(m.marker('transition'),0o600));self.assertTrue(r['textCommitted'])
        m.recover(self.release,'https://fixture.invalid')
        self.assertEqual(m.markers(),['rollback'])
        self.assertEqual([x[1] for x in self.log if x[0]=='recreate'][-1],(self.release,False))
    def test_precommit_failure_recovers_old_text_and_sticky_marker(self):
        self.drain();m.recover(self.release,'https://fixture.invalid')
        self.assertEqual(m.markers(),['rollback'])
        actions=[x[1] for x in self.log if x[0]=='compose']
        self.assertEqual(actions[-1][0:2],(self.old['release'],False))
        self.assertIn('app',actions[-1]);self.assertIn('platform',actions[-1]);self.assertIn('messenger',actions[-1])
    def test_explicit_retry_from_verified_old_baseline(self):
        self.drain();m.recover(self.release,'https://fixture.invalid')
        self.assertEqual(m.markers(),['rollback'])
        m.retry(self.release,'https://fixture.invalid')
        self.assertEqual(m.markers(),['enabled'])
        self.assertEqual(m.strict(m.smallfile(m.marker('enabled'),0o600))['release'],self.old['release'])
    def test_retry_failure_stays_on_text(self):
        self.drain();m.recover(self.release,'https://fixture.invalid')
        with patch.object(m,'private_config',side_effect=m.Refusal('retry-config')):
            with self.assertRaises(m.Refusal):m.retry(self.release,'https://fixture.invalid')
        self.assertEqual(m.markers(),['rollback'])
    def test_mixed_commit_refuses_recovery_without_stopping(self):
        self.drain();self.commit_files()
        previous=self.trace().count('halt')
        with self.assertRaises(m.Refusal):m.recover(self.release,'https://fixture.invalid')
        self.assertEqual(self.trace().count('halt'),previous)
        self.assertEqual(m.markers(),['transition'])

if __name__=='__main__':unittest.main()
