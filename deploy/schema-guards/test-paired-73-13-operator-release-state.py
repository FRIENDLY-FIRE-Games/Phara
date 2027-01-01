import importlib.util,pathlib,unittest
spec=importlib.util.spec_from_file_location('release_state',pathlib.Path(__file__).with_name('paired-73-13-operator-release-state.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
OLD='a'*64;TARGET='b'*64
class IO:
 def __init__(self):self.current_files={'.env':b'PHARA_IMAGE=phara:'+OLD.encode()+b'\n# untouched\nPHARA_MESSENGER_BACKUP_IMAGE=phara-backup:'+OLD.encode()+b'\nOTHER="synthetic"\n','.messenger.release':('phara:'+OLD+'\n').encode()};self.saved={};self.fail=False
 def current(self,k):return self.current_files[k]
 def retain(self,k,v):self.saved[k]=v
 def replace(self,k,old,new):assert self.current_files[k]==old and len(self.saved)==2;self.current_files[k]=old if self.fail else new
class Pre:
 def __init__(self):self.host=self;self.v=self;self.release=None
 def lock(self):pass
 def stored_release(self,r):self.release=r
class Journal:
 def __init__(self,r):self.r=r;self.phases=[]
 def exact(self,r):assert self.r==r
 def update(self,r,p,**fields):self.exact(r);self.r={**r,'phase':p,**fields};self.phases.append(p);return self.r
class Test(unittest.TestCase):
 def setUp(self):self.io=IO();self.pre=Pre();self.r={'phase':'target-runtime-verified','sqlStarted':True,'targetVerified':True,'prepoint':{'x':1},'postpoint':{'x':2},'baselineObservation':{'id':'synthetic'},'approved':{'plan':{'oldRelease':OLD,'targetRelease':TARGET}}};self.j=Journal(self.r)
 def test_exact_two_tags_preserve_other_bytes(self):
  old=self.io.current('.env');actual=m.next_env(old,OLD,TARGET);self.assertEqual(actual,old.replace(OLD.encode(),TARGET.encode()));self.assertRaises(m.Refused,m.next_env,old+b'PHARA_IMAGE=phara:'+OLD.encode()+b'\n',OLD,TARGET);self.assertRaises(m.Refused,m.next_env,old.replace(b'PHARA_IMAGE=',b'export PHARA_IMAGE='),OLD,TARGET)
 def test_sticky_promotion(self):
  r=m.promote(self.j,self.r,self.pre,self.io);self.assertEqual(self.j.phases,['release-state-promoting','target-runtime-verified']);self.assertEqual(self.pre.release,TARGET);self.assertEqual(self.io.current('.messenger.release'),('phara:'+TARGET+'\n').encode());self.assertEqual(r['releaseStateSHA256'],m.sha(m.canonical(r['releaseStateReceipt'])))
 def test_partial_remains_sticky(self):self.io.fail=True;self.assertRaises(m.Refused,m.promote,self.j,self.r,self.pre,self.io);self.assertEqual(self.j.r['phase'],'release-state-promoting');self.assertEqual(len(self.io.saved),2);self.assertRaises(m.Refused,m.promote,self.j,self.j.r,self.pre,self.io)
if __name__=='__main__':unittest.main()
