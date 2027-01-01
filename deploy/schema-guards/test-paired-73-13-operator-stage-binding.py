import importlib.util,pathlib,unittest,copy
spec=importlib.util.spec_from_file_location('stage_binding',pathlib.Path(__file__).with_name('paired-73-13-operator-stage-binding.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
H='a'*64;I='sha256:'+'b'*64;J='sha256:'+'c'*64
class Test(unittest.TestCase):
 def setUp(self):
  self.old=b'REVIEWED_ACCEPTANCE_SHA256=None\n';self.other=b'fixture';self.othername='deploy/schema-guards/paired-73-13-operator-fixture.py';self.receipt={'format':2,'sourceSha':H,'artifact':{'fixture':1},'images':{k:{'archiveSha256':H,'identity':{'id':I,'revision':H},'manifest':{'digest':J}} for k in ('app','backup')}};self.raw=m.canonical(self.receipt)+b'\n';self.v={'format':1,'driverSourceCommit':H,'driverSourceTree':H,'driverFiles':{n:m.sha(self.old if n==m.BINDING else self.other) for n in m.REQUIRED},'targetProductCommit':H,'targetProductTree':H,'targetReceiptSHA256':m.sha(self.raw),'artifact':self.receipt['artifact'],'images':{k:{'archiveSHA256':H,'configID':I,'actualInstalledID':J} for k in ('app','backup')},'evidence':{k:{'source':H,'run':1,'resultSHA256':H,**({'tree':H} if k=='productGate' else {})} for k in ('productGate','pairedMedia','nativeHold','operatorRestore','combinedDriver')}}
 def reader(self,v):
  binding=self.old.replace(m.CLOSED,b"REVIEWED_ACCEPTANCE_SHA256='"+m.sha(m.canonical(v)).encode()+b"'");return lambda n:binding if n==m.BINDING else self.other
 def test_non_circular_exact_binding(self):self.assertEqual(m.verify_acceptance(self.v,self.old,self.reader(self.v),self.raw)['acceptanceSHA256'],m.sha(m.canonical(self.v)))
 def test_source_product_receipt_and_path_drift(self):
  self.assertRaises(m.Refused,m.verify_acceptance,self.v,self.old,lambda n:self.old,self.raw);self.assertRaises(m.Refused,m.verify_acceptance,self.v,self.old,self.reader(self.v),self.raw+b' ')
  for field in ('targetProductCommit','targetReceiptSHA256'):
   v=copy.deepcopy(self.v);v[field]='d'*64;self.assertRaises(m.Refused,m.verify_acceptance,v,self.old,self.reader(v),self.raw)
  v=copy.deepcopy(self.v);v['evidence']['productGate']['tree']='d'*64;self.assertRaises(m.Refused,m.verify_acceptance,v,self.old,self.reader(v),self.raw)
  v=copy.deepcopy(self.v);v['driverFiles']['deploy/vps.sh']=H;self.assertRaises(m.Refused,m.verify_acceptance,v,self.old,self.reader(v),self.raw)
if __name__=='__main__':unittest.main()
