#!/usr/bin/env python3
"""Actual isolated Linux owner0700/0600 durable receipt and machine binding
fixture with synthetic authenticated helper outputs. No /opt/phara, no Docker,
no migrations, no live data. Existing actual PG/age proofs remain separate.
"""
import importlib.util,os,pathlib,stat,sys,tempfile
from unittest.mock import patch
HERE=pathlib.Path(__file__).resolve().parent
s=importlib.util.spec_from_file_location('streamlined_fixture',HERE/'test-paired-73-13-streamlined-driver-review.py');m=importlib.util.module_from_spec(s);sys.modules[s.name]=m;s.loader.exec_module(m)
def need(ok,r):
 if not ok:raise RuntimeError(r)
def main():
 need(sys.platform=='linux' and os.geteuid()>0 and sys.flags.isolated and os.environ.get('PHARA_STREAMLINED_DURABLE_SYNTHETIC')=='1' and not pathlib.Path('/opt/phara').exists(),'fixture-only-local-nonroot');old=pathlib.Path.cwd()
 with tempfile.TemporaryDirectory(prefix='phara-streamlined-receipt-fixture-',dir='/tmp') as td:
  root=pathlib.Path(td).resolve();need(root.parent==pathlib.Path('/tmp'),'fixture-temp');instances=[]
  def factory(p,j,r):store=m.receipts.DurableReceipts(p,j,r);instances.append(store);return store
  e=m.Fixture(factory);approval=e.authorization()['preparedSHA256'];path=root/'.schema-maintenance'/('paired-'+approval)/'verified-receipts'
  for p in (root/'.schema-maintenance',path.parent,path):p.mkdir(mode=0o700)
  os.chdir(root)
  try:
   with patch.object(m.receipts,'ROOT',root):
    out=e.run();need(out['status']=='target-ready-markers-cleared' and len(instances)==1,'fixture-completed');store=instances[0];oldr=store.read('old.json');target=store.read('target.json');state=e.d.machine.s;need(state.oldPairSHA256==oldr['pairSHA256'] and state.oldRestoreSHA256==oldr['restoreSHA256'] and state.targetPairSHA256==target['pairSHA256'] and state.targetRestoreSHA256==target['restoreSHA256'] and oldr['pairSHA256']!=target['pairSHA256'],'fixture-exact-machine-durable-digest');need({x.name for x in path.iterdir()}=={'old.json','target.json'},'fixture-only-receipt-files')
    for p in path.iterdir():st=p.lstat();need(st.st_uid==os.geteuid() and st.st_nlink==1 and stat.S_IMODE(st.st_mode)==0o600 and p.read_bytes().endswith(b'\n'),'fixture-exact-receipt-metadata')
    try:store.write('old.json',oldr);raise RuntimeError('fixture-overwrite-not-refused')
    except FileExistsError:pass
  finally:os.chdir(old)
 print('PASS actual isolated owner0600 durable old+target receipt fsync/readback, exact machine digest binding, no overwrite, single approval orchestration')
if __name__=='__main__':
 try:main()
 except Exception as e:sys.exit('FIXTURE_REFUSED '+type(e).__name__)
