import importlib.util,pathlib,unittest
spec=importlib.util.spec_from_file_location('compose_promotion',pathlib.Path(__file__).with_name('paired-73-13-operator-compose-promotion.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
class IO:
 def __init__(self):self.old={'compose.yaml':b'base','compose.messenger.yaml':b'old'};self.new={'compose.yaml':b'base','compose.messenger.yaml':b'old\nOFF'};self.saved=[];self.fail=False
 def current(self,n):return self.old[n]
 def source(self,n):return self.new[n]
 def retain(self,raw):self.saved.append(raw)
 def replace(self,old,new):assert self.old[m.NAME]==old and self.saved==[old];self.old[m.NAME]=new if not self.fail else old
class Journal:
 def __init__(self,r):self.r=r;self.phases=[]
 def exact(self,r):assert self.r==r
 def update(self,r,p,**fields):self.exact(r);self.r={**r,'phase':p,**fields};self.phases.append(p);return self.r
class Pre:
 def __init__(self,io):self.io=io;self.host=self;self.stage='stage';self.promotion=self;self.promotion_candidate={};self.old_compose_pins={k:m.sha(v) for k,v in io.old.items()};self.target_compose_pins={k:m.sha(v) for k,v in io.new.items()}
 def lock(self):pass
 def sources(self,base):return {k:m.sha(v) for k,v in (self.io.new if base=='stage' else self.io.old).items()}
 def projected_sources(self,s,c):return s
class Render:
 def __init__(self,io):self.io=io;self.fail=False
 def target(self,r,prior):assert self.io.old[m.NAME]==b'old';return {'dispatchAllowed':self.fail,'receipt':prior}
class Test(unittest.TestCase):
 def setUp(self):self.io=IO();self.pre=Pre(self.io);self.render=Render(self.io);self.record={'phase':'controller-promoted','sqlStarted':True,'targetVerified':True,'prepoint':{'x':1},'postpoint':{'x':2},'approved':{'targetSourceSHA256':m.sha(m.canonical(self.pre.target_compose_pins))}};self.j=Journal(self.record)
 def run_promotion(self):return m.promote(self.j,self.j.r,self.pre,self.render,{'receipt':'old and target exact'},self.io)
 def test_exact_promotion(self):r,_=self.run_promotion();self.assertEqual(self.j.phases,['compose-promoting','compose-promoted']);self.assertEqual(self.io.saved,[b'old']);self.assertEqual(self.io.old,self.io.new)
 def test_render_or_source_drift_refuses_before_write(self):self.render.fail=True;self.assertRaises(m.Refused,self.run_promotion);self.assertEqual(self.io.saved,[]);self.render.fail=False;self.io.new[m.NAME]=b'foreign';self.assertRaises(m.Refused,self.run_promotion);self.assertEqual(self.io.saved,[])
 def test_partial_promotion_sticky(self):self.io.fail=True;self.assertRaises(m.Refused,self.run_promotion);self.assertEqual(self.j.r['phase'],'compose-promoting');self.assertEqual(self.io.saved,[b'old']);self.assertRaises(m.Refused,self.run_promotion)
if __name__=='__main__':unittest.main()
