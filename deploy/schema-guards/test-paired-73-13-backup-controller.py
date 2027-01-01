"""Pure backup-only and exact target controller promotion tests; no live IO."""
import copy,importlib.util,os,pathlib,sys,types,unittest,tempfile
from unittest.mock import patch
HERE=pathlib.Path(__file__).resolve().parent;ROOT=HERE.parents[1]
if os.name=='nt':sys.modules.setdefault('fcntl',types.ModuleType('fcntl'))
def load(name,p):
    s=importlib.util.spec_from_file_location(name,p);m=importlib.util.module_from_spec(s);sys.modules[name]=m;s.loader.exec_module(m);return m
b=load('backup_only',HERE/'paired-73-13-backup-only.py');p=load('promotion',HERE/'paired-73-13-controller-promotion.py');fixture=load('journal_fixture',HERE/'test-paired-73-13-maintenance-adapter.py');m=fixture.m;h=fixture.h
candidate_dir=HERE/'paired-73-13-promoted-controller'
class IO:
    def __init__(self,source_hashes):self.files={n:(ROOT/n).read_bytes() for n in p.FILES};self.retained={};self.events=[];self.fault=None;self.sources=source_hashes
    def projected(self,candidate):return p.projected_sources(self.sources,candidate)
    def current(self,n):return self.files[n]
    def source(self,n):return (ROOT/n).read_bytes()
    def retain(self,n,raw):self.events.append(('retain',n));self.retained[n]=raw
    def replace(self,n,expected,raw):
        self.events.append(('replace',n));assert self.files[n]==expected
        if self.fault==n:raise OSError('synthetic fault')
        self.files[n]=raw
