import importlib.util,pathlib,sys,unittest,types
import unittest.mock as mock
HERE=pathlib.Path(__file__).parent
s=importlib.util.spec_from_file_location('swapreview',HERE/'paired-74-13-streamlined-swap-review.py');m=importlib.util.module_from_spec(s);sys.modules[s.name]=m;s.loader.exec_module(m)
HEADER='Filename Type Size Used Priority\n';A='a'*64
class Tests(unittest.TestCase):
 def fixture(self):
  rows=m.parse_swaps(HEADER+'/swap.img file 4194304 256 -2\n');identity={'device':1,'inode':2,'fileBytes':4294971392,'mode':384,'uid':0,'gid':0};p={'mode':'temporary-exact-file',**rows[0],'availableMemoryBytes':7*2**30,'resourceProjectionSHA256':m.projection(identity,A)};return rows,identity,p
 def test_exact_approved_swap_and_fresh_headroom(self):
  rows,i,p=self.fixture();self.assertEqual(m.before(p,A,rows,6*2**30,i),i);self.assertEqual(m.before(p,A,[{**rows[0],'usedBytes':0}],6*2**30,i),i);self.assertRaises(m.Refused,m.before,p,A,[{**rows[0],'usedBytes':p['usedBytes']+1024}],6*2**30,i);self.assertRaises(m.Refused,m.before,p,A,rows,2*2**30,i);self.assertRaises(m.Refused,m.before,p,A,rows,7*2**30,{**i,'inode':3})
 def test_no_swap_and_unknown_devices_refuse(self):
  self.assertIsNone(m.before({'mode':'none'},A,[],4*2**30));rows,_,_=self.fixture();self.assertRaises(m.Refused,m.before,{'mode':'none'},A,rows,4*2**30);self.assertRaises(m.Refused,m.parse_swaps,HEADER+'/dev/sda partition 1000 0 -2\n');self.assertRaises(m.Refused,m.parse_swaps,HEADER+'/swap.img file 10 0 -2\n/swap.img file 10 0 -2\n')
 def test_root_resource_sequence_fixture_no_actual_swap_command(self):
  rows,i,p=self.fixture();a={'actualPreflight':{'swapPlan':p,'capacityProjectionSHA256':A}};scope=types.SimpleNamespace(approve=lambda auth,h,now:types.SimpleNamespace(auth=lambda:a));observed=[(rows,7*2**30),([],6*2**30),([],6*2**30),(rows,6*2**30)];calls=[]
  with mock.patch.object(m.os,'geteuid',lambda:0,create=True),mock.patch.object(m,'observe',side_effect=observed),mock.patch.object(m,'file_identity',return_value=i):
   x=m.SwapResource(a,A,scope,lambda:None,1000);x.fixed=lambda argv:calls.append(argv);self.assertTrue(m.valid(x.prepare()));self.assertRaises(m.Refused,x.prepare);self.assertRaises(m.Refused,x.restore_after_verified,lambda:False);self.assertTrue(x.restore_after_verified(lambda:True));self.assertEqual(calls,[['/usr/sbin/swapoff','--','/swap.img'],['/usr/sbin/swapon','--','/swap.img']]);self.assertRaises(m.Refused,x.restore_after_verified,lambda:True)
if __name__=='__main__':unittest.main()
