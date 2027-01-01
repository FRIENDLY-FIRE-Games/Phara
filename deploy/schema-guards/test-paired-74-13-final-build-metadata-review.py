import importlib.util,pathlib,unittest,copy
spec=importlib.util.spec_from_file_location('build',pathlib.Path(__file__).with_name('paired-74-13-final-build-metadata-review.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);A='a'*64;B='b'*64;C='c'*64;D='d'*64;E='e'*64
class Review(unittest.TestCase):
 def inputs(self):
  p={'candidateSHA256':A,'treeSHA256':B,'predecessorMainSHA256':C,'workflowHoldSHA256':D,'baselineFixtureSHA256':m.BASELINE};o={'repo':m.REPO,'mainSHA256':E,'treeSHA256':B,'parents':[C,A],'workflowHoldSHA256':D,'buildRun':100,'buildAttempt':1,'buildJobs':{'build':'success','deploy':'skipped','cleanup-deployment-artifact':'skipped'}};g={'headSHA256':A,'runId':90,'attempt':1,'contexts':{k:'success' for k in m.CONTEXTS},'evidenceSHA256':B};r={'format':2,'sourceSha':E,'artifact':{'run':'100','buildAttempt':'1','id':'101','sha256':A},'images':{k:{'identity':{'id':'sha256:'+C,'revision':E},'manifest':None,'archiveSha256':B} for k in ('app','backup')}};raw=m.canon(r)+b'\n';a={'status':'local-only-verified-no-production','targetProductCommit':E,'targetProductTree':B,'targetReceiptSHA256':m.sha(raw),'receiptAnchor':'authenticated-zip-pair-and-independent-rederive','artifact':r['artifact'],'receiptArtifact':{'id':102,'sha256':D},'images':{k:{'configID':'sha256:'+C,'archiveSHA256':B,'actualInstalledID':None,'manifest':None} for k in ('app','backup')}};return [p,o,g,a,raw,'1.0.15602',{'stream':'server','version':'1.0.15601','provenance':'reviewed-legacy-seed'}]
 def test_valid_built_scope_not_live(self):
  x=m.build_review(*self.inputs());self.assertEqual(x['tag'],'server-v1.0.15602');self.assertEqual(x['proposedDatabaseSchema'],m.SCHEMA);self.assertIsNone(x['actualInstalledImages']);self.assertFalse(x['productionAdmission']);self.assertFalse(x['rootCapabilityVerified']);self.assertFalse(x['publishAllowedByThisPurePlan']);self.assertRaises(m.Refused,m.production_admission,x)
 def test_wrong_gate_build_artifact_and_stream(self):
  for i,key,val in ((1,'treeSHA256',A),(1,'parents',[A,C]),(1,'buildJobs',{'build':'success','deploy':'success','cleanup-deployment-artifact':'skipped'}),(2,'contexts',{'checks':'success'}),(3,'targetReceiptSHA256',A),(6,'stream','android')):
   x=self.inputs();x[i][key]=val;self.assertRaises(m.Refused,m.build_review,*x)
  x=self.inputs();x[3]['images']['app']['actualInstalledID']='sha256:'+C;self.assertRaises(m.Refused,m.build_review,*x)
  x=self.inputs();x[2]['contexts']['workspace-restore-acl']='skipped';self.assertRaises(m.Refused,m.build_review,*x)
  x=self.inputs();x[2]['contexts']['publish']='skipped';self.assertFalse(m.build_review(*x)['productionAdmission'])
  x=self.inputs();x[2]['contexts']['new-extra-guard']='failure';self.assertRaises(m.Refused,m.build_review,*x)
if __name__=='__main__':unittest.main()
