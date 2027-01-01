import importlib.util,pathlib,unittest,io
from unittest.mock import patch
HERE=pathlib.Path(__file__).parent
spec=importlib.util.spec_from_file_location('outer',HERE/'paired-73-13-outer-root-review.py');m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
A='a'*64;B='b'*64
class Tests(unittest.TestCase):
 def test_initial_admission_closed(self):
  with self.assertRaisesRegex(m.Refused,'outer-production-admission-closed'):m.gates()
 def test_relocated_stage_namespace_preserves_old_root_bundle(self):
  self.assertFalse(m.ordinary_stage('.release.'+'a'*32));self.assertTrue(m.ordinary_stage('.release.review'+'a'*32))
  with patch.object(m,'REVIEWED_ROOT_ACCEPTANCE_SHA256',A),patch.object(m,'REVIEWED_STAGE_MANIFEST_SHA256',B),patch.object(m,'REVIEWED_ROOT_BUNDLE_SHA256',A):
   self.assertEqual(m.wrapper_name(),'phara-paired-73-13-outer-'+B[:24]+'-progress1.py');self.assertEqual(m.scratch_name(),'phara-paired-73-13-'+A[:24]+'-'+B[:24]+'-progress1');self.assertNotEqual(m.scratch_name(),'phara-paired-73-13-'+A[:24])
 def test_bounded_error_does_not_report_exception_text(self):
  try:raise ValueError('PRIVATE_SECRET_DO_NOT_PRINT')
  except ValueError as e:self.assertNotIn('PRIVATE_SECRET',str(m.bounded_error('child-readonly-preflight',e)))
 def test_later_confirmation_progress_does_not_change_exact_digest(self):
  v={'combinedApprovalSHA256':A,'pairSHA256':B,'restoreSHA256':A};digest=m.sha(m.canon(v));console=m.Console();states=[]
  class Progress:
   def set(self,state):states.append(state)
  console.progress=Progress()
  with patch('builtins.open',side_effect=[io.StringIO(),io.StringIO(digest+'\n')]):self.assertEqual(console.confirm_exact('exact-independent-old-recovery-point',v,digest),digest)
  self.assertEqual(states,['approval-wait','working']);states.clear()
  with patch('builtins.open',side_effect=[io.StringIO(),io.StringIO('no\n')]):self.assertRaises(m.Refused,console.confirm_exact,'exact-independent-old-recovery-point',v,digest)
  self.assertEqual(states,['approval-wait'])
 def test_root_bundle_exact_pin_only_and_no_arbitrary_import(self):
  raw={m.P+n+'.py':('source-'+n).encode() for n in m.ROOT_MODULES.values()};raw[m.BIND]=m.CLOSED;acceptance={'driverFiles':{n:m.sha(b) for n,b in raw.items()}};opened=dict(raw);opened[m.BIND]=m.CLOSED.replace(b'None',b"'"+A.encode()+b"'");members={n+'.py':opened[m.P+n+'.py'] for n in m.ROOT_MODULES.values()};members['binding.closed.py']=m.CLOSED
  index={'format':1,'acceptanceSHA256':A,'stageManifestSHA256':B,'files':{n:m.sha(b) for n,b in members.items()}}
  with patch.object(m,'REVIEWED_ROOT_ACCEPTANCE_SHA256',A),patch.object(m,'REVIEWED_STAGE_MANIFEST_SHA256',B),patch.object(m,'REVIEWED_ROOT_BUNDLE_SHA256',m.sha(m.canon(index))):
   actual,actual_index=m.root_bundle(acceptance,opened.__getitem__);self.assertEqual(actual,members);self.assertEqual(actual_index,index)
   tampered=dict(opened);tampered[m.P+'operator-root-hold.py']+=b'foreign';self.assertRaises(m.Refused,m.root_bundle,acceptance,tampered.__getitem__)
   tampered=dict(opened);tampered[m.BIND]+=b'foreign';self.assertRaises(m.Refused,m.root_bundle,acceptance,tampered.__getitem__)
 def test_prompt_only_bounded_actual_digest_values(self):
  p={'combinedApprovalSHA256':A,'pairSHA256':B,'restoreSHA256':A};self.assertEqual(m.prompt_value('exact-independent-old-recovery-point',p),p)
  for v in ({**p,'secret':'do not print'},{**p,'restoreSHA256':'private text'}):self.assertRaises(m.Refused,m.prompt_value,'exact-independent-old-recovery-point',v)
  self.assertRaises(m.Refused,m.prompt_value,'unknown',p)
 def test_stage_manifest_does_not_accept_closed_or_wrong_inventory(self):
  a={'targetReceiptSHA256':A,'artifact':{},'driverFiles':{}}
  with patch.object(m,'REVIEWED_STAGE_MANIFEST_SHA256',A):self.assertRaises(m.Refused,m.stage_shape,b'{"format":1}',pathlib.Path('/opt/phara/.release.fixture'),a)
  for n in ('../foo','/etc/passwd','C:/secret','x/../y','.env','x\\y'):
   self.assertFalse(m.safe(n))
  self.assertTrue(m.safe('.env.messenger.example'))
if __name__=='__main__':unittest.main()
