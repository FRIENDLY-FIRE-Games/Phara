import importlib.util,pathlib,unittest
spec=importlib.util.spec_from_file_location('recipient',pathlib.Path(__file__).with_name('paired-73-13-operator-recipient.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
class Review(unittest.TestCase):
 def test_copy_only_preserves_original(self):
  original=b'# existing\nage1'+b'q'*58;pub=b'age1'+b'p'*58;self.assertEqual(m.append_recipient(original,pub),original+b'\n'+pub+b'\n');self.assertEqual(m.append_recipient(original+b'\n',pub),original+b'\n'+pub+b'\n');self.assertRaises(m.Refused,m.append_recipient,original+b'\n'+pub,pub);self.assertRaises(m.Refused,m.append_recipient,original,b'bad')
 def test_conservative_capacity(self):
  x={'workspaceDBBytes':20*2**20,'messengerDBBytes':20*2**20,'workspaceAttachmentBytes':4*2**20,'availableDiskBytes':5*2**30,'availableMemoryBytes':4*2**30,'swapActive':False,'sourceCapBytes':40*2**20};self.assertEqual(m.capacity(x)['scratchTmpfsBytes'],268435456);self.assertEqual(m.capacity(x)['attachmentTmpfsBytes'],2147483648)
  for key,val in [('workspaceDBBytes',2**30),('messengerDBBytes',2**30),('workspaceAttachmentBytes',2**30),('availableDiskBytes',0),('availableMemoryBytes',0),('swapActive',True),('sourceCapBytes',200*2**20)]:self.assertRaises(m.Refused,m.capacity,{**x,key:val})
if __name__=='__main__':unittest.main()
