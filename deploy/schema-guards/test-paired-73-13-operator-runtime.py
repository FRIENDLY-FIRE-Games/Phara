import importlib.util,pathlib,unittest
spec=importlib.util.spec_from_file_location('runtime',pathlib.Path(__file__).with_name('paired-73-13-operator-runtime.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
P='a'*64;KEY='b'*64;IMAGE='sha256:'+'c'*64
class Witness:
 def __init__(self,val):self.val=val
 def readback(self):return self.val
class Journal:
 def __init__(self,r):self.r=r
 def exact(self,r):assert self.r==r
class Pre:
 def __init__(self):self.host=self;self.v=self;self.runner=self;self.calls=[];self.running=False
 def view(self,k,i,e):return self.running if e=='.State.Running' else 'phara:'+'d'*64
 def docker(self,*args,**kw):self.calls.append((args,kw))
 def ids(self,k):return 'new-'+k
 def check_id(self,*_):pass
 def anchor(self,i,k):return {'id':i,'image':IMAGE,'ports':{}}
class Render:
 def prefix(self,stage,active):return ['/usr/bin/docker','compose','--file',stage+'/compose.yaml']
class Test(unittest.TestCase):
 def setUp(self):self.r={'phase':'compose-promoted','sqlStarted':True,'targetVerified':True,'holdIdentitySHA256':P,'privateKeysSHA256':KEY,'approved':{'stage':'/opt/phara/.release.fixture','plan':{'targetRelease':'d'*64,'targetImage':IMAGE},'oldPresence':{'anchors':{'caddy':{'id':'old-caddy'},'app':{'id':'old-app'}}}}};self.p=Pre();self.h=Witness(P);self.k=Witness(KEY);self.render=Render();self.runtime=m.Runtime(self.p,Journal(self.r),None,self.render,None,self.h,self.k)
 def test_exact_up_env_and_fixed_service(self):
  prefix=self.render.prefix(self.r['approved']['stage'],False);self.runtime.fixed_up(self.r,False,'app',prefix);args,kw=self.p.calls[0];self.assertEqual(args[-10:],('up','-d','--wait','--wait-timeout','90','--no-deps','--force-recreate','--no-build','--pull','never','app')[-10:]);self.assertEqual(kw['env'][m.DISCUSSIONS],'false');self.assertEqual(kw['env']['PHARA_MESSENGER_CHANNEL_INFO_ENABLED'],'true');self.assertRaises(m.Refused,self.runtime.fixed_up,self.r,True,'app',prefix);self.assertRaises(m.Refused,self.runtime.fixed_up,self.r,False,'caddy',prefix);self.assertRaises(m.Refused,self.runtime.fixed_up,self.r,False,'app',prefix+['--profile','foreign'])
 def test_hold_key_or_gateway_drift_refuses_before_dispatch(self):
  prefix=self.render.prefix(self.r['approved']['stage'],False);self.h.val='f'*64;self.assertRaises(m.Refused,self.runtime.fixed_up,self.r,False,'app',prefix);self.h.val=P;self.k.val='f'*64;self.assertRaises(m.Refused,self.runtime.fixed_up,self.r,False,'app',prefix);self.k.val=KEY;self.p.running=True;self.assertRaises(m.Refused,self.runtime.fixed_up,self.r,False,'app',prefix);self.assertEqual(self.p.calls,[])
if __name__=='__main__':unittest.main()
