import importlib.util,pathlib,unittest
spec=importlib.util.spec_from_file_location('recovery',pathlib.Path(__file__).with_name('paired-73-13-streamlined-recovery-review.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
class Review(unittest.TestCase):
 def test_exact_drain_prefix(self):
  x={k:True for k in m.SERVICES};self.assertEqual(m.writer_state(x),'all-old-running');x['caddy']=False;self.assertEqual(m.writer_state(x),'known-partial-drain');x['livekit']=False
  with self.assertRaises(m.Refused):m.writer_state(x)
  for k in m.DRAIN:x[k]=False
  self.assertEqual(m.writer_state(x),'all-old-stopped');x['postgres']=False
  with self.assertRaises(m.Refused):m.writer_state(x)
 def test_sql_claim_refused_before_any_host_validation(self):
  class J:
   def exact(self,r):pass
  class H:
   def lock(self):pass
  class P:host=H()
  for state in (True,None):
   with self.assertRaisesRegex(m.Refused,'pre-sql-recovery-phase'):m.Recovery(None,None).bound(P(),J(),{'sqlStarted':state},{},'x')
 def test_root_hold_does_not_accept_wrong_identity_or_missing(self):
  x='a'*64;y='b'*64;z='c'*64
  class R:
   def observe_recovery_hold(self,*a):return self.receipt
  root=R();r={'approvalSHA256':y,'phase':'writers-stopped','holdIdentitySHA256':z};root.receipt={'authorizationSHA256':x,'combinedApprovalSHA256':y,'state':'exact-held','identitySHA256':z,'nativeObservationSHA256':'d'*64};re=m.Recovery(None,root);self.assertEqual(re.hold_observed(r,{},x),root.receipt);root.receipt['identitySHA256']=x
  with self.assertRaises(m.Refused):re.hold_observed(r,{},x)
  root.receipt.update(state='confirmed-absent-before-hold',identitySHA256=None)
  with self.assertRaises(m.Refused):re.hold_observed(r,{},x)
if __name__=='__main__':unittest.main()
