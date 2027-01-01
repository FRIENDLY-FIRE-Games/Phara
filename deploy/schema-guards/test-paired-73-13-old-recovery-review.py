import importlib.util,pathlib,unittest,copy
from unittest.mock import patch
p=pathlib.Path(__file__).with_name('paired-73-13-old-recovery-review.py');spec=importlib.util.spec_from_file_location('recovery',p);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
class Tests(unittest.TestCase):
 def fixture(self):
  a={'oldPresence':{'schema':m.OLD,'release':'a'*64,'image':'sha256:'+'b'*64,'anchors':{k:{} for k in m.SERVICES}},'oldVoice':{'schema':m.OLD,'release':'a'*64,'image':'sha256:'+'b'*64},'plan':{'oldRelease':'a'*64,'oldImage':'sha256:'+'b'*64}};d=m.sha(m.canon(a));r={'kind':'paired-numbered-maintenance-v1','phase':'writers-stopped','approvalSHA256':d,'approved':a,'sqlStarted':False,'targetVerified':False,'prepoint':None,'postpoint':None,'targetMarkers':None,'holdIdentitySHA256':m.HOLD,'barrierAt':1};return r,d
 def test_pre_sql_gate_denies_any_later_state(self):
  r,d=self.fixture();raw=m.canon(r)
  with patch.object(m,'JOURNAL_SHA',m.sha(raw)),patch.object(m,'APPROVAL',d):self.assertEqual(m.journal_gate(raw),r)
  for key,val in [('sqlStarted',True),('phase','migration-started'),('targetVerified',True),('prepoint',{}),('holdIdentitySHA256','0'*64)]:
   x=dict(r,**{key:val});raw=m.canon(x)
   with patch.object(m,'JOURNAL_SHA',m.sha(raw)),patch.object(m,'APPROVAL',d):self.assertRaises(m.Refused,m.journal_gate,raw)
 def test_exact_recovery_choreography_and_sticky_failure(self):
  class F:
   def __init__(self,fail=False):self.e=[];self.fail=fail
   def preflight(self):self.e.append('preflight')
   def claim(self):self.e.append('claim');return 'receipt-dir'
   def start(self,k):self.e.append(k)
   def private_checks(self):self.e.append('private-ready')
   def reopen(self):self.e.append('hold-delete-caddy-last');return not self.fail
   def clear(self,d):self.e.append('clear-common-last')
   def close_public(self):self.e.append('close-exact-public')
  good=F();m.Recovery.recover(good);self.assertEqual(good.e,['preflight','claim','platform','app','livekit','messenger','private-ready','hold-delete-caddy-last','clear-common-last']);bad=F(True);self.assertRaises(m.Refused,m.Recovery.recover,bad);self.assertEqual(bad.e[-1],'close-exact-public');self.assertNotIn('clear-common-last',bad.e)
if __name__=='__main__':unittest.main()
