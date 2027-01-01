import importlib.util,pathlib,sys,threading,unittest
HERE=pathlib.Path(__file__).parent
def load(name,file):
 s=importlib.util.spec_from_file_location(name,HERE/file);m=importlib.util.module_from_spec(s);sys.modules[name]=m;s.loader.exec_module(m);return m
p=load('state74','paired-74-13-streamlined-state-review.py');b=load('broker74','paired-74-13-streamlined-root-broker-review.py');A='a'*64;B='b'*64;C='c'*64;D='d'*64;NOW=1000
class Coordinator:
 def __init__(self,a,h):self.a=a;self.h=h;self.calls=[]
 def preflight(self):self.calls.append('preflight');return A
 def keys(self):self.calls.append('keys');return B
 def prepare_approved_resources(self,a,h):self.calls.append('prepare_resources');assert a==self.a and h==self.h;return {'authorizationSHA256':h,'swapReceiptSHA256':D,'receiptCopySHA256':A,'capacityProjectionSHA256':C}
 def prepare_stores(self):self.calls.append('prepare_stores');return True
 def apply(self):self.calls.append('apply');return D
 def readback(self):return D
 def observe_recovery_hold(self,h,c,i):self.calls.append('observe');return {'authorizationSHA256':h,'combinedApprovalSHA256':c,'identitySHA256':i,'state':'exact-held' if i else 'confirmed-absent-before-hold','nativeObservationSHA256':C}
 def restore_resources_after_verified_health(self,h,r):self.calls.append('restore');return True
class Review(unittest.TestCase):
 def fixture(self):
  q={'plan':{'oldRelease':A,'targetRelease':B,'scopeSHA256':C,'incarnationSHA256':D,'immutableAnchorsSHA256':A,'privateConfigurationSHA256':B,'activeFlagsSHA256':C,'expiresAt':NOW+3600},'oldPresence':{'schema':p.OLD},'oldVoice':{'schema':p.OLD},'oldMessengerEnabledSHA256':A,'artifactSHA256':B,'targetSourceSHA256':C,'controllerSHA256':D,'stage':'/opt/phara/.release.reviewfixture','ingressInterruption':True,'voiceInterruption':True};images={w:{k:{'tag':'phara-backup:'+v,'image':'sha256:'+v} for k in ('workspace','messenger')} for w,v in [('old',A),('target',B)]};obs={'rootPreflightSHA256':A,'privateKeysSHA256':B,'backupImages':images,'capacityProjectionSHA256':C,'renderReceiptSHA256':D,'transportAdapterSHA256':A,'swapPlan':{'mode':'none'}};a=p.make_authorization(q,obs,NOW,1800);h=p.digest(a);c=Coordinator(a,h);return a,h,c,b.RootSession(p,c,a,h,NOW+1)
 def socket(self,s):
  root,child=b.channel();thread=threading.Thread(target=b.serve_review,args=(root,s),daemon=True);thread.start();return child,thread
 def request(self,stream,seq,h,op,args={}):b.write(stream,{'seq':seq,'authorizationSHA256':h,'op':op,'args':args});return b.read(stream)
 def test_actual_private_socket_scoped_sequence(self):
  a,h,c,s=self.fixture();child,thread=self.socket(s)
  with child,child.makefile('rwb',buffering=0) as stream:
   for seq,op in enumerate(('preflight','keys','prepare_resources','prepare_stores','apply','readback'),1):self.assertTrue(self.request(stream,seq,h,op)['ok'])
   v=self.request(stream,7,h,'observe_recovery_hold',{'identity':D});self.assertTrue(v['ok']);self.assertEqual(v['result']['authorizationSHA256'],h);self.assertEqual(v['result']['combinedApprovalSHA256'],a['preparedSHA256'])
   self.assertTrue(self.request(stream,8,h,'finish')['ok'])
  thread.join(2);self.assertFalse(thread.is_alive());self.assertEqual(c.calls,['preflight','keys','prepare_resources','prepare_stores','apply','observe'])
 def test_wrong_digest_arbitrary_operation_duplicate_refuse_sticky(self):
  for op,args,digest in [('prepare_resources',{},D),('exec',{'argv':['sh']},None),('apply',{},None)]:
   a,h,c,s=self.fixture();child,thread=self.socket(s)
   with child,child.makefile('rwb',buffering=0) as stream:self.assertFalse(self.request(stream,1,digest or h,op,args)['ok'])
   thread.join(2);self.assertFalse(thread.is_alive());self.assertEqual(c.calls,[])
  a,h,c,s=self.fixture();child,thread=self.socket(s)
  with child,child.makefile('rwb',buffering=0) as stream:self.assertTrue(self.request(stream,1,h,'prepare_resources')['ok']);self.assertFalse(self.request(stream,2,h,'prepare_resources')['ok'])
  thread.join(2);self.assertEqual(c.calls,['prepare_resources']);self.assertRaises(b.Refused,b.serve_production)
 def test_typed_client_exact_scope_and_fixed_timeout(self):
  a,h,c,s=self.fixture();child,thread=self.socket(s);client=b.Client(child,a,h);self.assertEqual(child.gettimeout(),45);self.assertEqual(client.preflight(),A);self.assertEqual(b.KeyWitness(client).readback(),B);self.assertEqual(client.prepare_approved_resources(a,h)['authorizationSHA256'],h);self.assertTrue(client.prepare_stores());self.assertEqual(client.apply(),D);self.assertEqual(client.readback(),D);self.assertRaises(b.Refused,client.observe_recovery_hold,h,D,D);self.assertEqual(client.observe_recovery_hold(h,a['preparedSHA256'],D)['identitySHA256'],D);self.assertTrue(client.restore_resources_after_verified_health(h,{'status':'target-ready-markers-cleared','schema':b.TARGET}));client.close();thread.join(2);self.assertFalse(thread.is_alive());self.assertIn('restore',c.calls)
 def test_client_no_retry_after_root_refusal(self):
  a,h,c,s=self.fixture();child,thread=self.socket(s);client=b.Client(child,a,h);self.assertRaises(b.Refused,client.apply);self.assertTrue(client.failed);self.assertRaises(b.Refused,client.preflight);client.close();thread.join(2);self.assertEqual(c.calls,[])
if __name__=='__main__':unittest.main()
