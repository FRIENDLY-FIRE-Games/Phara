import copy,importlib.util,pathlib,unittest
HERE=pathlib.Path(__file__).parent
S=importlib.util.spec_from_file_location('r',HERE/'paired-73-13-maintenance-render.py');R=importlib.util.module_from_spec(S);S.loader.exec_module(R)
O='a'*64;N='b'*64
FLAGS={'PHARA_MESSENGER_CHANNEL_INFO_ENABLED':'true','PHARA_PRESENCE_ENABLED':'1',**R.VOICE_FLAGS}
def cfg(release):
 s={k:{'image':'phara:'+release,'environment':{},'networks':{},'volumes':[]} for k in ('app','messenger','platform','migrate','messenger-migrate')}
 s['app']['environment']['PHARA_PRESENCE_ENABLED']='1';s['messenger']['environment']={'PHARA_MESSENGER_CHANNEL_INFO_ENABLED':'true',**R.VOICE_FLAGS};s['messenger']['networks']['voice-regular-control']={};s['messenger']['volumes']=[{'type':'bind','source':'/etc/phara/voice-regular-direct/runtime','target':R.VOICE_MOUNT,'read_only':True,'bind':{'create_host_path':False}}];s['livekit']={'image':'sfu'}
 return {'name':'phara','services':s,'networks':{'voice-regular-control':{},'voice-regular-media':{}}}
def target():
 b=cfg(N);b['services']['messenger']['environment'][R.DISCUSSIONS_ENV]='false';return b
def baseline(v):
 b=copy.deepcopy(v);b['services'].pop('livekit');b['networks']={};m=b['services']['messenger'];m['networks']={};m['volumes']=[]
 for x in R.VOICE_FLAGS:m['environment'].pop(x)
 return b
class Test(unittest.TestCase):
 def test_no_dispatch_and_only_voice_delta(self):
  a,b=cfg(O),target();approval={'plan':{'oldRelease':O,'targetRelease':N},'targetSourceSHA256':'c'*64};r=R.receipt(a,baseline(b),b,approval,FLAGS);self.assertEqual(r['dispatchAllowed'],False);self.assertEqual(r['combinedApprovalSHA256'],R.sha(approval));self.assertNotIn('environment',r)
 def test_reject_flag_private_and_source_changes(self):
  a,b=cfg(O),target();c=baseline(b);c['services']['messenger']['environment']['PHARA_MESSENGER_CHANNEL_INFO_ENABLED']='false';approval={'plan':{'oldRelease':O,'targetRelease':N},'targetSourceSHA256':'c'*64}
  with self.assertRaises(R.Refused):R.receipt(a,c,b,approval,FLAGS)
  b['services']['app']['environment']['NEW_PRIVATE_KEY']='different'
  with self.assertRaises(R.Refused):R.receipt(a,baseline(b),b,approval,FLAGS)
 def test_only_exact_target_off_delta_is_permitted(self):
  approval={'plan':{'oldRelease':O,'targetRelease':N},'targetSourceSHA256':'c'*64}
  a,b=cfg(O),target();c=baseline(b);original=(copy.deepcopy(a),copy.deepcopy(c),copy.deepcopy(b))
  R.receipt(a,c,b,approval,FLAGS);self.assertEqual((a,c,b),original)
  for wrong in ('true','TRUE','',None,False,0):
   x=target();e=x['services']['messenger']['environment']
   if wrong is None:del e[R.DISCUSSIONS_ENV]
   else:e[R.DISCUSSIONS_ENV]=wrong
   with self.subTest(wrong=wrong),self.assertRaises(R.Refused):R.receipt(a,baseline(x),x,approval,FLAGS)
  x=cfg(O);x['services']['messenger']['environment'][R.DISCUSSIONS_ENV]='false'
  with self.assertRaises(R.Refused):R.receipt(x,c,b,approval,FLAGS)
  x=baseline(b);del x['services']['messenger']['environment'][R.DISCUSSIONS_ENV]
  with self.assertRaises(R.Refused):R.receipt(a,x,b,approval,FLAGS)
  x=target();x['services']['app']['environment'][R.DISCUSSIONS_ENV]='false'
  with self.assertRaises(R.Refused):R.receipt(a,baseline(x),x,approval,FLAGS)
  x=target();x['services']['messenger']['environment']['OTHER']='false'
  with self.assertRaises(R.Refused):R.receipt(a,baseline(x),x,approval,FLAGS)
 def test_render_argv_exact(self):
  a=R.render_command('/opt/phara/.release.fixture',True);b=R.render_command('/opt/phara/.release.fixture',False);self.assertEqual(a[-3:],['config','--format','json']);self.assertEqual(b[-3:],a[-3:]);self.assertIn('/opt/phara/.release.fixture/compose.presence-private.review.yaml',b);self.assertNotIn('/opt/phara/.release.fixture/compose.voice-regular-direct.yaml',b)
  with self.assertRaises(R.Refused):R.render_command('/tmp/other',True)
if __name__=='__main__':unittest.main()
