import importlib.util,pathlib,sys,tempfile,unittest
from unittest.mock import patch
spec=importlib.util.spec_from_file_location('paired_fixture',pathlib.Path(__file__).with_name('schema-paired-transition-local-review.py'))
m=importlib.util.module_from_spec(spec);sys.modules[spec.name]=m;spec.loader.exec_module(m)

class Plan(unittest.TestCase):
    def fixture(self):
        old={'workspace':69,'messenger':9};target={'workspace':71,'messenger':9}
        file={'path':'docs/fixture.sql','sha256':'a'*64}
        checks=[dict(file,kind=k,type=t,role='phara' if k=='workspace' else 'phara_messenger',expected=None if t=='catalog' else 't') for k in m.KINDS for t in ('catalog','acl')]
        return {'oldRevision':'b'*64,'oldSchema':old,'targetSchema':target,'steps':[dict(file,kind='workspace',version=n,approvalSHA256=None) for n in (70,71)],
          'oldChecks':checks,'targetChecks':checks,'restoreChecks':[dict(file,kind=k,type='invariant',role='phara' if k=='workspace' else 'phara_messenger',expected='t') for k in m.KINDS],
          'oldSeed':[dict(file,kind=k) for k in m.KINDS],'targetSeed':[dict(file,kind=k) for k in m.KINDS],
          'targetVolatile':m.OLD_EXCLUDE,'oldHelpers':{k:file for k in ('backup.py','messenger-backup.py','workspace-local-backup.py')},
          'targetHelpers':{k:file for k in ('backup.py','messenger-backup.py','workspace-local-backup.py')},'registered':False}
    def test_exact_manifest_before_docker(self):
        with tempfile.TemporaryDirectory() as td:
            root=pathlib.Path(td)/'.worktrees'/'new';old=root.parent/'old';root.mkdir(parents=True);old.mkdir()
            path='deploy/load/schema-paired-transition.review.json';p=root/path;p.parent.mkdir(parents=True)
            def fake_git(r,*args):
                if args==('rev-parse','HEAD'):return 'b'*64 if r==old else 'c'*64
                if args[0]=='status':return ''
                return 'd'*40
            with patch.object(m,'git',side_effect=fake_git),patch.object(m,'source',return_value=b'fixture'),patch.object(m,'invoke',side_effect=AssertionError('unexpected command')):
                r=self.fixture();p.write_bytes(m.canonical(r))
                self.assertEqual(m.validate(root,old,'c'*64,path)['targetSchema'],{'workspace':71,'messenger':9})
                r['steps'][1]['version']=72;p.write_bytes(m.canonical(r))
                with self.assertRaises(m.Refused):m.validate(root,old,'c'*64,path)
                r=self.fixture();r['steps'][0]['approvalSHA256']='e'*64;p.write_bytes(m.canonical(r))
                with self.assertRaises(m.Refused):m.validate(root,old,'c'*64,path)
    def test_registered_mode_exact_pins_no_measurement_or_exclusion_widening(self):
        import copy,json
        path=pathlib.Path(__file__).with_name('schema-paired-transition.review.json')
        registered=json.loads(path.read_bytes());m.registered_contract(registered)
        for mutate in (lambda r:r.update(registered=False),lambda r:r.update(pinQueries={}),lambda r:r['steps'][0].update(approvalSHA256=None),lambda r:r['targetVolatile']['workspace'].append('phara_board_objects'),lambda r:r['targetHelpers']['workspace-local-backup.py'].update(path='deploy/workspace-m071-review-backup.py'),lambda r:r['targetChecks'][0].update(expected=None)):
            bad=copy.deepcopy(registered);mutate(bad)
            with self.assertRaises(m.Refused):m.registered_contract(bad)
    def test_root_cannot_select_uncommitted_manifest(self):
        with tempfile.TemporaryDirectory() as td:
            root=pathlib.Path(td)/'.worktrees'/'new';old=root.parent/'old';root.mkdir(parents=True);old.mkdir()
            with patch.object(m,'git',return_value='c'*64),patch.object(m,'invoke',side_effect=AssertionError('unexpected command')):
                with self.assertRaises(m.Refused):m.validate(root,old,'c'*64,'../outside.json')
if __name__=='__main__':unittest.main()
