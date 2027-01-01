"""Pure one-approval handshake and actual opt-in Linux rootР Р†РІР‚В РІР‚в„ўowner socket/FD9.
No /opt/phara, no Docker, firewall, swap, DB or real approval in fixture.
"""
import importlib.util,os,pathlib,socket,sys,tempfile,threading,unittest,copy
HERE=pathlib.Path(__file__).parent
def load(name,file):
 s=importlib.util.spec_from_file_location(name,HERE/file);m=importlib.util.module_from_spec(s);sys.modules[name]=m;s.loader.exec_module(m);return m
m=load('session74','paired-74-13-streamlined-root-session-review.py');fixture=load('session_broker_fixture','test-paired-74-13-streamlined-root-broker-review.py');p=fixture.p;b=fixture.b;A=fixture.A;NOW=fixture.NOW
class Tests(unittest.TestCase):
 def test_exact_initial_approval_then_45s_rpc(self):
  a,h,c,s=fixture.Review().fixture();parent,child=b.channel();child.settimeout(m.INITIAL)
  with parent,child:
   m.send_approved(parent,p,a,h,NOW+1);state=m.accept_approved(child,p,a['preparedSHA256'],NOW+2);self.assertEqual(state.singleOperatorApprovalSHA256,h);self.assertEqual(child.gettimeout(),45)
 def test_wrong_digest_prepared_or_unapproved_refused(self):
  a,h,c,s=fixture.Review().fixture();parent,child=b.channel();child.settimeout(m.INITIAL)
  with parent,child:
   self.assertRaises(p.Refused,m.send_approved,parent,p,a,A,NOW+1);m.send_approved(parent,p,a,h,NOW+1);self.assertRaises(m.Refused,m.accept_approved,child,p,A,NOW+2)
  self.assertRaises(m.Refused,m.production)
 def test_external_product_and_exact_backup_images(self):
  a,h,c,s=fixture.Review().fixture();obs=a['actualPreflight'];acceptance={'oldRelease':a['oldRelease'],'targetProductCommit':a['targetRelease'],'oldAppImage':'sha256:'+a['oldRelease'],'targetAppImage':'sha256:'+a['targetRelease'],'oldBackupImage':obs['backupImages']['old']['workspace']['image'],'targetBackupImage':obs['backupImages']['target']['workspace']['image'],'targetSourceSHA256':a['targetSourceSHA256'],'targetImageReceiptSHA256':a['artifactSHA256'],'rootFiles':{'deploy/schema-backup-receipt.py':obs['transportAdapterSHA256']}};prepared={'plan':{'oldRelease':a['oldRelease'],'targetRelease':a['targetRelease'],'oldImage':acceptance['oldAppImage'],'targetImage':acceptance['targetAppImage']},'oldPresence':{'image':acceptance['oldAppImage']},'targetSourceSHA256':a['targetSourceSHA256'],'artifactSHA256':a['artifactSHA256']};self.assertTrue(m.exact_accepted_product(acceptance,prepared,obs));self.assertRaises(m.Refused,m.exact_accepted_product,{**acceptance,'targetBackupImage':'sha256:'+A},prepared,obs);self.assertRaises(m.Refused,m.exact_accepted_product,acceptance,{**prepared,'artifactSHA256':A},obs)
class LinuxRootFixture(unittest.TestCase):
 def test_real_root_owner_drop_original_fd9_and_typed_socket(self):
  if os.environ.get('PHARA_ROOT_BUNDLE_FIXTURE')!='1':self.skipTest('explicit isolated Linux root fixture required')
  import fcntl,pwd
  self.assertEqual(sys.platform,'linux');self.assertEqual(os.geteuid(),0);self.assertFalse(pathlib.Path('/opt/phara').exists());owner=int(os.environ['SUDO_UID']);user=pwd.getpwuid(owner);self.assertGreater(owner,0);a,h,c,s=fixture.Review().fixture();parent,child=b.channel();child.settimeout(m.INITIAL);old9=None
  try:old9=os.dup(9)
  except OSError:pass
  with tempfile.TemporaryDirectory(prefix='phara-owner-lock-') as d,tempfile.TemporaryDirectory(prefix='phara-root-private-') as private:
   path=pathlib.Path(d)/'.deploy.lock';path.write_bytes(b'fixture');path.chmod(0o600);os.chown(path,owner,user.pw_gid);os.chown(d,owner,user.pw_gid);secret=pathlib.Path(private)/'root-only';secret.write_bytes(b'fixture');secret.chmod(0o400);fd=os.open(path,os.O_RDWR|os.O_NOFOLLOW);os.dup2(fd,9);
   if fd!=9:os.close(fd)
   fcntl.flock(9,fcntl.LOCK_EX|fcntl.LOCK_NB);before=dict(os.environ);pid=os.fork()
   if pid==0:
    parent.close()
    try:
     os.environ['HOME']='/root';m.drop_identity(owner,user.pw_name);m.verify_original_fd9(path,owner);assert pathlib.Path.home()==pathlib.Path(user.pw_dir)
     try:secret.read_bytes();raise AssertionError('root file readable')
     except PermissionError:pass
     other=os.open(path,os.O_RDWR|os.O_NOFOLLOW)
     try:
      try:fcntl.flock(other,fcntl.LOCK_EX|fcntl.LOCK_NB);raise AssertionError('independent lock acquired')
      except BlockingIOError:pass
     finally:os.close(other)
     state=m.accept_approved(child,p,a['preparedSHA256'],NOW+2);client=b.Client(child,state.auth(),state.singleOperatorApprovalSHA256);assert client.preflight()==fixture.A;assert client.keys()==fixture.B;assert client.prepare_approved_resources(a,h)['authorizationSHA256']==h;client.close();os._exit(0)
    except BaseException:os._exit(1)
   child.close()
   try:
    m.send_approved(parent,p,a,h,NOW+1);b.serve_review(parent,s);_,status=os.waitpid(pid,0);self.assertTrue(os.WIFEXITED(status));self.assertEqual(os.WEXITSTATUS(status),0);self.assertEqual(c.calls,['preflight','keys','prepare_resources']);self.assertEqual(dict(os.environ),before);self.assertTrue(m.verify_original_fd9(path,owner))
   finally:
    parent.close();os.close(9)
    if old9 is not None:os.dup2(old9,9);os.close(old9)
if __name__=='__main__':unittest.main()