class BackupTest(unittest.TestCase):
    def test_exact_backup_services_no_runtime_or_flag_override(self):
        for kind,service in [('workspace','workspace-backup'),('messenger','messenger-local-backup')]:
            plan=b.commands('/opt/phara/.release.fixture',h(1),'old',kind,h(2),{'tag':'phara-backup:'+h(2),'image':'sha256:'+h(3)},h(4),h(5))
            self.assertIn(str(b.receipt_path('/opt/phara/.release.fixture',h(5)))+':/opt/phara/schema-backup-receipt.py:ro',plan['status']);self.assertNotIn('/opt/phara/.release.fixture/deploy/schema-backup-receipt.py:/opt/phara/schema-backup-receipt.py:ro',plan['status']);self.assertEqual(plan['capture'][-2:],(service,'create'));self.assertEqual(plan['status'][-6],service);self.assertEqual(plan['status'][-4:],('/opt/phara/schema-backup-receipt.py',kind,'status',h(4)))
            for name in ('capture','status'):
                self.assertIn('--no-deps',plan[name]);self.assertIn('--pull',plan[name]);self.assertIn('never',plan[name]);self.assertNotIn('up',plan[name]);self.assertNotIn('app',plan[name]);self.assertNotIn('platform',plan[name])
            self.assertNotIn('PHARA_MESSENGER_CHANNEL_INFO_ENABLED',plan['env']);self.assertIn('/paired-'+h(1)+'/old-'+kind,plan['env']['PHARA_PAIRED_BACKUP_STORE'].replace('\\','/'))
            self.assertIn('--network',plan['empty']);self.assertIn('none',plan['empty']);self.assertIn('readonly',','.join(plan['empty']))
        for bad in ('app','messenger-migrate','restore'):
            with self.assertRaises(b.Refused):b.commands('/opt/phara/.release.fixture',h(1),'old',bad,h(2),{'tag':'phara-backup:'+h(2),'image':'sha256:'+h(3)},h(4),h(5))
    def test_separate_store_and_isolated_restore_only(self):
        self.assertEqual(len({b.expected_directory(h(1),w,k) for w in b.SCHEMAS for k in b.SCHEMAS[w]}),4)
        with self.assertRaises(b.Refused):b.restore_store_binding(h(1),'old','messenger','phara')
        r=b.restore_store_binding(h(1),'target','messenger','phara-messenger-restore-abcdef');self.assertTrue(r['readOnly']);self.assertTrue(r['path'].replace('\\','/').endswith('/target-messenger'))
    def test_receipt_rejects_stale_wrong_scope_schema_stack_and_point(self):
        now=1798761600;point='20270101T000000Z-000000000001';stamp=int(b.datetime.datetime.strptime(point.split('-')[0],'%Y%m%dT%H%M%SZ').replace(tzinfo=b.datetime.timezone.utc).timestamp());now=stamp+60
        r={'format':1,'service':'workspace','point':point,'schema':72,'postgresMajor':17,'ciphertextSHA256':h(1),'authenticatedMarkerSHA256':h(2),'helperStackSHA256':h(3),'scopeSHA256':h(4)}
        self.assertEqual(b.receipt(b.canonical(r)+b'\n','workspace','old',h(3),h(4),point,stamp,now),r)
        for key,value in [('scopeSHA256',h(9)),('schema',73),('helperStackSHA256',h(9)),('point','20261231T000000Z-000000000001')]:
            with self.assertRaises(b.Refused):b.receipt(b.canonical({**r,key:value})+b'\n','workspace','old',h(3),h(4),point,stamp,now)
        with self.assertRaises(b.Refused):b.receipt(b.canonical(r)+b'\n','workspace','old',h(3),h(4),point,stamp+1,now)
    def test_capture_sequence_checks_barrier_and_never_uses_runtime_setup(self):
        events=[];point='20270101T000000Z-000000000001';stamp=int(b.datetime.datetime.strptime(point.split('-')[0],'%Y%m%dT%H%M%SZ').replace(tzinfo=b.datetime.timezone.utc).timestamp());scope=h(4);stack=h(3)
        images={k:{'tag':'phara-backup:'+h(2),'image':'sha256:'+h(5)} for k in ('workspace','messenger')}
        r={'approvalSHA256':h(1),'barrierAt':stamp,'approved':{'plan':{'scopeSHA256':scope}}}
        class Runner:
            def docker(self,*argv,**kw):
                events.append(argv)
                if argv[0]=='run':return b''
                if argv[-1]=='create':return (point+'\n').encode()
                kind=argv[-3];return b.canonical({'format':1,'service':kind,'point':point,'schema':b.SCHEMAS['old'][kind],'postgresMajor':17,'ciphertextSHA256':h(10),'authenticatedMarkerSHA256':h(11),'helperStackSHA256':stack,'scopeSHA256':scope})+b'\n'
        q=b.QuiescentCapture(types.SimpleNamespace(runner=Runner()),None)
        def inputs(r,w,k,image):return stack,b.expected_directory(h(1),w,k),(1,2),b.commands('/opt/phara/.release.fixture',h(1),w,k,h(2),image,stack,h(5))
        approval=b.sha(b.canonical({'combinedApprovalSHA256':h(1),'which':'old','backupImages':images}))
        with patch.object(q,'phase') as barrier,patch.object(q,'directory',return_value=(1,2)),patch.object(q,'check_inputs',side_effect=inputs),patch.object(b,'verified_receipt',return_value={'path':str(b.receipt_path('/opt/phara/.release.fixture',h(5)))}),patch.object(b.time,'time',return_value=stamp+60):
            value=q.capture_pair(r,'old',images,approval)
        self.assertEqual(len(events),6);self.assertEqual([x[0] for x in events],['run','run','compose','compose','compose','compose']);self.assertGreaterEqual(barrier.call_count,7)
        self.assertEqual(set(value['status']),{'workspace','messenger'});self.assertNotIn('restored',value);self.assertNotIn('isolatedRestoreVerified',value['status']['workspace'])
    def test_overlay_exact_pins(self):
        for kind,(name,pin) in b.OVERLAYS.items():self.assertEqual(b.sha((HERE/name).read_bytes()),pin)
