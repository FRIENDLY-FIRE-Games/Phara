"""Pure bundle and real root-owned temporary copy fixture (explicit CI opt-in)."""
import importlib.util,os,pathlib,sys,tempfile,unittest,copy,types
import unittest.mock as mock
HERE=pathlib.Path(__file__).parent
s=importlib.util.spec_from_file_location('bundlereview',HERE/'paired-74-13-streamlined-root-bundle-review.py');m=importlib.util.module_from_spec(s);sys.modules[s.name]=m;s.loader.exec_module(m);A='a'*64
class Tests(unittest.TestCase):
 def fixture(self):
  members={k:('PROBE='+repr(k)+'\n').encode() for k in m.ROLES};a={'format':1,'kind':'exact-root-controller-acceptance','targetProductCommit':A,'targetProductTree':A,'targetImageReceiptSHA256':A,'targetSourceSHA256':A,'oldRelease':'b'*64,'oldAppImage':'sha256:'+A,'oldBackupImage':'sha256:'+A,'targetAppImage':'sha256:'+A,'targetBackupImage':'sha256:'+A,'driverSourceCommit':A,'driverSourceTree':A,'rootFiles':{m.ROLES[k]:m.sha(b) for k,b in members.items()},'rootControllerProofSHA256':A,'officialProductProofSHA256':A,'receiptTransportProofSHA256':A};raw=m.canon(a);stage={k:a[k] for k in ('targetProductCommit','targetProductTree','targetImageReceiptSHA256','targetSourceSHA256','driverSourceCommit','driverSourceTree')};stage.update({'format':1,'acceptanceSHA256':m.sha(raw),'stagePath':'/opt/phara/.release.reviewfixture','entries':{m.ROLES[k]:{'sha256':m.sha(v),'bytes':len(v)} for k,v in members.items()}});sr=m.canon(stage);idx=m.index_for(raw,sr,members);pins={'acceptanceSHA256':m.sha(raw),'stageManifestSHA256':m.sha(sr),'rootIndexSHA256':m.sha(m.canon(idx))};return raw,sr,members,idx,pins
 def test_external_pins_exact_roles_and_stage(self):
  a,s,v,i,p=self.fixture();self.assertEqual(m.verify(a,s,v,p),i);self.assertRaises(m.Refused,m.closed_verify,a,s,v);self.assertRaises(m.Refused,m.verify,a,s,{**v,'arbitrary':b'code'},p);self.assertRaises(m.Refused,m.verify,a,s,{**v,'coordinator':b'other'},p);self.assertRaises(m.Refused,m.verify,a,s,v,{**p,'rootIndexSHA256':A});self.assertRaises(m.Refused,m.verify,a+b' ',s,v,p);self.assertRaises(m.Refused,m.verify,a,s+b' ',v,p)
 def test_no_reserved_archive_delta_or_wrong_product(self):
  a,s,v,i,p=self.fixture();o=m.decoded(s);o['stagePath']='/opt/phara/.release.'+'a'*32;self.assertRaises(m.Refused,m.index_for,a,m.canon(o),v);o=m.decoded(s);o['targetProductCommit']='b'*64;self.assertRaises(m.Refused,m.index_for,a,m.canon(o),v)
