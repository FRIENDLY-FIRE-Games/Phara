import copy,importlib.util,pathlib,unittest
spec=importlib.util.spec_from_file_location('driver',pathlib.Path(__file__).with_name('paired-73-13-operator-marker-driver.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
P='a'*64
class Store:
 def __init__(self):self.files={};self.events=[];self.fail=None;self.promoted=True
 def read(self,n):return self.files[n]
 def verify_promoted(self,r):return self.promoted
 def replace(self,n,old,new):
  if self.fail=='replace-'+n:raise RuntimeError('fault')
  assert self.files[n]==old;self.files[n]=new;self.events.append('replace-'+n)
 def remove(self,n,old):
  if self.fail=='remove-'+n:raise RuntimeError('fault')
  assert self.files[n]==old;del self.files[n];self.events.append('remove-'+n)
class Journal:
 def __init__(self):
  self.s=Store();self.target={'schema':{'workspace':73,'messenger':13}};self.r={'phase':'conversion-prepared','sqlStarted':True,'targetVerified':True,'prepoint':{'receipt':'old'},'postpoint':{'receipt':'new'},'targetHealthSHA256':m.sha(m.canonical(self.target)),'approved':{'oldVoice':{'version':11},'oldPresence':{'version':72}},'targetMarkers':{'voice':{'version':13},'presence':{'version':73}}};self.s.files={m.JOURNAL:m.canonical(self.r),m.PT:b'presence',m.VT:b'voice',m.VOICE:m.canonical(self.r['approved']['oldVoice']),m.PRESENCE:m.canonical(self.r['approved']['oldPresence'])}
 def component(self,r,name):return name.encode()
 def exact(self,r):assert self.r==r and self.s.files[m.JOURNAL]==m.canonical(r) and self.s.files[m.PT]==b'presence' and self.s.files[m.VT]==b'voice'
 def update(self,r,phase,**fields):self.exact(r);self.r={**r,'phase':phase,**fields};self.s.replace(m.JOURNAL,m.canonical(r),m.canonical(self.r));return self.r
class Hold:
 def __init__(self):self.pin=P;self.deleted=False;self.fail=False
 def readback(self):return self.pin if not self.deleted else None
 def delete_exact(self,initial):assert self.pin==initial and not self.deleted;self.deleted=True
 def absent_exact(self,initial):return initial==self.pin and self.deleted and not self.fail
class Ingress:
 def __init__(self):self.running=False;self.ready=True;self.startCount=0;self.stopCount=0;self.sfuStopCount=0
 def target_private_ready(self,r,h):return self.ready
 def caddy_stopped(self,r):return not self.running
 def start_exact_gateway(self,r):assert not self.running;self.running=True;self.startCount+=1
 def gateway_ready(self,r,h):return self.ready and self.running
 def stop_exact_gateway(self,r):self.running=False;self.stopCount+=1
 def stop_exact_sfu(self,r):self.sfuStopCount+=1
class Driver(unittest.TestCase):
 def setUp(self):self.j=Journal();self.h=Hold();self.i=Ingress()
 def held(self):return m.convert_held(self.j,self.j.r,self.j.target,self.h)
 def test_exact_complete_and_order(self):
  r=self.held();self.assertEqual(r['phase'],'target-markers-committed-held');self.assertIn(m.JOURNAL,self.j.s.files);self.assertFalse(self.h.deleted);self.assertFalse(self.i.running)
  self.assertEqual(m.reopen_and_clear(self.j,r,self.j.target,self.h,self.i)['status'],'target-ready-markers-cleared');self.assertTrue(self.h.deleted);self.assertEqual(self.i.startCount,1);self.assertEqual(self.j.s.events[-3:],['remove-'+m.PT,'remove-'+m.VT,'remove-'+m.JOURNAL]);self.assertEqual(set(self.j.s.files),{m.VOICE,m.PRESENCE})
 def test_partial_marker_write_sticky(self):
  self.j.s.fail='replace-'+m.PRESENCE;self.assertRaises(RuntimeError,self.held);self.assertEqual(self.j.r['phase'],'marker-conversion-dispatched');self.assertTrue(all(k in self.j.s.files for k in (m.JOURNAL,m.PT,m.VT)));self.assertFalse(self.h.deleted);self.assertRaises(m.Refused,self.held)
 def test_partial_target_or_unpromoted_refused(self):
  self.j.s.promoted=False;self.assertRaises(m.Refused,self.held);self.j.s.promoted=True;r=self.held();self.i.ready=False;self.assertRaises(m.Refused,m.reopen_and_clear,self.j,r,self.j.target,self.h,self.i);self.assertFalse(self.h.deleted);self.assertEqual(self.i.startCount,0)
 def test_failed_gateway_readiness_stops_gateway_and_keeps_sticky(self):
  r=self.held();self.i.gateway_ready=lambda *_:False;self.assertRaises(m.Refused,m.reopen_and_clear,self.j,r,self.j.target,self.h,self.i);self.assertFalse(self.i.running);self.assertEqual(self.i.stopCount,1);self.assertEqual(self.i.sfuStopCount,1);self.assertTrue(all(k in self.j.s.files for k in (m.JOURNAL,m.PT,m.VT)))
 def test_ambiguous_hold_deletion_also_stops_sfu(self):
  r=self.held();self.h.fail=True;self.assertRaises(m.Refused,m.reopen_and_clear,self.j,r,self.j.target,self.h,self.i);self.assertEqual(self.i.startCount,0);self.assertEqual(self.i.stopCount,1);self.assertEqual(self.i.sfuStopCount,1);self.assertIn(m.JOURNAL,self.j.s.files)
 def test_partial_clear_keeps_common(self):
  r=self.held();self.j.s.fail='remove-'+m.VT;self.assertRaises(RuntimeError,m.reopen_and_clear,self.j,r,self.j.target,self.h,self.i);self.assertIn(m.JOURNAL,self.j.s.files);self.assertIn(m.VT,self.j.s.files);self.assertEqual(self.j.r['phase'],'gateway-verified-clear-dispatched')
if __name__=='__main__':unittest.main()
