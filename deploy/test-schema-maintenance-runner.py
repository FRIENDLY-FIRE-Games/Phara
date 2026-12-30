import importlib.util,json,pathlib,shutil,sys,tempfile,unittest
from unittest.mock import patch
spec=importlib.util.spec_from_file_location('schema_runner',pathlib.Path(__file__).with_name('schema-maintenance-runner.py'))
m=importlib.util.module_from_spec(spec);sys.modules[spec.name]=m;spec.loader.exec_module(m)

class Runner(unittest.TestCase):
    def test_unregistered_transition_no_docker_no_marker(self):
        with tempfile.TemporaryDirectory() as td:
            root=pathlib.Path(td).resolve();private=root/'.schema-maintenance';private.mkdir();stage=root/'.release.fixture';(stage/'deploy').mkdir(parents=True)
            for name in ('schema-maintenance-source.py','schema-maintenance-registry.py','release-schema-gate.py','release-schema-transition-review.py'):
                shutil.copyfile(pathlib.Path(__file__).with_name(name),stage/'deploy'/name)
            target='a'*64;record={'targetRelease':target,'targetSchema':{'workspace':71,'messenger':9},'oldSchema':{'workspace':68,'messenger':9}}
            raw=m.canonical(record);p=private/'approved-plan.json';p.write_bytes(raw);p.chmod(0o400)
            with patch.object(m,'ROOT',root),patch.object(m,'PRIVATE',private),patch.object(m,'MARKER',root/'.schema-maintenance.transition'),patch.object(m,'docker',side_effect=AssertionError('unexpected Docker')),patch.object(m,'run',side_effect=AssertionError('unexpected command')):
                with self.assertRaises(ValueError):m.execute(stage,target,'b'*64,m.sha(raw))
            self.assertFalse((root/'.schema-maintenance.transition').exists())
    def test_exact_readonly_ledger_verifier_and_writer_barrier(self):
        calls=[]
        def q(kind,raw,*args):calls.append((kind,raw.decode()));return 't'
        with patch.object(m,'db_query',side_effect=q):
            m.verify_ledger({'workspace':72,'messenger':10});m.writer_barrier()
        self.assertIn('generate_series(1,72)',calls[0][1]);self.assertIn('generate_series(1,10)',calls[1][1])
        self.assertEqual([x[0] for x in calls[2:]],['workspace','messenger'])
        self.assertTrue(all('pg_stat_activity' in x[1] and "backend_type='client backend'" in x[1] for x in calls[2:]))
    def test_workspace_owner_precondition_readonly_and_denies_elevated(self):
        with patch.object(m,'db_query',return_value='f') as q:
            with self.assertRaisesRegex(ValueError,'workspace-owner-role-normalization-required'):m.verify_workspace_role()
            kind,raw=q.call_args.args;self.assertEqual(kind,'workspace');sql=raw.decode()
            for flag in ('rolsuper','rolcreatedb','rolcreaterole','rolreplication','rolbypassrls'):self.assertIn('NOT r.'+flag,sql)
            self.assertIn('pg_auth_members',sql);self.assertIn('a.rolcanlogin AND a.rolsuper',sql);self.assertNotIn('ALTER ROLE',sql)
        with patch.object(m,'db_query',return_value='t'):m.verify_workspace_role()
    def test_first_sql_barrier_and_no_old_start(self):
        text=pathlib.Path(__file__).with_name('schema-maintenance-runner.py').read_text()
        execute=text.split('def execute(',1)[1].split('def commit_target_text(',1)[0]
        target=text.split('def commit_target_text(',1)[1].split('def recover_target(',1)[0]
        self.assertLess(execute.index("phase='migration-started',sqlStarted=True"),execute.index("compose(stage,target,'run','--rm'"))
        self.assertLess(target.index("verify_ledger(plan['targetSchema'])"),target.index("compose(stage,target,'up','-d'"))
        self.assertNotIn("compose(stage,old,'up'",execute)
        self.assertNotIn("m.recreate(old",execute+target)
    def test_workspace_wrapper_only_after_verified_target_retains_exact_old(self):
        with tempfile.TemporaryDirectory() as td:
            root=pathlib.Path(td).resolve();private=root/'.schema-maintenance';private.mkdir();stage=root/'.release.fixture';(root/'deploy').mkdir();(stage/'deploy').mkdir(parents=True)
            common={'backup.py':b'common','messenger-backup.py':b'storage','workspace-local-backup.py':b'old-wrapper'};target=dict(common,**{'workspace-local-backup.py':b'new-wrapper'})
            installed={'backup.py':'workspace-backup-common.py','messenger-backup.py':'workspace-backup-storage.py','workspace-local-backup.py':'workspace-local-backup.py'}
            for n,b in common.items():(root/'deploy'/installed[n]).write_bytes(b);(stage/'deploy'/n).write_bytes(target[n])
            for n in installed.values():(root/'deploy'/n).chmod(0o644)
            oldh={n:m.sha(b) for n,b in common.items()};newh={n:m.sha(b) for n,b in target.items()};r={'sqlStarted':True,'targetVerified':False,'targetTextCommitted':False,'plan':{'targetSchema':{'workspace':71,'messenger':9}}};entry={'targetChecks':[]}
            with patch.object(m,'ROOT',root),patch.object(m,'PRIVATE',private),patch.object(m,'helper_compatibility',return_value=(oldh,newh)),patch.object(m,'verify_workspace_role'),patch.object(m,'verify_ledger'),patch.object(m,'verify_checks'):
                with self.assertRaises(ValueError):m.install_workspace_helper(stage,r,None,entry)
                self.assertEqual((root/'deploy'/installed['workspace-local-backup.py']).read_bytes(),b'old-wrapper')
                r['targetVerified']=True;m.install_workspace_helper(stage,r,None,entry);m.install_workspace_helper(stage,r,None,entry)
                self.assertEqual((root/'deploy'/installed['workspace-local-backup.py']).read_bytes(),b'new-wrapper')
                retained=private/('retained-workspace-helper-'+oldh['workspace-local-backup.py']+'.py');self.assertEqual(retained.read_bytes(),b'old-wrapper');self.assertEqual(retained.stat().st_mode&0o777,0o400)
                self.assertEqual((root/'deploy'/installed['backup.py']).read_bytes(),b'common')
if __name__=='__main__':unittest.main()
