import importlib.util,pathlib,unittest
spec=importlib.util.spec_from_file_location('helpers',pathlib.Path(__file__).with_name('paired-73-13-operator-helper-promotion.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
class IO:
 def __init__(self):self.old={n:('old:'+m.STAGE_NAMES[n]).encode() for n in m.FILES};self.new={n:('new:'+m.STAGE_NAMES[n]).encode() for n in m.FILES};self.saved=[];self.fail=False
 def current(self,n):return self.old[n]
 def source(self,n):return self.new[n]
 def retain(self,n,raw):self.saved.append((n,raw))
 def replace(self,n,old,new):assert self.old[n]==old and len(self.saved)==len(m.FILES);self.old[n]=old if self.fail else new
class Pre:
 def __init__(self,io):self.io=io;self.host=self;self.manifest={'backupStacks':{'old':m.stacks(io.old),'target':m.stacks(io.new)}}
 def lock(self):pass
 def stopped_evidence(self,*_):return {'barrier':True,'exactCatalogue':True}
 def verify_backup_helpers(self,w):return m.stacks(self.io.old)
class Journal:
 def __init__(self,r):self.r=r;self.phases=[]
 def exact(self,r):assert self.r==r
 def update(self,r,p,**fields):self.exact(r);self.r={**r,'phase':p,**fields};self.phases.append(p);return self.r
class Test(unittest.TestCase):
 def setUp(self):self.io=IO();self.pre=Pre(self.io);self.r={'phase':'target-schema-verified','sqlStarted':True,'targetVerified':True,'prepoint':{'pairSHA256':'p','restoreSHA256':'r'},'postpoint':None,'approvalSHA256':'a','approved':{'plan':{'targetRelease':'t'},'artifactSHA256':'i'}};self.j=Journal(self.r);self.pin=m.sha(m.canonical({'combinedApprovalSHA256':'a','targetRelease':'t','artifactSHA256':'i','oldStacks':self.pre.manifest['backupStacks']['old'],'targetStacks':self.pre.manifest['backupStacks']['target'],'prepointSHA256':'p','preRestoreSHA256':'r'}))
 def test_exact_promotion(self):self.assertEqual(m.promote(self.j,self.r,self.pre,self.io,self.pin)['phase'],'target-schema-verified');self.assertEqual(self.j.phases,['target-helpers-promoting','target-schema-verified']);self.assertEqual(self.io.old,self.io.new);self.assertEqual(len(self.io.saved),5);self.assertEqual(m.STAGE_NAMES['workspace-backup-storage.py'],'messenger-backup.py')
 def test_source_drift_or_partial_sticky(self):self.io.new['workspace-backup-storage.py']=b'foreign';self.assertRaises(m.Refused,m.promote,self.j,self.r,self.pre,self.io,self.pin);self.assertEqual(self.io.saved,[]);self.io.new['workspace-backup-storage.py']=b'new:messenger-backup.py';self.io.fail=True;self.assertRaises(m.Refused,m.promote,self.j,self.r,self.pre,self.io,self.pin);self.assertEqual(self.j.r['phase'],'target-helpers-promoting')
if __name__=='__main__':unittest.main()
