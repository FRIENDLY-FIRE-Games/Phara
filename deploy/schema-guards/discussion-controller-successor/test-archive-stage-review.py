"""Pure streaming and mocked exact staging; no host or real file copies."""
import hashlib,importlib.util,io,pathlib,sys,types,unittest
from unittest.mock import patch
HERE=pathlib.Path(__file__).parent
old=sys.modules.get('fcntl');sys.modules['fcntl']=types.SimpleNamespace(flock=lambda *a:(_ for _ in ()).throw(AssertionError('unexpected host lock')))
try:
 spec=importlib.util.spec_from_file_location('archive_stage_review',HERE/'archive-stage-review.py');m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
finally:
 if old is None:del sys.modules['fcntl']
 else:sys.modules['fcntl']=old
class Tests(unittest.TestCase):
 def test_exact_stream_hash_length(self):
  raw=b'synthetic public archive';h=hashlib.sha256(raw).hexdigest();out=io.BytesIO();m.stream(io.BytesIO(raw),out,len(raw),h);self.assertEqual(out.getvalue(),raw)
  for data,size,digest in ((raw[:-1],len(raw),h),(raw+b'x',len(raw),h),(raw,len(raw),'0'*64)):
   with self.assertRaises(m.Refused):m.stream(io.BytesIO(data),None,size,digest)
  class Short:
   def write(self,block):return len(block)-1
  with self.assertRaises(m.Refused):m.stream(io.BytesIO(raw),Short(),len(raw),h)
 def test_fixed_mode_no_arbitrary_destination(self):
  self.assertEqual(m.targets('m013'),(m.OLD,m.NEW));self.assertEqual(m.targets('grouped'),(m.OLD,m.NEW,m.DND))
  for bad in ('','/tmp','../other','OLD','all'):
   with self.assertRaises(m.Refused):m.targets(bad)
  with patch.object(m.sys,'platform','win32'):
   with self.assertRaises(m.Refused):m.stage('m013')
 def run_stage(self,mode,existing=(),corrupt=None,alias=False):
  events=[];already={p for p in existing};ids={};nextid=10
  def verify(p,spec,dst=None):
   nonlocal nextid
   events.append(('verify',p));self.assertEqual(spec,m.FILES[p.name])
   if p==corrupt:raise m.Refused('synthetic bad existing file')
   if p not in ids:ids[p]=(2,nextid);nextid+=1
   if alias and p.parent==m.NEW:return ids[m.SOURCE/p.name]
   return ids[p]
  def copy(src,dest,spec):
   events.append(('copy',src,dest));self.assertEqual(src,m.SOURCE/dest.name);self.assertFalse(dest in already);already.add(dest);return verify(dest,spec)
  with patch.object(m.sys,'platform','linux'),patch.object(m.os,'geteuid',lambda:123,create=True),patch.object(pathlib.Path,'cwd',lambda:m.ROOT),patch.object(pathlib.Path,'resolve',lambda p,strict=False:p),patch.object(m,'lock',lambda:events.append(('lock',))),patch.object(m,'directory',lambda p:events.append(('dir',p))),patch.object(m.os.path,'lexists',lambda p:p in already),patch.object(m,'verify',verify),patch.object(m,'copy',copy):
   try:m.stage(mode);result=True
   except m.Refused:result=False
  return result,events
 def test_grouped_only_missing_regular_copies(self):
  retained=m.NEW/'phara-image.tar.gz';ok,events=self.run_stage('grouped',[retained]);self.assertTrue(ok);copies=[x for x in events if x[0]=='copy'];self.assertEqual(len(copies),8);self.assertNotIn(retained,[x[2] for x in copies]);first=next(i for i,e in enumerate(events) if e[0]=='copy');self.assertEqual({e[1] for e in events[:first] if e[0]=='verify'},{m.SOURCE/n for n in m.FILES}|{retained});self.assertEqual(events[-1],('lock',))
 def test_bad_source_existing_or_alias_no_copy(self):
  for existing,bad,alias in (([],m.SOURCE/'phara-image.tar.gz',False),([m.OLD/'phara-image.tar.gz'],m.OLD/'phara-image.tar.gz',False),([m.NEW/'phara-image.tar.gz'],None,True)):
   ok,events=self.run_stage('grouped',existing,bad,alias);self.assertFalse(ok);self.assertFalse(any(e[0]=='copy' for e in events))
 def test_exclusive_regular_not_link_copy(self):
  source=(HERE/'archive-stage-review.py').read_text();self.assertIn('os.O_CREAT|os.O_EXCL|os.O_WRONLY|os.O_NOFOLLOW',source);self.assertIn('st.st_nlink',source.replace('s.st_nlink','st.st_nlink'));self.assertNotIn('os.link(',source);self.assertNotIn('os.symlink(',source);self.assertIn('return verify(dest,spec)',source)
if __name__=='__main__':unittest.main()