class LinuxRootFixture(unittest.TestCase):
 fixture=Tests.fixture
 def test_real_private_bundle_copy_and_independent_load(self):
  if os.environ.get('PHARA_ROOT_BUNDLE_FIXTURE')!='1':self.skipTest('explicit isolated Linux root fixture required')
  self.assertEqual(sys.platform,'linux');self.assertEqual(os.geteuid(),0);self.assertFalse(pathlib.Path('/opt/phara').exists());a,s,v,i,p=self.fixture()
  with tempfile.TemporaryDirectory(prefix='phara-root-bundle-fixture-') as d:
   root=pathlib.Path(d);self.assertEqual(root.stat().st_mode&0o777,0o700)
   with mock.patch.object(m,'TRUST_PARENT',root),mock.patch.object(m,'REVIEWED_ACCEPTANCE_SHA256',p['acceptanceSHA256']),mock.patch.object(m,'REVIEWED_STAGE_MANIFEST_SHA256',p['stageManifestSHA256']),mock.patch.object(m,'REVIEWED_ROOT_INDEX_SHA256',p['rootIndexSHA256']):
    dest=m.closed_install(a,s,v);self.assertEqual(dest.parent,root);self.assertRaises(m.Refused,m.closed_install,a,s,v);mods,receipt,idx=m.closed_load(dest);self.assertEqual(idx,i);self.assertEqual(receipt,v['receipt']);self.assertEqual(set(mods),set(v)-{'receipt'});self.assertEqual(mods['coordinator'].PROBE,'coordinator');self.assertNotIn('paired74_trusted_receipt',sys.modules)
    leaf=dest/'coordinator.py';leaf.chmod(0o600);self.assertRaises(m.Refused,m.closed_load,dest);leaf.chmod(0o400);extra=dest/'unexpected.py';extra.write_bytes(b'bad');self.assertRaises(m.Refused,m.closed_load,dest);extra.unlink()
    for role in mods:sys.modules.pop('paired74_trusted_'+role,None)
 def test_actual_review_role_bytes_load_only_from_root_owned_copy(self):
  if os.environ.get('PHARA_ROOT_BUNDLE_FIXTURE')!='1':self.skipTest('explicit isolated Linux root fixture required')
  self.assertEqual(os.geteuid(),0);self.assertFalse(pathlib.Path('/opt/phara').exists());a,s,v,i,p=self.fixture();receipt=pathlib.Path(os.environ['PHARA_ROOT_BUNDLE_RECEIPT']).read_bytes();self.assertEqual(m.sha(receipt),'f075bb7d6a867146293646635fb9d86e628c4abcbaf033b228e26ab56a09c92f');members={k:receipt if k=='receipt' else (HERE.parent.parent/path).read_bytes() for k,path in m.ROLES.items()};accept=m.decoded(a);accept['rootFiles']={m.ROLES[k]:m.sha(raw) for k,raw in members.items()};a=m.canon(accept);manifest=m.decoded(s);manifest['acceptanceSHA256']=m.sha(a);manifest['entries']={m.ROLES[k]:{'sha256':m.sha(raw),'bytes':len(raw)} for k,raw in members.items()};s=m.canon(manifest);i=m.index_for(a,s,members);p={'acceptanceSHA256':m.sha(a),'stageManifestSHA256':m.sha(s),'rootIndexSHA256':m.sha(m.canon(i))}
  with tempfile.TemporaryDirectory(prefix='phara-root-bundle-reviewed-role-') as d:
   root=pathlib.Path(d)
   with mock.patch.object(m,'TRUST_PARENT',root),mock.patch.object(m,'REVIEWED_ACCEPTANCE_SHA256',p['acceptanceSHA256']),mock.patch.object(m,'REVIEWED_STAGE_MANIFEST_SHA256',p['stageManifestSHA256']),mock.patch.object(m,'REVIEWED_ROOT_INDEX_SHA256',p['rootIndexSHA256']):
    dest=m.closed_install(a,s,members);mods,raw,idx=m.closed_load(dest);self.assertEqual(raw,receipt);self.assertEqual(idx,i);self.assertEqual(set(mods),set(members)-{'receipt'});self.assertEqual(mods['state'].TARGET,{'workspace':74,'messenger':13});self.assertIsNone(mods['session'].REVIEWED_ROOT_LAUNCHER_SHA256);self.assertIsNone(mods['coordinator'].REVIEWED_ROOT_CONTROLLER_PROOF_SHA256);self.assertIsNone(mods['broker'].REVIEWED_ROOT_SESSION_SHA256);self.assertTrue(all(pathlib.Path(module.__file__).parent==dest for module in mods.values()));self.assertNotIn('paired74_trusted_receipt',sys.modules)
    for role in mods:sys.modules.pop('paired74_trusted_'+role,None)
if __name__=='__main__':unittest.main()
