import importlib.util,pathlib,unittest,copy
from unittest.mock import patch
HERE=pathlib.Path(__file__).parent
def load(n):
 s=importlib.util.spec_from_file_location(n,HERE/(n+'.py'));m=importlib.util.module_from_spec(s);s.loader.exec_module(m);return m
m=load('paired-73-13-inactive-finalize-review');fixture=load('test-paired-73-13-final-proposal-review');q=fixture.Tests
class Tests(unittest.TestCase):
 @classmethod
 def setUpClass(cls):q.setUpClass();cls.f=q();cls.acceptance,cls.final,_,cls.pins=cls.f.proposal();cls.closed=q.closed;cls.prior=cls.f.reader(m.BIND)
 def args(self,final=None):
  c=m.canon(self.closed)+b'\n';a=m.canon(self.acceptance);f=m.canon(self.final if final is None else final)+b'\n';return c,a,f,'/opt/phara/.release.Fixture',m.sha(a),m.sha(f),self.prior
 def test_exact_rendered_and_pin_only_delta(self):
  args=self.args()
  with patch.object(m,'CLOSED_MANIFEST',m.sha(args[0])):
   after,expected,final=m.plan(*args);self.assertEqual(m.sha(after),self.pins['expectedBindingSHA256']);self.assertEqual(expected[m.BIND],self.closed['entries'][m.BIND]);self.assertEqual(final[m.BIND],self.final['entries'][m.BIND]);self.assertEqual({n:expected[n]['sha256'] for n in m.RENDERED},m.RENDERED)
 def test_no_other_source_delta_or_wrong_pins(self):
  wrong=copy.deepcopy(self.final);wrong['entries']['deploy/vps.sh']['sha256']='f'*64;args=self.args(wrong)
  with patch.object(m,'CLOSED_MANIFEST',m.sha(args[0])):self.assertRaises(m.Refused,m.plan,*args)
  args=list(self.args());args[4]='0'*64
  with patch.object(m,'CLOSED_MANIFEST',m.sha(args[0])):self.assertRaises(m.Refused,m.plan,*args)
if __name__=='__main__':unittest.main()
