import importlib.util,json,pathlib,unittest
from unittest.mock import patch
HERE=pathlib.Path(__file__).resolve().parent
ROOT=HERE.parents[1]
def load(n):
 s=importlib.util.spec_from_file_location(n,HERE/(n+'.py'));m=importlib.util.module_from_spec(s);s.loader.exec_module(m);return m
m=load('paired-73-13-final-proposal-review');local=load('paired-73-13-stage-local-review');outer=load('paired-73-13-outer-root-review')
A='sha256:'+'a'*64;B='sha256:'+'b'*64;C='sha256:'+'c'*64;D='sha256:'+'d'*64
class Tests(unittest.TestCase):
 @classmethod
 def setUpClass(cls):
  cls.sources=local.plan(local.Git(ROOT));cls.draft=json.loads((ROOT/'docs/paired-73-13-acceptance-template.draft.json').read_bytes());art={'run':'1','buildAttempt':'1','id':'2','sha256':'f'*64};r={'format':2,'sourceSha':m.MAIN,'artifact':art,'images':{'app':{'archiveSha256':'1'*64,'identity':{'id':A},'manifest':{'digest':B}},'backup':{'archiveSha256':'2'*64,'identity':{'id':C},'manifest':{'digest':D}}}};cls.receipt=m.canon(r)+b'\n';cls.acq={'status':'local-only-verified-no-production','targetProductCommit':m.MAIN,'targetProductTree':m.TREE,'targetReceiptSHA256':m.sha(cls.receipt),'artifact':art,'images':{'app':{'configID':A,'archiveSHA256':'1'*64},'backup':{'configID':C,'archiveSHA256':'2'*64}}};entries={n:{'sha256':m.sha(b),'bytes':len(b),'mode':'0700' if mode=='100755' else '0600','origin':kind,'local':'source-stage/'+n} for n,(b,mode,kind) in cls.sources.items()};entries.update({n:{'sha256':'0'*64,'bytes':1,'mode':'0600','origin':'official-payload','local':'payload/'+n} for n in ('phara-image.tar.gz','phara-backup-image.tar.gz','phara-deploy-identities.json')});cls.closed={'format':1,'status':'closed-local-stage-only','targetProductCommit':m.MAIN,'targetProductTree':m.TREE,'driverSourceCommit':m.DRIVER,'driverSourceTree':m.DRIVER_TREE,'targetReceiptSHA256':m.sha(cls.receipt),'artifact':art,'entries':entries,'rootTrust':'NOT_GRANTED','composeTopology':'regular-source; separate reviewed deterministic rendered stage pin when host requires it','acceptancePin':'None'}
 def reader(self,n):return self.sources[n][0]
 def proposal(self):return m.propose(self.draft,self.acq,self.closed,self.receipt,self.reader,'/opt/phara/.release.Fixture',B,D,True)
 def test_exact_rendered_final_nonadmitting_proposal_matches_outer(self):
  a,s,i,p=self.proposal();self.assertEqual(p['status'],'PROPOSED_ONLY_NOT_ADMITTED');self.assertEqual({n:s['entries'][n]['sha256'] for n in m.RENDERED},m.RENDERED);self.assertEqual(s['acceptancePin'],m.sha(m.canon(a)));self.assertEqual(p['outerRootBundleSHA256'],m.sha(m.canon(i)))
  opened=self.reader(m.BIND).replace(m.CLOSED,b"REVIEWED_ACCEPTANCE_SHA256='"+p['outerAcceptanceSHA256'].encode()+b"'")
  with patch.object(outer,'REVIEWED_ROOT_ACCEPTANCE_SHA256',p['outerAcceptanceSHA256']),patch.object(outer,'REVIEWED_STAGE_MANIFEST_SHA256',p['outerStageManifestSHA256']),patch.object(outer,'REVIEWED_ROOT_BUNDLE_SHA256',p['outerRootBundleSHA256']):
   outer.acceptance_shape(m.canon(a));outer.stage_shape(m.canon(s)+b'\n',pathlib.PurePosixPath('/opt/phara/.release.Fixture'),a);_,actual=outer.root_bundle(a,lambda n:opened if n==m.BIND else self.reader(n));self.assertEqual(actual,i)
  self.assertIsNone(outer.REVIEWED_ROOT_ACCEPTANCE_SHA256)
 def test_reject_wrong_actual_installed_ids(self):
  self.assertRaises(m.Refused,m.propose,self.draft,self.acq,self.closed,self.receipt,self.reader,'/opt/phara/.release.Fixture','sha256:'+'e'*64,D,True)
 def test_reject_wrong_stage_path(self):
  self.assertRaises(m.Refused,m.propose,self.draft,self.acq,self.closed,self.receipt,self.reader,'/opt/phara/../foreign',B,D,True)
if __name__=='__main__':unittest.main()
