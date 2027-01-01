import hashlib,json,pathlib,subprocess,unittest
HERE=pathlib.Path(__file__).parent;ROOT=HERE.parent.parent
SHA='71548c4950b9b21075f5eb67f7120aa1e87e42d6b6b89f962bf8b0056aaa632a';C5='c5d693a358b6bb33d6e3a6de71f78bc106147a8c91c770c4a1755544d0770505';NEW='9f02f3c09421794f0db4c64edd5fd5f4aa9243e61c6a6b5b7925576c4aab7f0c';TREE='447437cb5eb8c2c9c35f3ef5460ddd14a78dcc3322c266ffb10649422b7c9435'
def sha(raw):return hashlib.sha256(raw).hexdigest()
def git(*a):return subprocess.check_output(['git','-c','safe.directory='+ROOT.as_posix(),'-C',str(ROOT),*a])
def blob(commit,p):return git('show',commit+':'+p)
class Review(unittest.TestCase):
 def test_exact_successor_source_no_transfer_of_runtime_evidence(self):
  b=(HERE/'paired-74-13-successor-9f02-source-repin-review.json').read_bytes();self.assertEqual(sha(b),SHA);m=json.loads(b);self.assertEqual(m['historicalVerifiedProduct'],C5);self.assertEqual(m['successorProduct'],NEW);self.assertEqual(m['successorTree'],TREE);self.assertEqual(git('rev-parse',NEW+'^{tree}').decode().strip(),TREE);self.assertEqual(len(m['sameCriticalSourceSHA256']),54);self.assertEqual(len(m['sameCriticalGitTrees']),8);self.assertEqual(len(m['changedPaths']),13);self.assertEqual(m['historicalControllerManifestSHA256'],sha((HERE/'paired-74-13-final-controller-source-review.json').read_bytes()));self.assertEqual(m['historicalMaintenanceManifestSHA256'],sha((HERE/'paired-74-13-maintenance-review.json').read_bytes()))
  for p,h in m['sameCriticalSourceSHA256'].items():self.assertEqual(sha(blob(C5,p)),h,p);self.assertEqual(sha(blob(NEW,p)),h,p)
  for p,h in m['sameCriticalGitTrees'].items():
   for c in (C5,NEW):self.assertEqual(git('rev-parse',c+':'+p).decode().strip(),h,p)
  for p,h in m['sameOldControllerSourceSHA256'].items():self.assertEqual(sha(blob(m['oldRelease'],p)),h,p)
  for line in git('diff','--name-status',C5,NEW).decode().splitlines():
   status,p=line.split('\t');x=m['changedPaths'][p];self.assertEqual(x,{'status':status,'beforeSHA256':sha(blob(C5,p)) if status=='M' else None,'successorSHA256':sha(blob(NEW,p))})
  for k in ('officialSuccessorReceiptSHA256','officialSuccessorAppID','officialSuccessorBackupID','successorActualApplicationProofSHA256'):self.assertIsNone(m[k]);
  self.assertFalse(m['actualControllerAccepted']);self.assertFalse(m['productionAdmission']);self.assertFalse(m['rootCapability'])
if __name__=='__main__':unittest.main()
