import importlib.util,pathlib,unittest,socket
spec=importlib.util.spec_from_file_location('launch',pathlib.Path(__file__).with_name('paired-73-13-operator-launch.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
class Test(unittest.TestCase):
 def test_exact_prepared(self):
  p={'plan':{},'oldPresence':{'schema':{'workspace':72,'messenger':11}},'oldVoice':{'schema':{'workspace':72,'messenger':11}},'oldMessengerEnabledSHA256':'a','artifactSHA256':'b','targetSourceSHA256':'c','controllerSHA256':'d','stage':'/opt/phara/.release.fixture','ingressInterruption':True,'voiceInterruption':True};self.assertEqual(m.verify_prepared(p),m.sha(m.canonical(p)));self.assertRaises(m.Refused,m.verify_prepared,{**p,'stage':'/tmp/other'});self.assertRaises(m.Refused,m.verify_prepared,{**p,'voiceInterruption':False});self.assertRaises(m.Refused,m.verify_prepared,{**p,'oldVoice':{'schema':{'workspace':73,'messenger':13}}})
 def test_canonical_private_frame(self):
  a,b=socket.socketpair()
  with a,b,a.makefile('rwb',buffering=0) as x,b.makefile('rwb',buffering=0) as y:
   m.write(x,{'prepared':'fixture'});self.assertEqual(m.read(y),{'prepared':'fixture'});x.write(b'{"a":1,"a":2}\n');self.assertRaises(m.Refused,m.read,y)
if __name__=='__main__':unittest.main()
