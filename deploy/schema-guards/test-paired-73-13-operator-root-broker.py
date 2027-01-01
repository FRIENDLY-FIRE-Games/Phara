import importlib.util,pathlib,threading,unittest
spec=importlib.util.spec_from_file_location('broker',pathlib.Path(__file__).with_name('paired-73-13-operator-root-broker.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
P='a'*64;K='b'*64
class Fake:
 def __init__(self):self.actions=[];self.fail=False
 def preflight(self):self.actions.append('preflight');return K
 def prepare_stores(self):self.actions.append('prepare_stores');return True
 def keys(self):self.actions.append('keys');return K
 def apply(self):self.actions.append('apply');return P
 def readback(self):
  if self.fail:raise ValueError('never-return-secret')
  self.actions.append('readback');return P
 def delete_exact(self,p):assert p==P;self.actions.append('delete')
 def absent_exact(self,p):return p==P
class Test(unittest.TestCase):
 def setUp(self):a,b=m.channel();self.fake=Fake();self.worker=threading.Thread(target=m.serve,args=(a,self.fake));self.worker.start();self.c=m.Client(b)
 def tearDown(self):self.c.close();self.worker.join(2);self.assertFalse(self.worker.is_alive())
 def test_exact_methods_and_key_witness(self):self.assertEqual(self.c.preflight(),K);self.assertTrue(self.c.prepare_stores());self.assertEqual(m.KeyWitness(self.c).readback(),K);self.assertEqual(self.c.apply(),P);self.assertEqual(self.c.readback(),P);self.c.delete_exact(P);self.assertTrue(self.c.absent_exact(P));self.assertEqual(self.fake.actions,['preflight','prepare_stores','keys','apply','readback','delete'])
 def test_root_failure_sticky_and_redacted(self):self.fake.fail=True;self.assertRaisesRegex(m.Refused,'broker-root-refused',self.c.readback);self.assertRaisesRegex(m.Refused,'broker-sticky',self.c.apply);self.assertEqual(self.fake.actions,[])
 def test_unknown_operation_rejected(self):self.assertRaisesRegex(m.Refused,'broker-root-refused',self.c._call,'run');self.assertEqual(self.fake.actions,[])
if __name__=='__main__':unittest.main()
