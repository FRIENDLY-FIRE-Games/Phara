import importlib.util,pathlib,unittest
spec=importlib.util.spec_from_file_location('hold',pathlib.Path(__file__).with_name('paired-73-13-streamlined-root-hold-review.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
class Review(unittest.TestCase):
 def test_exact_own_chain_only(self):
  row={'chain':{'family':'inet','table':'ours','name':'external_sfu','hook':'prerouting','prio':-310}}
  m.chains([row],'ours')
  for bad in ([row,row],[row,{'flowtable':{}}],[row,{'chain':{'family':'inet','table':'foreign','name':'test','hook':'prerouting','prio':-311}}],[row,{'chain':{'hook':'ingress'}}],[]):
   with self.assertRaises(m.Refused):m.chains(bad,'ours')
 def test_no_mismatched_single_approval(self):
  class T:approval='b'*64
  with self.assertRaises(m.Refused):m.Hold(T(),None,{'preparedSHA256':T.approval},'a'*64)
if __name__=='__main__':unittest.main()
