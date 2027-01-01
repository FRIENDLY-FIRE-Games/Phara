import importlib.util,pathlib,unittest
spec=importlib.util.spec_from_file_location('capture',pathlib.Path(__file__).with_name('paired-73-13-operator-capture.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
ROOT=pathlib.Path(__file__).resolve().parents[2];pin={'public':'x'};approval=m.sha(m.canonical(pin))
class Recipient:
 def verify(self,*_):return pathlib.Path('/fixture/recipients'),b'private',pin
class Base:
 def __init__(self):self.host=self;self.stage=ROOT
 def read_source(self,p):return p.read_bytes()
 def check_inputs(self,r,w,k,b):return 'stack','cipher','inode',{'env':{'IMAGE':'exact'},'capture':('compose','--file','base','run','--rm','service','create'),'status':('compose','--file','base','run','--rm','service','status'),'empty':('run','empty')}
 def capture_pair(self,r,w,i,a):return {'combinedApprovalSHA256':r['approvalSHA256']}
class Test(unittest.TestCase):
 def test_only_exact_capture_and_status_overlay(self):
  cls=m.capture_class(Base,Recipient(),approval);c=cls();record={'approvalSHA256':'a'*64,'recipientApprovalSHA256':approval};_,_,_,x=c.check_inputs(record,'old','workspace',{});self.assertEqual(x['env']['PHARA_PAIRED_RECIPIENT_COPY'],str(pathlib.Path('/fixture/recipients')));self.assertEqual(x['capture'][-4:],('run','--rm','service','create'));self.assertEqual(x['status'][-4:],('run','--rm','service','status'));self.assertEqual(x['empty'],('run','empty'));self.assertEqual(c.capture_pair(record,'old',{},'b'*64)['recipientApprovalSHA256'],approval);self.assertRaises(m.Refused,c.check_inputs,{**record,'recipientApprovalSHA256':'b'*64},'old','workspace',{})
if __name__=='__main__':unittest.main()
