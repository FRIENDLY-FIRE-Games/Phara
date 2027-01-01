"""Synthetic actual policy/partial receipt wiring; no live root or SQL."""
import importlib.util,pathlib,sys,types,unittest,copy,ast
HERE=pathlib.Path(__file__).parent
def load(name,file):
 s=importlib.util.spec_from_file_location(name,HERE/file);m=importlib.util.module_from_spec(s);sys.modules[name]=m;s.loader.exec_module(m);return m
f=load('partial_state_fixture','test-paired-74-13-streamlined-state-review.py');policy=f.m;machine=load('partial_machine','paired-74-13-streamlined-machine-receipts-review.py');driver=load('partial_driver','paired-74-13-streamlined-driver-review.py');A,B,C,D,NOW=f.A,f.B,f.C,f.D,f.NOW
class Journal:
 def exact(self,r):pass
 def update(self,r,phase,**fields):return {**r,'phase':phase,**fields}
class Tests(unittest.TestCase):
 def fixture(self):
  x=f.Tests();s=x.pair(x.drained(),'old',NOW+5);fresh={'authorizationSHA256':s.singleOperatorApprovalSHA256,'oldBarrierSHA256':s.oldBarrierSHA256,'pairSHA256':s.oldPairSHA256,'restoreSHA256':s.oldRestoreSHA256,'freshCatalogueAclSHA256':A,'freshHoldIdentitySHA256':D,'freshKeysSHA256':B};s=policy.claim_sql(s,fresh,NOW+6);a=s.auth();r={'phase':'workspace-verified','sqlStarted':True,'approved':{'plan':{'scopeSHA256':C,'oldRelease':A,'targetRelease':B},'oldPresence':{'scope':{'fixture':True}}},'singleOperatorApprovalSHA256':s.singleOperatorApprovalSHA256,'streamlinedAuthorization':a,'approvalSHA256':a['preparedSHA256'],'prepoint':{'pairSHA256':A},'holdIdentitySHA256':D,'machineReceipts':{}}; log=[]
  def stopped(r,k,v):log.append(('barrier',k,v));return {'schema':v,'exactCatalogue':True,'scopeVerified':True,'barrier':True}
  def exact(k,v,scope):log.append(('catalogue',k,v));return {'actualQueryResult':'fixture-only'}
  q=machine.Machine(types.SimpleNamespace(stopped_evidence=stopped,exact=exact),Journal(),types.SimpleNamespace(policy=policy),s);hold=types.SimpleNamespace(readback=lambda:D);return q,r,hold,log
 def test_partial_actual_and_target_bound(self):
  q,r,hold,log=self.fixture();t={**r,'phase':'target-schema-verified','targetVerified':True};self.assertRaises(machine.Refused,q.target_verified,t,NOW+8);r=q.workspace_verified(r,hold,NOW+7);self.assertEqual(log[:2],[('barrier','partialChecks',policy.PARTIAL),('catalogue','partialChecks',policy.PARTIAL)]);self.assertEqual(r['workspacePartialMachineReceiptSHA256'],q.s.workspacePartialSHA256);self.assertEqual(r['machineReceipts']['workspacePartial']['receiptSHA256'],q.s.workspacePartialSHA256);self.assertFalse(policy.failure(q.s)['allowOldStart']);t={**r,'phase':'target-schema-verified','targetVerified':True};self.assertRaises(machine.Refused,q.target_verified,{**t,'workspacePartialMachineReceiptSHA256':A},NOW+8);t=q.target_verified(t,NOW+8);self.assertIn('targetVerified',t['machineReceipts']);self.assertEqual(q.s.phase,'target-verified')
 def test_partial_refuses_wrong_hold_or_actual_barrier_and_duplicate(self):
  q,r,hold,log=self.fixture();self.assertRaises(machine.Refused,q.workspace_verified,r,types.SimpleNamespace(readback=lambda:A),NOW+7);q.p.stopped_evidence=lambda *a:{'schema':policy.PARTIAL,'exactCatalogue':True,'scopeVerified':True,'barrier':False};self.assertRaises(machine.Refused,q.workspace_verified,r,hold,NOW+7);self.assertFalse(policy.failure(q.s)['allowOldStart'])
 def test_driver_precedes_second_claim_and_closed(self):
  s=(HERE/'paired-74-13-streamlined-driver-review.py').read_text();ast.parse(s);self.assertLess(s.index('r=self.machine.workspace_verified'),s.index('r,cmd=self.j.claim_messenger'));self.assertRaises(driver.Refused,driver.admission,{});self.assertIn("if r.get('sqlStarted') is not False:return",s)
if __name__=='__main__':unittest.main()