class PromotionTest(unittest.TestCase):
    def setUp(self):
        self.c=p.load_candidate(ROOT);self.fx=fixture.AdapterTest();self.fx.setUp();self.sources={k:v for k,v in self.fx.old['sources'].items()}
        for n in p.FILES:self.sources[n]=self.c['files'][n]['old']
        self.fx.approved['targetSourceSHA256']=p.sha(p.canonical(p.projected_sources(self.sources,self.c)))
        self.r=self.fx.postpoint();self.io=IO(self.sources);self.approval=p.sha(p.canonical(p.promotion_approval(self.r,self.c)))
    def test_target_gate_and_old_guard_both_exact(self):
        gate=load('newgate',candidate_dir/'release-schema-gate.py');old=load('oldgate',ROOT/'deploy/release-schema-gate.py');transition=load('newtransition',candidate_dir/'presence-private-managed-transition.py')
        self.assertEqual(old.ordinary_pin(),m.OLD);self.assertEqual(gate.ordinary_pin(),m.TARGET);self.assertTrue(gate.same_schema(m.TARGET,m.TARGET));self.assertFalse(gate.same_schema(m.OLD,m.TARGET));self.assertIn('generate_series(1,13)',gate.sql('messenger'));self.assertEqual(transition.SCHEMA,m.TARGET)
        old_fixture=fixture.fixtures.record();fixture.fixtures.voice(old_fixture)
        with self.assertRaises(transition.Refused):transition.marker_check(old_fixture,True)
        tg=fixture.fixtures.target(old_fixture);tg['schema']=m.TARGET;new=fixture.fixtures.transform(old_fixture,True,2000,tg);raw=fixture.fixtures.voice(new);transition.marker_check(new,True);transition.voice_check(new,raw)
        voice=(candidate_dir/'voice-regular-managed-executor.py').read_text();shell=(candidate_dir/'messenger-vps.sh').read_text()
        self.assertIn("ordinary_pin()=={'workspace':73,'messenger':13}",voice);self.assertIn("'channel-info-maintenance-off'",voice);self.assertIn('messenger-label) == M013',shell);self.assertIn('Channel Info must stay off during numbered maintenance.',shell)
    def test_actual_target_channel_info_guard(self):
        voice=load('target_voice_guard',candidate_dir/'voice-regular-managed-executor.py');gate=load('target_gate_guard',candidate_dir/'release-schema-gate.py');old=load('old_gate_guard',ROOT/'deploy/release-schema-gate.py')
        with patch.object(voice,'smallfile',return_value=b'PHARA_MESSENGER_CHANNEL_INFO_ENABLED=true\n'),patch.object(voice,'exists',return_value=False),patch.object(voice,'schema_gate',return_value=gate),patch.object(voice,'ledger') as ledger:
            self.assertEqual(voice.channel_info_setting(),'true');ledger.assert_called_once_with()
        for marker,selected in ((True,gate),(False,old)):
            with patch.object(voice,'smallfile',return_value=b'PHARA_MESSENGER_CHANNEL_INFO_ENABLED=true\n'),patch.object(voice,'exists',return_value=marker),patch.object(voice,'schema_gate',return_value=selected),patch.object(voice,'ledger') as ledger,self.assertRaises(voice.Refusal):voice.channel_info_setting()
            ledger.assert_not_called()
    def test_refuses_wrong_approval_or_candidate(self):
        with self.assertRaises(p.Refused):p.promote(self.fx.j,self.r,self.c,self.io,h(99),True,True)
        bad=copy.deepcopy(self.c);bad['files'][p.FILES[0]]['target']=h(99)
        with self.assertRaises(p.Refused):p.promote(self.fx.j,self.r,bad,self.io,self.approval,True,True)
        self.assertEqual(self.io.events,[])
    def test_all_old_retained_before_first_write_and_partial_sticky(self):
        self.io.fault=p.FILES[1]
        with self.assertRaises(OSError):p.promote(self.fx.j,self.r,self.c,self.io,self.approval,True,True)
        self.assertEqual(self.io.events[:4],[('retain',n) for n in p.FILES]);self.assertEqual(m.strict(self.fx.store.read(m.JOURNAL))['phase'],'controller-promoting')
        self.assertTrue(all(k in self.fx.store.files for k in (m.JOURNAL,m.PT,m.VT)))
        with self.assertRaises(Exception):p.promote(self.fx.j,self.r,self.c,self.io,self.approval,True,True)
    def test_exact_success_still_sticky_no_runtime_or_marker_clear(self):
        n=p.promote(self.fx.j,self.r,self.c,self.io,self.approval,True,True);self.assertEqual(n['phase'],'controller-promoted')
        self.assertTrue(all(p.sha(self.io.current(name))==self.c['files'][name]['target'] for name in p.FILES));self.assertTrue(all(k in self.fx.store.files for k in (m.JOURNAL,m.PT,m.VT)))
if __name__=='__main__':unittest.main()
