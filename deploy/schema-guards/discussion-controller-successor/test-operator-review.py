"""Local pure/mock safety tests; never call host functions or subprocesses."""
import importlib.util,json,pathlib,stat,sys,types,unittest
from unittest.mock import patch
from types import SimpleNamespace as NS
HERE=pathlib.Path(__file__).parent
# Windows lacks fcntl. The guarded operator is never executed; any mocked lock
# action accidentally escaping the test raises, rather than touching a host.
real=sys.modules.get('fcntl');sys.modules['fcntl']=NS(flock=lambda *a:(_ for _ in ()).throw(AssertionError('unexpected host lock')))
try:
 spec=importlib.util.spec_from_file_location('discussion_operator_review',HERE/'operator-review.py');m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
finally:
 if real is None:del sys.modules['fcntl']
 else:sys.modules['fcntl']=real
class Tests(unittest.TestCase):
 def test_both_original_archives_required_before_host_import(self):
  names=list(m.ARCHIVES);stage=m.OLD;receipt={'sourceSha':m.RELEASE,'images':{role:{'archiveBytes':m.ARCHIVES[name]['bytes'],'archiveSha256':m.ARCHIVES[name]['sha256']} for role,name in zip(('app','backup'),names)}};raw=json.dumps(receipt).encode();meta={stage/name:NS(st_mode=stat.S_IFREG|0o600,st_uid=123,st_nlink=1,st_dev=2,st_ino=10+i,st_size=m.ARCHIVES[name]['bytes'],st_mtime_ns=1,st_ctime_ns=1) for i,name in enumerate(names)}
  def lstat(p):
   if p==m.ROOT:return NS(st_dev=2)
   if p not in meta:raise FileNotFoundError(str(p))
   return meta[p]
  def check():return m.archive_inputs(stage,raw)
  with patch.object(m,'RECEIPT',m.sha(raw)),patch.object(m,'directory',lambda p,mode=None:NS(st_dev=2)),patch.object(m.os,'geteuid',lambda:123,create=True),patch.object(pathlib.Path,'lstat',lstat),patch.object(pathlib.Path,'resolve',lambda p,strict=False:p):
   self.assertEqual(set(check()),set(names))
   second=stage/names[1];old=meta.pop(second)
   with self.assertRaises(FileNotFoundError):check()
   meta[second]=old
   for field,bad in [('st_size',1),('st_nlink',2),('st_uid',999),('st_mode',stat.S_IFLNK|0o600),('st_mode',stat.S_IFREG|0o644),('st_dev',3),('st_ino',10)]:
    good=getattr(old,field);setattr(old,field,bad)
    with self.assertRaises(m.Refused):check()
    setattr(old,field,good)
   with self.assertRaises(m.Refused):m.archive_inputs(stage,raw+b' ')
   # New stage may not alias either old archive. The actual content hashes
   # remain the unchanged official verify-present checks in Host.target.
   op=object.__new__(m.Operator)
   with patch.object(m,'read',lambda *a:raw),patch.object(m,'archive_inputs',lambda *a:{name:(2,10+i,1,1,1) for i,name in enumerate(names)}):
    with self.assertRaises(m.Refused):op.stage_archives()
  op_source=(HERE/'operator-review.py').read_text();self.assertLess(op_source.index('self.archives=self.stage_archives()'),op_source.index('self.old=self.host('));self.assertIn('oldtarget=self.old.target();newtarget=self.new.target()',op_source)
  verifier=(HERE.parents[2]/'deploy/verify-deploy-images.py').read_text();self.assertIn('archive_hash(',verifier);self.assertIn('def verified_receipt(',verifier)
 def test_no_arbitrary_compose_and_render_diff(self):
  op=object.__new__(m.Operator);calls=[];fixed=['/usr/bin/docker','compose','configfile','up','-d','--wait','--wait-timeout','90','--no-deps','--force-recreate','--no-build','--pull','never'];h=NS(t=NS(_compose_recreate_plan=lambda *a:{'commands':[fixed+['app'],fixed+['messenger']],'image':'phara:'+m.RELEASE},unique=dict),v=NS(DIRECT={'PATH':'/usr/bin:/bin'},channel_info_setting=lambda:'true',discussion_setting=lambda:'true'))
  def fake(cmd,**kw):calls.append((cmd,kw));return NS(returncode=0,stdout=b'{"services":{}}',stderr=b'')
  with patch.object(m.subprocess,'run',fake):
   self.assertEqual(op.rendered(h,'false'),{'services':{}});op.rendered(h,'true',run=True)
   self.assertEqual(calls[0][0],fixed[:3]+['config','--format','json']);self.assertEqual(calls[1][0],fixed+['messenger']);self.assertEqual(calls[1][1]['env'][m.KEY],'true');self.assertEqual(calls[0][1]['env'][m.KEY],'false');self.assertEqual(calls[1][1]['env'][m.CHANNEL],'true')
   with self.assertRaises(m.Refused):op.rendered(h,'false',run=True)
   h.t._compose_recreate_plan=lambda *a:{'commands':[fixed+['app'],fixed+['postgres']],'image':'phara:'+m.RELEASE}
   with self.assertRaises(m.Refused):op.rendered(h,'true',run=True)
  self.assertEqual(len(calls),2)
 def test_wrong_approval_never_mutates(self):
  op=object.__new__(m.Operator);op.current_plan=lambda:{'exact':'synthetic'};op.write_backup=lambda *a: self.fail('unexpected backup')
  with self.assertRaises(m.Refused):op.activate('0'*64)
 def test_activation_order_and_exact_bytes(self):
  op=object.__new__(m.Operator);events=[];raw=b'private synthetic env\n';desired=raw+b'new boolean\n';key='deploy/messenger-vps.sh';old=b'old-controller';new=b'new-controller';plan={'oldEnvSHA':m.sha(raw),'sourceModes':{key:0o644},'renderOnSHA':m.sha(m.canonical({'synthetic':True}))};op.current_plan=lambda:plan;op.m={'files':{key:{'old':m.sha(old),'new':m.sha(new)}},'newSourceMap':{key:m.sha(new)}};op.c=NS(edit=lambda x:desired if x==raw else self.fail('wrong env bytes'));op.new=object();op.sources=lambda:op.m['newSourceMap'];op.write_backup=lambda p,x:events.append(('fence+backup',p,x));op.rendered=lambda h,v,run=False:events.append(('recreate' if run else 'render',v)) or {'synthetic':True};op.verify_actual=lambda p,v,r:events.append(('verify',v,r)) or {'actual':'verified'};op.finish=lambda p,a:events.append(('finish',a))
  def rd(p,*a):
   if p==m.ENV:return raw
   if p==m.BACK/pathlib.Path(key).name:return old
   if p==m.NEW/key:return new
   self.fail('arbitrary read')
  def rp(p,a,b,mode):events.append(('replace',p,a,b,mode))
  with patch.object(m,'read',rd),patch.object(m,'replace',rp):op.activate(m.sha(m.canonical(plan)))
  self.assertEqual([x[0] for x in events],['fence+backup','replace','replace','render','recreate','verify','finish']);self.assertEqual(events[1],('replace',m.ROOT/key,old,new,0o644));self.assertEqual(events[2],('replace',m.ENV,raw,desired,0o600));self.assertEqual(events[-1],('finish',{'actual':'verified'}))
 def test_failed_recreate_never_finishes(self):
  op=object.__new__(m.Operator);raw=b'x';plan={'oldEnvSHA':m.sha(raw),'sourceModes':{},'renderOnSHA':m.sha(m.canonical({'x':1}))};op.current_plan=lambda:plan;op.m={'files':{},'newSourceMap':{}};op.c=NS(edit=lambda r:b'y');op.new=object();op.sources=lambda:{};op.write_backup=lambda *a:None;op.finish=lambda *a:self.fail('unexpected commit');op.verify_actual=lambda *a:self.fail('unexpected health proof')
  def render(h,v,run=False):
   if run:raise m.Refused('synthetic recreate failure')
   return {'x':1}
  op.rendered=render
  with patch.object(m,'read',lambda *a:raw),patch.object(m,'replace',lambda *a:None):
   with self.assertRaises(m.Refused):op.activate(m.sha(m.canonical(plan)))
 def test_fail_closed_local_platform(self):
  with patch.object(m.sys,'platform','win32'):
   with self.assertRaises(m.Refused):m.Operator()
if __name__=='__main__':unittest.main()
