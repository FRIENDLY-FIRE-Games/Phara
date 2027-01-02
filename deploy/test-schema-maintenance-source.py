import importlib.util,pathlib,sys,tempfile,unittest
from datetime import datetime,timezone
def load(name,file):
    spec=importlib.util.spec_from_file_location(name,pathlib.Path(__file__).with_name(file));m=importlib.util.module_from_spec(spec);sys.modules[name]=m;spec.loader.exec_module(m);return m
m=load('maintenance_source','schema-maintenance-source.py')
receipt=load('schema_receipt','schema-backup-receipt.py')
registry=load('schema_registry','schema-maintenance-registry.py')
class Source(unittest.TestCase):
    def test_unregistered_pair_refuses_before_files(self):
        with self.assertRaises(m.Refused):m.registry_entry(pathlib.Path('/not-read'),registry.REGISTERED_TRANSITIONS,{'workspace':69,'messenger':9},{'workspace':70,'messenger':9})
    def test_source_pins_and_fixed_approvals(self):
        with tempfile.TemporaryDirectory() as td:
            stage=pathlib.Path(td).resolve();guard=stage/'deploy/schema-guards';guard.mkdir(parents=True)
            def file(name,raw):
                (guard/name).write_bytes(raw);return ('deploy/schema-guards/'+name,m.sha(raw))
            sql,sqlsha=file('step.sql',b'SELECT 1;')
            cq,csha=file('catalog.query',b'SELECT 1;');aq,asha=file('acl.query',b'SELECT true;');bp,bsha=file('backup.json',b'{}')
            old={'workspace':69,'messenger':9};target={'workspace':70,'messenger':9}
            checks=[{'kind':k,'type':t,'role':'phara' if k=='workspace' else 'phara_messenger','queryPath':p,'querySHA256':h,'expected':e} for k in m.KINDS for t,p,h,e in [('catalog',cq,csha,'b'*64),('acl',aq,asha,'t')]]
            stack={k:'d'*64 for k in m.KINDS}
            entry={'oldSchema':old,'targetSchema':target,'steps':[{'kind':'workspace','version':70,'sqlPath':sql,'sqlSHA256':sqlsha,'catalogSHA256':'b'*64,'aclSHA256':asha,'backupCompatibilityPath':bp,'backupCompatibilitySHA256':bsha,'approvalSHA256':'e'*64}],'oldChecks':checks,'targetChecks':checks,'backupStacks':{'old':stack,'target':stack}}
            _,manifest,pins=m.registry_entry(stage,[entry],old,target)
            self.assertEqual(len(manifest),1);self.assertEqual(m.approvals('workspace',pins),('-e','PHARA_WORKSPACE_M070_APPROVAL='+'e'*64));self.assertEqual(m.approvals('messenger',pins),())
            (guard/'step.sql').write_bytes(b'SELECT 2;')
            with self.assertRaises(m.Refused):m.registry_entry(stage,[entry],old,target)
    def test_authenticated_marker_receipt_pair(self):
        captured=int(datetime(2026,12,30,tzinfo=timezone.utc).timestamp());window={'start':captured-10,'end':captured+10};now=captured+120
        old={'workspace':69,'messenger':9};stacks={k:'d'*64 for k in m.KINDS};status={};restored={}
        for i,k in enumerate(m.KINDS):
            r={'point':'20261230T000000Z-'+'a'*12,'schema':old[k],'postgresMajor':17,'sha256':'b'*64,'authTag':'c'*64}
            scope='11111111-1111-4111-8111-111111111111' if k=='messenger' else None
            if scope:r['serverScope']=scope
            s=receipt.receipt(k,r,stacks[k],scope)
            self.assertNotIn('authTag',s);self.assertNotIn('serverScope',s)
            status[k]=s;restored[k]=dict(s,isolatedRestoreVerified=True,restoreProjectSHA256=str(i+1)*64,verifiedAt=captured+60)
        self.assertEqual(len(m.verify_pair(status,restored,old,stacks,now,window)),2)
        restored['workspace']['ciphertextSHA256']='e'*64
        with self.assertRaises(m.Refused):m.verify_pair(status,restored,old,stacks,now,window)
    def test_quiet_pair_scope_and_intermediate_unregistered(self):
        captured=int(datetime(2026,12,30,tzinfo=timezone.utc).timestamp());window={'start':captured-10,'end':captured+10};now=captured+120
        old={'workspace':71,'messenger':9};target={'workspace':72,'messenger':10}
        with self.assertRaises(m.Refused):m.registry_entry(pathlib.Path('/not-read'),registry.REGISTERED_TRANSITIONS,old,{'workspace':72,'messenger':9})
        with self.assertRaises(m.Refused):m.registry_entry(pathlib.Path('/not-read'),registry.REGISTERED_TRANSITIONS,old,{'workspace':71,'messenger':10})
        for schema in (old,target):
            stacks={k:'d'*64 for k in m.KINDS};status={};restored={};scope='11111111-1111-4111-8111-111111111111'
            for i,k in enumerate(m.KINDS):
                r={'point':'20261230T000000Z-'+'a'*12,'schema':schema[k],'postgresMajor':17,'sha256':'b'*64,'authTag':'c'*64}
                if k=='messenger':r['serverScope']=scope
                status[k]=receipt.receipt(k,r,stacks[k],scope);restored[k]=dict(status[k],isolatedRestoreVerified=True,restoreProjectSHA256=str(i+1)*64,verifiedAt=captured+60)
            self.assertEqual(status['workspace']['scopeSHA256'],status['messenger']['scopeSHA256']);self.assertEqual(len(m.verify_pair(status,restored,schema,stacks,now,window)),2)
            status['workspace']['scopeSHA256']='e'*64;restored['workspace']['scopeSHA256']='e'*64
            with self.assertRaises(m.Refused):m.verify_pair(status,restored,schema,stacks,now,window)
    def test_m075_workspace_receipt_requires_same_scope_metadata(self):
        scope='11111111-2222-4333-8444-555555555555'
        record={'point':'20261230T000000Z-'+'a'*12,'schema':75,'postgresMajor':17,'sha256':'b'*64,'authTag':'c'*64}
        result=receipt.receipt('workspace',record,'d'*64,scope)
        old=receipt.receipt('workspace',dict(record,schema=74),'d'*64,scope)
        self.assertEqual(result['schema'],75)
        self.assertEqual(result['scopeSHA256'],old['scopeSHA256'])
        self.assertNotIn('serverScope',result);self.assertNotIn('authTag',result)
        for missing in (None,'','00000000-0000-0000-0000-000000000000'):
            with self.assertRaises(receipt.Refused):
                receipt.receipt('workspace',record,'d'*64,missing)
    def test_exact_pending_normal_manifest_is_structural_only(self):
        import json
        root=pathlib.Path(__file__).resolve().parents[1]
        draft=json.loads((root/registry.PENDING_QUIET_REVIEW).read_bytes());self.assertIs(draft['registered'],False)
        entry=draft['entry'];old=entry['oldSchema'];target=entry['targetSchema']
        active,active_manifest,active_pins=m.registry_entry(root,registry.REGISTERED_TRANSITIONS,old,target)
        _,manifest,pins=m.registry_entry(root,[entry],old,target)
        self.assertEqual([(x['kind'],x['version']) for x in manifest],[('workspace',72),('messenger',10)])
        self.assertEqual(m.approvals('workspace',pins),('-e','PHARA_WORKSPACE_M072_APPROVAL=31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02'))
        self.assertEqual(m.approvals('messenger',pins),('-e','PHARA_MESSENGER_M010_APPROVAL=548dd9d324a8488550ebe447ea35180020fbc6faf33693fe03f89af3040cefec'))
        compatibility=json.loads((root/entry['steps'][0]['backupCompatibilityPath']).read_bytes());self.assertIs(compatibility['normalMeasurement'],None)
        runner=load('pending_runner','schema-maintenance-runner.py')
        with self.assertRaises(runner.Refused):runner.helper_compatibility(root,m,entry)
        self.assertEqual(active_pins,pins)
        self.assertEqual([(x['kind'],x['version']) for x in active_manifest],[('workspace',72),('messenger',10)])
        self.assertEqual(active['oldChecks'],entry['oldChecks']);self.assertEqual(active['targetChecks'],entry['targetChecks']);self.assertEqual(active['backupStacks'],entry['backupStacks'])
        old_helpers,target_helpers=runner.helper_compatibility(root,m,active)
        self.assertEqual(target_helpers,compatibility['targetHelpers']);self.assertEqual(old_helpers,compatibility['oldHelpers'])
        proof=json.loads((root/active['steps'][0]['backupCompatibilityPath']).read_bytes())['measurement']
        self.assertEqual(proof['runID'],52878211695);self.assertEqual(proof['targetRevision'],'1166313574d166c87dcfd5b6cab57faf6e0643a7c87018cf31e26337f3ae9ca4')
    def test_m011_pending_record_remains_unapproved_and_actual_registry_exact(self):
        import json
        root=pathlib.Path(__file__).resolve().parents[1]
        draft=json.loads((root/'deploy/schema-guards/m072-m011-pending-registry.json').read_bytes())
        self.assertIs(draft['registered'],False);old,target=draft['entry']['oldSchema'],draft['entry']['targetSchema']
        self.assertEqual(old,{'workspace':72,'messenger':10});self.assertEqual(target,{'workspace':72,'messenger':11})
        pending_entry,pending_manifest,pending_pins=m.registry_entry(root,[draft['entry']],old,target)
        runner=load('m011_pending_runner','schema-maintenance-runner.py')
        compat=json.loads((root/pending_entry['steps'][0]['backupCompatibilityPath']).read_bytes());self.assertIsNone(compat['normalMeasurement'])
        with self.assertRaises(runner.Refused):runner.helper_compatibility(root,m,pending_entry)
        for wrong in ({'workspace':73,'messenger':11},{'workspace':72,'messenger':12},{'workspace':71,'messenger':11}):
            with self.assertRaises(m.Refused):m.registry_entry(root,registry.REGISTERED_TRANSITIONS,old,wrong)
        entry,manifest,pins=m.registry_entry(root,registry.REGISTERED_TRANSITIONS,old,target)
        self.assertEqual([(x['kind'],x['version']) for x in manifest],[('messenger',11)])
        self.assertEqual(m.approvals('workspace',pins),());self.assertEqual(m.approvals('messenger',pins),('-e','PHARA_MESSENGER_M011_APPROVAL=7ec3c13c692eea579dc85d47ed715b7b79893502ced8cbfde7efe5c1ee640882'))
        self.assertEqual(pending_pins,pins);self.assertEqual(entry['oldChecks'],pending_entry['oldChecks']);self.assertEqual(entry['targetChecks'],pending_entry['targetChecks']);self.assertEqual(entry['backupStacks'],pending_entry['backupStacks'])
        self.assertEqual(len(pending_manifest),1);self.assertNotEqual(manifest,pending_manifest)
        old_helpers,target_helpers=runner.helper_compatibility(root,m,entry)
        self.assertEqual(old_helpers,compat['oldHelpers']);self.assertEqual(target_helpers,compat['targetHelpers'])
        self.assertEqual(old_helpers['workspace-local-backup.py'],target_helpers['workspace-local-backup.py']);self.assertEqual(old_helpers['backup.py'],target_helpers['backup.py']);self.assertNotEqual(old_helpers['messenger-backup.py'],target_helpers['messenger-backup.py'])
        active=json.loads((root/entry['steps'][0]['backupCompatibilityPath']).read_bytes());proof=active['measurement']
        self.assertEqual(proof['runID'],52910661964);self.assertEqual(proof['mode'],'normal-registered-pair');self.assertEqual(proof['oldRevision'],'7590302cc26770e7afec7b3cf4a7cb053252e1d763f169596bdd08306d582de1');self.assertEqual(proof['targetRevision'],'06f0801d5d063ae9807ee1144d7ae901e0e20dd84f08f61141fb7a7ba71f1538');self.assertEqual(proof['measuredTargetHelpers'],target_helpers)
        self.assertEqual(m.sha(m.canonical(manifest)),'2b24e29cb9c7e8a9b2bc52fd3fc7d8b51ee7c4946cffc277fff460d102cb565d')
if __name__=='__main__':unittest.main()
