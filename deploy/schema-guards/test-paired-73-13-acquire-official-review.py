import copy,importlib.util,pathlib,stat,tempfile,unittest,zipfile
HERE=pathlib.Path(__file__).parent
spec=importlib.util.spec_from_file_location('acquire',HERE/'paired-73-13-acquire-official-review.py');m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
SHA='a'*64;RUN=100;REPOID=200;ATTEMPT=1;ART=300;DIG='b'*64
class Tests(unittest.TestCase):
 def test_exact_run_job_and_artifact(self):
  r=dict(id=RUN,run_attempt=ATTEMPT,path=m.WORKFLOW,head_sha=SHA,head_branch='main',event='push',status='completed',conclusion='success',repository={'id':REPOID},head_repository={'id':REPOID});m.exact_record(r,SHA,RUN,REPOID,ATTEMPT)
  for wrong in ('head_sha','head_branch','status','conclusion','run_attempt'):
   v=copy.deepcopy(r);v[wrong]='wrong';self.assertRaises(m.Refused,m.exact_record,v,SHA,RUN,REPOID,ATTEMPT)
  jobs={'total_count':3,'jobs':[dict(name=n,run_id=RUN,head_sha=SHA,status='completed',conclusion=c) for n,c in [('build','success'),('deploy','skipped'),('cleanup-deployment-artifact','skipped')]]};m.jobs_ok(jobs,RUN,SHA)
  jobs['jobs'][1]['conclusion']='success';self.assertRaises(m.Refused,m.jobs_ok,jobs,RUN,SHA)
  a=dict(id=ART,name='phara-deploy-1',expired=False,size_in_bytes=10,digest='sha256:'+DIG,workflow_run=dict(id=RUN,repository_id=REPOID,head_repository_id=REPOID,head_branch='main',head_sha=SHA));self.assertEqual(m.artifact_ok(a,ART,'phara-deploy-1',RUN,REPOID,SHA,100),DIG)
  for key,val in [('expired',True),('digest','bad'),('name','other'),('size_in_bytes',101),('id',ART+1)]:
   x=dict(a,**{key:val});self.assertRaises(m.Refused,m.artifact_ok,x,ART,'phara-deploy-1',RUN,REPOID,SHA,100)
 def test_no_summary_requires_both_exact_independent_zip_pins(self):
  x='c'*64;y='d'*64
  self.assertEqual(m.receipt_anchor(None,x,y,x,y),'authenticated-zip-pair-and-independent-rederive')
  self.assertEqual(m.receipt_anchor(SHA,None,None,x,y),'summary-sha')
  for args in [(None,None,None,x,y),(None,x,None,x,y),(None,None,y,x,y),(None,DIG,y,x,y),(None,x,DIG,x,y),(SHA,x,DIG,x,y)]:self.assertRaises(m.Refused,m.receipt_anchor,*args)
 def test_receipt_string_ids_and_exact_origin(self):
  val=dict(format=2,sourceSha=SHA,artifact={'run':str(RUN),'buildAttempt':str(ATTEMPT),'id':str(ART),'sha256':DIG},images={k:{'archiveSha256':SHA} for k in ('app','backup')});m.receipt_metadata(val,SHA,RUN,ATTEMPT,ART,DIG)
  val['artifact']['id']=ART;self.assertRaises(m.Refused,m.receipt_metadata,val,SHA,RUN,ATTEMPT,ART,DIG)
 def test_strict_zip_no_traversal_symlink_extra_or_expansion(self):
  with tempfile.TemporaryDirectory() as td:
   p=pathlib.Path(td);z=p/'a.zip';out=p/'out';out.mkdir()
   with zipfile.ZipFile(z,'w') as f:f.writestr('phara-image.tar.gz',b'a');f.writestr('phara-backup-image.tar.gz',b'b')
   m.extract(z,m.FILES,out,4);self.assertEqual((out/'phara-image.tar.gz').read_bytes(),b'a')
   for i,(name,mode,data,limit) in enumerate([('../evil',0o100644,b'a',4),('phara-image.tar.gz',stat.S_IFLNK|0o777,b'a',4),('phara-image.tar.gz',0o100644,b'a'*5,4)]):
    z=p/f'x{i}.zip';out=p/f'o{i}';out.mkdir();item=zipfile.ZipInfo(name);item.create_system=3;item.external_attr=mode<<16
    with zipfile.ZipFile(z,'w') as f:f.writestr(item,data);f.writestr('phara-backup-image.tar.gz',b'b')
    self.assertRaises(m.Refused,m.extract,z,m.FILES,out,limit)
 def test_literal_source_hold(self):
  # Exact production worktree source using the product blob, not actual run.
  raw=b"jobs:\n  build:\n    if: github.repository == 'FRIENDLY-FIRE-Games/Phara' && github.ref == 'refs/heads/main'\n      retention-days: 3\n      maintenance-receipt-upload\n      retention-days: 3\n  deploy:\n    if: ${{ false }}\n  cleanup-deployment-artifact:\n    if: ${{ false }}\n";m.workflow_hold(raw)
  self.assertRaises(m.Refused,m.workflow_hold,raw.replace(b'${{ false }}',b'${{ vars.FLAG }}'))
 def test_explicit_project_release_boundary(self):
  p=pathlib.PureWindowsPath('D:/Phara');self.assertEqual(m.local_quarantine_parent(p,True),p/'.release');self.assertEqual(m.local_quarantine_parent(p,False),p/'.maintenance-artifact-quarantine');self.assertRaises(m.Refused,m.local_quarantine_parent,pathlib.PureWindowsPath('D:/'),True);self.assertRaises(m.Refused,m.local_quarantine_parent,pathlib.PureWindowsPath('C:/Phara'),True);self.assertRaises(m.Refused,m.local_quarantine_parent,p/'.worktrees'/'other',True)
if __name__=='__main__':unittest.main()
