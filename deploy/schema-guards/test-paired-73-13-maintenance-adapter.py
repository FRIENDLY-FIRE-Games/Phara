"""Pure journal/fault-injection tests; no Docker, root host, or real markers."""
import copy,importlib.util,json,os,pathlib,sys,types,unittest
HERE=pathlib.Path(__file__).resolve().parent;ROOT=HERE.parents[1]
if os.name=='nt':sys.modules.setdefault('fcntl',types.ModuleType('fcntl'))
def load(name,p):
    s=importlib.util.spec_from_file_location(name,p);m=importlib.util.module_from_spec(s);sys.modules[name]=m;s.loader.exec_module(m);return m
m=load('adapter',HERE/'paired-73-13-maintenance-adapter.py');contract=load('contract',HERE/'paired-73-13-maintenance-review.py');fixtures=load('old_fixtures',HERE.parent/'test-presence-private-managed-transition.py')
h=fixtures.h;NOW=1798761600
class MemoryStore:
    def __init__(self,old,voice):self.files={m.PRESENCE:m.canonical(old),m.VOICE:voice,'.messenger.enabled':b'text-v1\n'};self.fault=None;self.promoted=False
    def lock(self):pass
    def exists(self,k):return k in self.files
    def read(self,k):return self.files[k]
    def maybe(self,op,k):
        if self.fault==(op,k):raise OSError('synthetic interruption')
    def create(self,k,raw):self.maybe('create',k);assert k not in self.files;self.files[k]=raw
    def replace(self,k,expected,raw):self.maybe('replace',k);assert self.files[k]==expected;self.files[k]=raw
    def remove(self,k,expected):self.maybe('remove',k);assert self.files[k]==expected;del self.files[k]
    def verify_ready_for_drain(self,approval):return True
    def verify_promoted(self,r):return self.promoted
class ComposeTargetPinsTest(unittest.TestCase):
    def test_exact_native_and_rendered_target_source_only(self):
        pins=json.loads((HERE/'paired-73-13-old-controller-pins.json').read_bytes())
        self.assertEqual(m.sha((HERE/'paired-73-13-old-controller-pins.json').read_bytes()),m.CONTROLLER_SHA)
        topology=load('target_compose_topology',ROOT/'deploy/workspace-postgres-topology.py')
        old={k:(ROOT/k).read_bytes() for k in m.COMPOSE_NAMES};messenger=old['compose.messenger.yaml'];line=m.DISCUSSIONS_LINE
        # This test runs on both the independent old-adapter review checkout
        # and the later integrated target checkout; assert exact byte hashes.
        if line in messenger:old['compose.messenger.yaml']=messenger.replace(line,b'')
        anchor=b'      PHARA_MESSENGER_CHANNEL_INFO_ENABLED: ${PHARA_MESSENGER_CHANNEL_INFO_ENABLED:-false}\n'
        self.assertEqual(old['compose.messenger.yaml'].count(anchor),1)
        new={**old,'compose.messenger.yaml':old['compose.messenger.yaml'].replace(anchor,anchor+line)}
        old_render=dict(zip(m.COMPOSE_NAMES,topology.render(*old.values())));new_render=dict(zip(m.COMPOSE_NAMES,topology.render(*new.values())))
        for rendered,prior,target in ((False,old,new),(True,old_render,new_render)):
            self.assertEqual(m.target_compose_pair(pins,target),(rendered,{k:m.sha(v) for k,v in prior.items()},{k:m.sha(v) for k,v in target.items()}))
            with self.assertRaises(m.Refused):m.target_compose_pair(pins,prior)
            for k,raw in target.items():
                drift={**target,k:raw+b'\n# drift\n'}
                with self.assertRaises(m.Refused):m.target_compose_pair(pins,drift)
            for wrong in (line.replace(b':-false',b':-true'),line+line,b''):
                with self.assertRaises(m.Refused):m.target_compose_pair(pins,{**target,'compose.messenger.yaml':target['compose.messenger.yaml'].replace(line,wrong)})
        with self.assertRaises(m.Refused):m.target_compose_pair(pins,{**new,'compose.yaml':new_render['compose.yaml']})
