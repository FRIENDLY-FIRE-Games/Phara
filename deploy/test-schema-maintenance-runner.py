import hashlib,importlib.util,json,pathlib,shutil,sys,tempfile,unittest
from unittest.mock import Mock,patch
spec=importlib.util.spec_from_file_location('schema_runner',pathlib.Path(__file__).with_name('schema-maintenance-runner.py'))
m=importlib.util.module_from_spec(spec);sys.modules[spec.name]=m;spec.loader.exec_module(m)

class Runner(unittest.TestCase):
    def test_channel_info_remains_off_through_numbered_maintenance(self):
        with tempfile.TemporaryDirectory() as td:
            root=pathlib.Path(td).resolve();p=root/'.messenger.env'
            with patch.object(m,'ROOT',root):
                for raw in (b'PHARA_PLATFORM_SCOPE=fixture\n',b'PHARA_MESSENGER_CHANNEL_INFO_ENABLED=false\n'):
                    p.write_bytes(raw);p.chmod(0o600);m.require_channel_info_config_off()
                for raw in (b'PHARA_MESSENGER_CHANNEL_INFO_ENABLED=true\n',b'PHARA_MESSENGER_CHANNEL_INFO_ENABLED=\n',b'PHARA_MESSENGER_CHANNEL_INFO_ENABLED=false\nPHARA_MESSENGER_CHANNEL_INFO_ENABLED=false\n'):
                    p.write_bytes(raw);p.chmod(0o600)
                    with self.assertRaisesRegex(ValueError,'channel-info-maintenance-off'):m.require_channel_info_config_off()
                with patch.object(m,'docker',return_value=b'') as docker:
                    for raw in (b'',b'\n',b'PHARA_MESSENGER_CHANNEL_INFO_ENABLED=false\n\n'):
                        docker.return_value=raw;m.require_channel_info_runtime_off('a'*64)
                    for raw in (b'PHARA_MESSENGER_CHANNEL_INFO_ENABLED=true\n',b'PHARA_MESSENGER_CHANNEL_INFO_ENABLED=false \n',b'PHARA_MESSENGER_CHANNEL_INFO_ENABLED=false\nPHARA_MESSENGER_CHANNEL_INFO_ENABLED=false\n'):
                        docker.return_value=raw
                        with self.assertRaisesRegex(ValueError,'channel-info-runtime-off'):m.require_channel_info_runtime_off('a'*64)
                    docker.reset_mock();m.compose(root,'b'*64,'config','--quiet');self.assertEqual(docker.call_args.kwargs['env']['PHARA_MESSENGER_CHANNEL_INFO_ENABLED'],'false')
        text=pathlib.Path(__file__).with_name('schema-maintenance-runner.py').read_text()
        main=text.split('def main():',1)[1];self.assertLess(main.index('require_channel_info_config_off()'),main.index('if sys.argv[1]'))
        self.assertIn('require_channel_info_runtime_off(messenger)',text)
        self.assertIn('require_channel_info_runtime_off(baseline)',text)

    def test_unregistered_transition_no_docker_no_marker(self):
        with tempfile.TemporaryDirectory() as td:
            root=pathlib.Path(td).resolve();private=root/'.schema-maintenance';private.mkdir();stage=root/'.release.fixture';(stage/'deploy').mkdir(parents=True)
            for name in ('schema-maintenance-source.py','schema-maintenance-registry.py','release-schema-transition-review.py'):
                shutil.copyfile(pathlib.Path(__file__).with_name(name),stage/'deploy'/name)
            historical=pathlib.Path(__file__).with_name('schema-guards')/'historical-72-11-release-schema-gate.py'
            self.assertEqual(hashlib.sha256(historical.read_bytes()).hexdigest(),'fa1533a609c2879c54697082a7dd7ba307093be86a69a134b73367b0a8e8e2c8')
            shutil.copyfile(historical,stage/'deploy/release-schema-gate.py')
            # Preserve the historical M072/M010 source registration test on its historical staged target.
            gate=stage/'deploy/release-schema-gate.py';gate.write_text(gate.read_text().replace("CURRENT={'workspace':72,'messenger':11}","CURRENT={'workspace':72,'messenger':10}"))
            target='a'*64;record={'targetRelease':target,'targetSchema':{'workspace':72,'messenger':10},'oldSchema':{'workspace':71,'messenger':10}}
            raw=m.canonical(record);p=private/'approved-plan.json';p.write_bytes(raw);p.chmod(0o400)
            with patch.object(m,'ROOT',root),patch.object(m,'PRIVATE',private),patch.object(m,'MARKER',root/'.schema-maintenance.transition'),patch.object(m,'docker',side_effect=AssertionError('unexpected Docker')),patch.object(m,'run',side_effect=AssertionError('unexpected command')):
                with self.assertRaises(ValueError):m.execute(stage,target,'b'*64,m.sha(raw))
                # Exact newly registered transition still refuses an incomplete
                # staged release before any Docker operation or marker write.
                record['oldSchema']={'workspace':71,'messenger':9};raw=m.canonical(record);p.chmod(0o600);p.write_bytes(raw);p.chmod(0o400)
                with self.assertRaises(OSError):m.execute(stage,target,'b'*64,m.sha(raw))
            self.assertFalse((root/'.schema-maintenance.transition').exists())
    def test_m011_registered_incomplete_stage_refuses_before_docker_and_marker(self):
        with tempfile.TemporaryDirectory() as td:
            root=pathlib.Path(td).resolve();private=root/'.schema-maintenance';private.mkdir();stage=root/'.release.fixture';(stage/'deploy').mkdir(parents=True)
            for name in ('schema-maintenance-source.py','schema-maintenance-registry.py','release-schema-transition-review.py'):
                shutil.copyfile(pathlib.Path(__file__).with_name(name),stage/'deploy'/name)
            historical=pathlib.Path(__file__).with_name('schema-guards')/'historical-72-11-release-schema-gate.py'
            self.assertEqual(hashlib.sha256(historical.read_bytes()).hexdigest(),'fa1533a609c2879c54697082a7dd7ba307093be86a69a134b73367b0a8e8e2c8')
            shutil.copyfile(historical,stage/'deploy/release-schema-gate.py')
            target='a'*64;record={'targetRelease':target,'targetSchema':{'workspace':72,'messenger':11},'oldSchema':{'workspace':72,'messenger':10}}
            raw=m.canonical(record);p=private/'approved-plan.json';p.write_bytes(raw);p.chmod(0o400)
            with patch.object(m,'ROOT',root),patch.object(m,'PRIVATE',private),patch.object(m,'MARKER',root/'.schema-maintenance.transition'),patch.object(m,'docker',side_effect=AssertionError('unexpected Docker')),patch.object(m,'run',side_effect=AssertionError('unexpected command')):
                # Actual registered M011 still requires exact source and proof files before Docker.
                with self.assertRaises(OSError):m.execute(stage,target,'b'*64,m.sha(raw))
            self.assertFalse((root/'.schema-maintenance.transition').exists())
    def test_workspace_topology_selects_exact_container_and_keeps_logical_anchor(self):
        stage=pathlib.Path('/opt/phara/.release.fixture');current='a'*64
        topology=Mock();record={'newContainer':current};topology.record.return_value=record
        topology.prepare.return_value='workspace-postgres';topology.verify.return_value='workspace-postgres'
        executor=Mock();executor.WORKSPACE_SERVICE='postgres'
        executor.actual_service.side_effect=lambda service: executor.WORKSPACE_SERVICE if service=='postgres' else service
        with patch.object(m,'WORKSPACE_SERVICE','postgres'),patch.object(m,'WORKSPACE_CONTAINER',None),patch.object(m,'WORKSPACE_TOPOLOGY',None),patch.object(m,'WORKSPACE_RECORD',None),patch.object(m,'stage_module',return_value=topology),patch.object(m,'cid',return_value=current) as cid,patch.object(m,'docker',return_value=b't\n') as docker:
            m.select_workspace(stage,render=True);m.bind_workspace(executor);m.recheck_workspace()
            self.assertEqual(m.WORKSPACE_SERVICE,'workspace-postgres');self.assertEqual(m.WORKSPACE_CONTAINER,current)
            self.assertEqual(executor.actual_service('postgres'),'workspace-postgres')
            topology.prepare.assert_called_once_with(m.ROOT,stage)
            self.assertEqual(topology.invoke('container','ls'),'t\n')
            docker.assert_called_once_with('container','ls',timeout=15);docker.reset_mock()
            self.assertEqual(m.db_query('workspace',b'SELECT 1;'),'t')
            args=docker.call_args.args;self.assertIn(current,args);self.assertIn('phara',args);self.assertIn('PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=10000',args)
            self.assertTrue(all(call.args==('workspace-postgres',) for call in cid.call_args_list))
            docker.reset_mock();cid.return_value='b'*64
            with self.assertRaisesRegex(ValueError,'workspace-topology-container'):m.db_query('workspace',b'SELECT 1;')
            docker.assert_not_called()
            with self.assertRaisesRegex(ValueError,'workspace-topology-drift'):m.recheck_workspace()
            cid.return_value=current;topology.record.return_value={'newContainer':'c'*64}
            with self.assertRaisesRegex(ValueError,'workspace-topology-drift'):m.recheck_workspace()

    def test_workspace_topology_legacy_and_marker_refusal(self):
        stage=pathlib.Path('/opt/phara/.release.fixture');current='a'*64
        topology=Mock();topology.record.return_value=None;topology.prepare.return_value='postgres';topology.verify.return_value='postgres'
        with patch.object(m,'WORKSPACE_SERVICE','postgres'),patch.object(m,'WORKSPACE_CONTAINER',None),patch.object(m,'WORKSPACE_TOPOLOGY',None),patch.object(m,'WORKSPACE_RECORD',None),patch.object(m,'stage_module',return_value=topology),patch.object(m,'cid',return_value=current) as cid,patch.object(m,'docker',return_value=b't'):
            m.select_workspace(stage);m.recheck_workspace();self.assertEqual(m.db_query('workspace',b'SELECT 1;'),'t')
            topology.prepare.assert_called_once_with(m.ROOT,None)
            self.assertTrue(all(call.args==('postgres',) for call in cid.call_args_list))
            topology.prepare.return_value='workspace-postgres'
            with self.assertRaisesRegex(ValueError,'workspace-topology-selection'):m.select_workspace(stage)
            topology.record.return_value={'newContainer':'b'*64}
            with self.assertRaisesRegex(ValueError,'workspace-topology-container'):m.select_workspace(stage)
            topology.prepare.side_effect=ValueError('transition marker')
            with self.assertRaisesRegex(ValueError,'transition marker'):m.select_workspace(stage)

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
            oldh={n:m.sha(b) for n,b in common.items()};newh={n:m.sha(b) for n,b in target.items()};r={'sqlStarted':True,'targetVerified':False,'targetTextCommitted':False,'plan':{'targetSchema':{'workspace':71,'messenger':9}}};entry={'oldSchema':{'workspace':69,'messenger':9},'targetSchema':{'workspace':71,'messenger':9},'targetChecks':[]}
            with patch.object(m,'ROOT',root),patch.object(m,'PRIVATE',private),patch.object(m,'helper_compatibility',return_value=(oldh,newh)),patch.object(m,'verify_workspace_role'),patch.object(m,'verify_ledger'),patch.object(m,'verify_checks'):
                with self.assertRaises(ValueError):m.install_workspace_helper(stage,r,None,entry)
                self.assertEqual((root/'deploy'/installed['workspace-local-backup.py']).read_bytes(),b'old-wrapper')
                r['targetVerified']=True;m.install_workspace_helper(stage,r,None,entry);m.install_workspace_helper(stage,r,None,entry)
                self.assertEqual((root/'deploy'/installed['workspace-local-backup.py']).read_bytes(),b'new-wrapper')
                retained=private/('retained-workspace-helper-'+oldh['workspace-local-backup.py']+'.py');self.assertEqual(retained.read_bytes(),b'old-wrapper');self.assertEqual(retained.stat().st_mode&0o777,0o400)
                self.assertEqual((root/'deploy'/installed['backup.py']).read_bytes(),b'common')
    def test_quiet_dual_helper_install_retains_old_and_resumes_exact_target_only(self):
        with tempfile.TemporaryDirectory() as td:
            root=pathlib.Path(td).resolve();private=root/'.schema-maintenance';private.mkdir();stage=root/'.release.fixture';(root/'deploy').mkdir();(stage/'deploy').mkdir(parents=True)
            old={'backup.py':b'common','messenger-backup.py':b'old-storage','workspace-local-backup.py':b'old-wrapper'};target={'backup.py':b'common','messenger-backup.py':b'new-storage','workspace-local-backup.py':b'new-wrapper'}
            paths={'workspace-backup-common.py':'backup.py','messenger-backup-common.py':'backup.py','workspace-backup-storage.py':'messenger-backup.py','messenger-backup.py':'messenger-backup.py','workspace-local-backup.py':'workspace-local-backup.py'}
            for path,name in paths.items():p=root/'deploy'/path;p.write_bytes(old[name]);p.chmod(0o644)
            for name,b in target.items():(stage/'deploy'/name).write_bytes(b)
            oldh={n:m.sha(b) for n,b in old.items()};newh={n:m.sha(b) for n,b in target.items()}
            r={'sqlStarted':True,'targetVerified':False,'targetTextCommitted':False,'plan':{'targetSchema':{'workspace':72,'messenger':10}}};entry={'oldSchema':{'workspace':71,'messenger':9},'targetSchema':{'workspace':72,'messenger':10},'targetChecks':[]}
            with patch.object(m,'ROOT',root),patch.object(m,'PRIVATE',private),patch.object(m,'helper_compatibility',return_value=(oldh,newh)),patch.object(m,'verify_workspace_role'),patch.object(m,'verify_ledger'),patch.object(m,'verify_checks'):
                with self.assertRaises(ValueError):m.install_workspace_helper(stage,r,None,entry)
                self.assertEqual((root/'deploy/messenger-backup.py').read_bytes(),old['messenger-backup.py'])
                r['targetVerified']=True;m.install_workspace_helper(stage,r,None,entry);m.install_workspace_helper(stage,r,None,entry)
                for path,name in paths.items():self.assertEqual((root/'deploy'/path).read_bytes(),target[name])
                for path in ('workspace-local-backup.py','workspace-backup-storage.py','messenger-backup.py'):
                    name=paths[path];retained=private/('retained-quiet-'+path+'-'+oldh[name]);self.assertEqual(retained.read_bytes(),old[name]);self.assertEqual(retained.stat().st_mode&0o777,0o400)
                (root/'deploy/messenger-backup.py').write_bytes(b'unknown')
                with self.assertRaises(ValueError):m.install_workspace_helper(stage,r,None,entry)
    def test_m011_helper_install_only_two_messenger_copies_after_target_verified(self):
        with tempfile.TemporaryDirectory() as td:
            root=pathlib.Path(td).resolve();private=root/'.schema-maintenance';private.mkdir();stage=root/'.release.fixture';(root/'deploy').mkdir();(stage/'deploy').mkdir(parents=True)
            old={'backup.py':b'common','messenger-backup.py':b'old-storage','workspace-local-backup.py':b'unchanged-wrapper'};target=dict(old,**{'messenger-backup.py':b'new-storage'})
            paths={'workspace-backup-common.py':'backup.py','messenger-backup-common.py':'backup.py','workspace-backup-storage.py':'messenger-backup.py','messenger-backup.py':'messenger-backup.py','workspace-local-backup.py':'workspace-local-backup.py'}
            for path,name in paths.items():p=root/'deploy'/path;p.write_bytes(old[name]);p.chmod(0o644)
            for name,b in target.items():(stage/'deploy'/name).write_bytes(b)
            oldh={n:m.sha(b) for n,b in old.items()};newh={n:m.sha(b) for n,b in target.items()};entry={'oldSchema':{'workspace':72,'messenger':10},'targetSchema':{'workspace':72,'messenger':11},'targetChecks':[]};r={'sqlStarted':True,'targetVerified':False,'targetTextCommitted':False,'plan':{'targetSchema':entry['targetSchema']}}
            with patch.object(m,'ROOT',root),patch.object(m,'PRIVATE',private),patch.object(m,'helper_compatibility',return_value=(oldh,newh)),patch.object(m,'verify_workspace_role'),patch.object(m,'verify_ledger'),patch.object(m,'verify_checks'):
                with self.assertRaises(ValueError):m.install_workspace_helper(stage,r,None,entry)
                self.assertEqual((root/'deploy/messenger-backup.py').read_bytes(),old['messenger-backup.py'])
                r['targetVerified']=True;m.install_workspace_helper(stage,r,None,entry);m.install_workspace_helper(stage,r,None,entry)
                for path,name in paths.items():self.assertEqual((root/'deploy'/path).read_bytes(),target[name])
                retained=sorted(p.name for p in private.iterdir());self.assertEqual(len(retained),2)
                for path in ('workspace-backup-storage.py','messenger-backup.py'):
                    p=private/('retained-quiet-'+path+'-'+oldh['messenger-backup.py']);self.assertEqual(p.read_bytes(),old['messenger-backup.py']);self.assertEqual(p.stat().st_mode&0o777,0o400)
                (root/'deploy/workspace-local-backup.py').write_bytes(b'wrong-wrapper')
                with self.assertRaises(ValueError):m.install_workspace_helper(stage,r,None,entry)
if __name__=='__main__':unittest.main()
