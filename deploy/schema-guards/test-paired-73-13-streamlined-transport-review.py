import importlib.util,pathlib,unittest
HERE=pathlib.Path(__file__).parent
def load(n):
 s=importlib.util.spec_from_file_location(n,HERE/(n+'.py'));m=importlib.util.module_from_spec(s);s.loader.exec_module(m);return m
m=load('paired-73-13-streamlined-transport-review');b=load('paired-73-13-backup-only');A='a'*64;B={'tag':'phara-backup:'+A,'image':'sha256:'+A};STAGE='/opt/phara/.release.reviewfixture'
class Tests(unittest.TestCase):
 def test_only_status_source_bind_rewritten(self):
  for kind in ('workspace','messenger'):
   cmd=b.commands(STAGE,A,'old',kind,A,B,A)['status'];new=m.rewrite_status(STAGE,A,kind,cmd);i=cmd.index('-v');self.assertEqual(new[:i+1],cmd[:i+1]);self.assertEqual(new[i+2:],cmd[i+2:]);self.assertEqual(new[i+1],str(m.copy_path(A))+':'+m.MOUNT+':ro');wrong=list(cmd);wrong[i+1]='/etc/passwd:'+m.MOUNT+':ro';self.assertRaises(m.Refused,m.rewrite_status,STAGE,A,kind,tuple(wrong))
 def test_fixed_real_uid_and_no_network_probe(self):
  x=m.probe_commands(A,B);self.assertIn('10001:10001',x);self.assertIn('none',x);self.assertIn('--read-only',x);self.assertIn('--pull',x);self.assertIn('never',x);self.assertIn('type=bind,source='+str(m.copy_path(A))+',target='+m.MOUNT+',readonly',x);self.assertIn(m.ADAPTER_SHA,x[-1]);self.assertNotIn('.env',' '.join(x));self.assertRaises(m.Refused,m.probe_commands,A,{'tag':'other','image':B['image']})
if __name__=='__main__':unittest.main()