class AdapterTest(unittest.TestCase):
    def setUp(self):
        old=fixtures.record();rawvoice=fixtures.voice(old);self.old=old;self.voice=m.strict(rawvoice);self.store=MemoryStore(old,rawvoice);self.j=m.CombinedJournal(self.store);self.manifest=contract.load_source(ROOT)
        plan={'oldRelease':old['release'],'oldImage':old['image'],'targetRelease':h(800),'targetImage':fixtures.image(900),'sourceSHA256':contract.SOURCE_SHA,'scopeSHA256':h(5),'incarnationSHA256':h(6),'immutableAnchorsSHA256':m.anchor_receipt(old['anchors'],old['network']),'privateConfigurationSHA256':h(8),'activeFlagsSHA256':h(9),'expiresAt':NOW+3600}
        self.approved={'plan':plan,'oldPresence':old,'oldVoice':self.voice,'oldMessengerEnabledSHA256':m.sha(b'text-v1\n'),'artifactSHA256':h(910),'targetSourceSHA256':m.sha(m.canonical(fixtures.target(old)['sources'])),'controllerSHA256':m.CONTROLLER_SHA,'stage':'/opt/phara/.release.fixture','ingressInterruption':True,'voiceInterruption':True}
    def begin(self):return self.j.begin(copy.deepcopy(self.approved),m.sha(m.canonical(self.approved)))
    def stopped(self):
        r=self.j.update(self.begin(),'hold-verified',holdIdentitySHA256=h(92));actual={'stopped':{k:self.old['anchors'][k]['id'] for k in m.WRITERS},'oldCatalogue':True,'barrier':True,'immutableAnchorsSHA256':self.approved['plan']['immutableAnchorsSHA256'],'at':NOW+10}
        return self.j.writers_stopped(r,actual)
    def receipts(self,which):
        out={};restored={};schema=contract.OLD if which=='old' else contract.TARGET
        for i,k in enumerate(contract.KINDS,1):
            at=NOW+(20 if which=='old' else 120)+i
            out[k]={'format':1,'service':k,'point':contract.datetime.fromtimestamp(at,contract.timezone.utc).strftime('%Y%m%dT%H%M%SZ')+'-%012x'%i,'schema':schema[k],'postgresMajor':17,'ciphertextSHA256':h(10+i),'authenticatedMarkerSHA256':h(20+i),'helperStackSHA256':self.manifest['backupStacks'][which][k],'scopeSHA256':h(5)}
            restored[k]={**out[k],'isolatedRestoreVerified':True,'restoreProjectSHA256':h(30+i),'verifiedAt':at+5}
        return out,restored
    def prepoint(self):
        r=self.stopped();s,t=self.receipts('old');approval=m.sha(m.canonical({'combinedApprovalSHA256':r['approvalSHA256'],'pairSHA256':m.sha(m.canonical(s)),'restoreSHA256':m.sha(m.canonical(t))}))
        return self.j.bind_prepoint(r,contract,self.manifest,s,t,NOW+60,approval,True,True)
    def migration(self):return self.j.migration_started(self.prepoint(),NOW+61,True,True)
    def postpoint(self):
        r=self.migration();r,_=self.j.claim_workspace(r,'/opt/phara/.release.fixture',self.manifest);r=self.j.workspace_verified(r,{'schema':{'workspace':73,'messenger':11},'exactCatalogue':True,'scopeVerified':True,'barrier':True});r,_=self.j.claim_messenger(r,'/opt/phara/.release.fixture',self.manifest)
        r=self.j.target_verified(r,{'schema':m.TARGET,'exactCatalogue':True,'scopeVerified':True,'barrier':True,'at':NOW+100});s,t=self.receipts('target');return self.j.bind_postpoint(r,contract,self.manifest,s,t,NOW+150,True,True)
    def conversion(self):
        r=self.j.update(self.postpoint(),'target-runtime-verified',renderReceiptSHA256=h(91),baselineObservation={'fixture':True},releaseStateSHA256=h(93),releaseStateReceipt={'fixture':True});target=fixtures.target(self.old);target['schema']=m.TARGET
        n=fixtures.transform(self.old,True,1500,target);voice=m.strict(fixtures.voice(n));voice['messenger']=h(1510);raw=m.canonical(voice);n['voiceSHA']=m.sha(raw)
        health={'schema':m.TARGET,'scope':n['scope'],'incarnation':n['incarnation'],'baselineMessenger':h(1510),'directMembers':True,'board':True,'channelInfo':True,'voice':True,'additionalDeliveryDisabled':True}
        return self.j.prepare_conversion(r,m.canonical(n),raw,n['sources'],fixtures.m,health),health
    def test_explicit_approval_and_common_marker_first(self):
        with self.assertRaises(m.Refused):self.j.begin(self.approved,h(99))
        self.assertNotIn(m.JOURNAL,self.store.files);self.store.fault=('create',m.PT)
        with self.assertRaises(OSError):self.begin()
        self.assertIn(m.JOURNAL,self.store.files);self.assertEqual(self.store.files[m.PRESENCE],m.canonical(self.old));self.assertIn(m.VOICE,self.store.files)
    def test_fixed_ingress_and_writer_commands_only(self):
        r=self.j.update(self.begin(),'hold-verified',holdIdentitySHA256=h(92));cmd=self.j.drain_commands(r,NOW)
        self.assertEqual([x[-1] for x in cmd],[self.old['anchors'][k]['id'] for k in ('caddy','messenger','livekit','app','platform')]);self.assertTrue(all(x[:3]==('/usr/bin/docker','container','stop') for x in cmd))
        with self.assertRaises(m.Refused):self.j.drain_commands(r,NOW+3601)
    def test_sticky_sql_start_and_each_dispatch_once(self):
        r=self.migration();self.assertTrue(m.strict(self.store.read(m.JOURNAL))['sqlStarted']);r,cmd=self.j.claim_workspace(r,'/opt/phara/.release.fixture',self.manifest)
        self.assertIn('PHARA_WORKSPACE_M073_APPROVAL='+self.manifest['steps'][0]['approval'],cmd['argv']);self.assertEqual(cmd['env']['PHARA_IMAGE'],'phara:'+self.approved['plan']['targetRelease'])
        with self.assertRaises(m.Refused):self.j.claim_workspace(r,'/opt/phara/.release.fixture',self.manifest)
        with self.assertRaises(m.Refused):self.j.workspace_verified(r,{'schema':m.TARGET,'exactCatalogue':True,'scopeVerified':True,'barrier':True})
        r=self.j.workspace_verified(r,{'schema':{'workspace':73,'messenger':11},'exactCatalogue':True,'scopeVerified':True,'barrier':True});r,cmd=self.j.claim_messenger(r,'/opt/phara/.release.fixture',self.manifest)
        self.assertEqual(cmd['argv'][-1],'messenger-migrate');self.assertIn('PHARA_MESSENGER_M013_APPROVAL='+self.manifest['steps'][2]['approval'],cmd['argv'])
        with self.assertRaises(m.Refused):self.j.claim_messenger(r,'/opt/phara/.release.fixture',self.manifest)
        self.assertEqual(self.j.failure(r)['phase'],'recovery-required');self.assertIn(m.JOURNAL,self.store.files)
    def test_target_conversion_requires_promotion_and_keeps_sticky_on_partial(self):
        r,health=self.conversion()
        with self.assertRaises(m.Refused):self.j.commit_conversion(r,health)
        self.store.promoted=True;self.store.fault=('replace',m.PRESENCE)
        with self.assertRaises(OSError):self.j.commit_conversion(r,health)
        self.assertEqual(m.strict(self.store.read(m.VOICE))['schema'],m.TARGET);self.assertEqual(m.strict(self.store.read(m.PRESENCE))['schema'],m.OLD)
        self.assertTrue(all(k in self.store.files for k in (m.JOURNAL,m.PT,m.VT)))
    def test_target_conversion_removes_common_last(self):
        r,health=self.conversion();self.store.promoted=True;self.store.fault=('remove',m.JOURNAL)
        with self.assertRaises(OSError):self.j.commit_conversion(r,health)
        self.assertEqual(m.strict(self.store.read(m.VOICE))['schema'],m.TARGET);self.assertEqual(m.strict(self.store.read(m.PRESENCE))['schema'],m.TARGET);self.assertIn(m.JOURNAL,self.store.files)
    def test_successful_fixture_conversion_and_wrong_target_health(self):
        r,health=self.conversion();self.store.promoted=True
        with self.assertRaises(m.Refused):self.j.commit_conversion(r,{**health,'schema':m.OLD})
        self.j.commit_conversion(r,health);self.assertFalse(any(k in self.store.files for k in (m.JOURNAL,m.PT,m.VT)));self.assertEqual(m.strict(self.store.read(m.VOICE))['schema'],m.TARGET)
if __name__=='__main__':unittest.main()
