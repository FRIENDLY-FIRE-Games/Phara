import copy,importlib.util,pathlib,time,unittest
spec=importlib.util.spec_from_file_location('receipts',pathlib.Path(__file__).with_name('paired-73-13-operator-receipts.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
P='a'*64;S='b'*64
class Store:
 def __init__(self):self.files={}
 def write(self,n,x):assert n not in self.files;self.files[n]=copy.deepcopy(x)
 def read(self,n):return copy.deepcopy(self.files[n])
class Journal:
 def __init__(self,r):self.r=r;self.binds=[]
 def exact(self,r):assert self.r==r
 def bind_prepoint(self,r,c,man,status,restored,now,approval,cleanup,barrier):
  pair=c.pair(man,'old',status,restored,S,r['barrierAt'],now);expected=m.sha(m.canonical({'combinedApprovalSHA256':P,'pairSHA256':pair[0],'restoreSHA256':pair[1]}));m.need(approval==expected and cleanup and barrier,'exact-approval');self.binds.append('old');return 'old'
class Pre:
 def __init__(self):self.runner=self;self.contract=self;self.manifest={};self.leftover=False;self.barriers=0
 def stopped_evidence(self,*_):self.barriers+=1;return {'barrier':True}
 def docker(self,*args,**kwargs):return b'leftover' if self.leftover else b''
 def pair(self,man,which,status,restored,scope,barrier,now):
  m.need(set(restored)==set(status) and all(all(x==restored[k][n] for n,x in status[k].items()) for k in status) and restored['workspace']['restoreProjectSHA256']!=restored['messenger']['restoreProjectSHA256'],'pair');return m.sha(m.canonical(status)),m.sha(m.canonical(restored))
class Isolated:
 def __init__(self):self.calls=[];self.tamper=False
 def project(self,r,w,k):return 'phara-'+k+'-restore-fixture1'
 def run_authenticated_restore(self,r,w,k,status,store,image):
  self.calls.append(k);v={**status,'isolatedRestoreVerified':True,'restoreProjectSHA256':m.sha(self.project(r,w,k).encode()),'verifiedAt':int(time.time())}
  if self.tamper:v['scopeSHA256']='c'*64
  return m.canonical(v)+b'\n'
 def verify_restored_and_cleanup(self,*a):pass
class Receipts(unittest.TestCase):
 def setUp(self):
  self.r={'phase':'writers-stopped','sqlStarted':False,'approvalSHA256':P,'approved':{'plan':{'scopeSHA256':S}},'barrierAt':int(time.time())-10,'recipientApprovalSHA256':'d'*64};self.j=Journal(self.r);self.pre=Pre();self.iso=Isolated();self.store=Store();self.cap={'which':'old','combinedApprovalSHA256':P,'backupImages':{},'status':{},'cipherStores':{},'captureWindow':{},'recipientApprovalSHA256':'d'*64}
  for i,k in enumerate(m.KINDS,1):self.cap['backupImages'][k]={'image':'sha256:'+P};self.cap['status'][k]={'point':'20270101T000000Z-'+str(i)*12,'schema':m.SCHEMAS['old'][k],'scopeSHA256':S};self.cap['cipherStores'][k]={'device':1,'inode':i,'point':self.cap['status'][k]['point']}
 def capture(self):return m.capture_independent_pair(self.pre,self.j,self.r,'old',self.cap,self.iso,self.store)
 def test_actual_outputs_and_exact_approval(self):
  p=self.capture();self.assertEqual(self.iso.calls,list(m.KINDS));self.assertGreaterEqual(self.pre.barriers,5);self.assertRaises(m.Refused,m.bind_pair_from_store,self.pre,self.j,self.r,'old',self.store,'c'*64);self.assertEqual(m.bind_pair_from_store(self.pre,self.j,self.r,'old',self.store,p['approvalSHA256']),'old')
 def test_tamper_and_cleanup_refuse_before_receipt(self):
  self.iso.tamper=True;self.assertRaises(m.Refused,self.capture);self.assertEqual(self.store.files,{});self.iso.tamper=False;self.pre.leftover=True;self.assertRaises(m.Refused,self.capture);self.assertEqual(self.store.files,{})
 def test_durable_receipt_drift(self):
  p=self.capture();self.store.files['old.json']['capture']['cipherStores']['workspace']['point']='20270101T000000Z-'+'9'*12;self.assertRaises(m.Refused,m.bind_pair_from_store,self.pre,self.j,self.r,'old',self.store,p['approvalSHA256'])
if __name__=='__main__':unittest.main()
