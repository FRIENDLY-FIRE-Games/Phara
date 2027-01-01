import importlib.util,pathlib,sys,unittest
HERE=pathlib.Path(__file__).parent
s=importlib.util.spec_from_file_location('projection74',HERE/'paired-74-13-streamlined-capacity-review.py');m=importlib.util.module_from_spec(s);sys.modules[s.name]=m;s.loader.exec_module(m);HEADER='Filename Type Size Used Priority'
class Tests(unittest.TestCase):
 def observed(self):return {'workspaceDBBytes':15000000,'messengerDBBytes':10400000,'workspaceAttachmentBytes':0,'availableDiskBytes':78*2**30,'availableMemoryBytes':7*2**30,'swapActive':True,'sourceCapBytes':32000000}
 def test_projection_is_not_actual_no_swap(self):
  x=self.observed();self.assertRaises(m.Refused,m.capacity,x);p=m.project(x,[HEADER,'/swap.img file 4194304 256 -2']);self.assertEqual(p,m.capacity({**x,'swapActive':False}));self.assertEqual(m.digest(p),m.digest(m.capacity({**x,'swapActive':False})))
 def test_wrong_device_or_headroom_refused(self):
  x=self.observed();self.assertRaises(m.Refused,m.project,x,[HEADER,'/dev/sda partition 4194304 0 -2']);self.assertRaises(m.Refused,m.project,{**x,'availableMemoryBytes':3*2**30},[HEADER,'/swap.img file 4194304 256 -2']);self.assertRaises(m.Refused,m.project,x,[HEADER,'/swap.img file 4194304 0 -2','/swap.img file 4194304 0 -2']);self.assertRaises(m.Refused,m.project,x,[HEADER])
if __name__=='__main__':unittest.main()
