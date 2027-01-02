"""Regression for actual pre-SQL recovery: ordinary ChannelInfo is closed
once a durable maintenance marker exists, but an exact authorized old-state
render can be rechecked without altering that guard or starting services."""
import ast,copy,importlib.util,pathlib,types,unittest,unittest.mock as mock
HERE=pathlib.Path(__file__).parent
def load(name,path):
 s=importlib.util.spec_from_file_location(name,path);m=importlib.util.module_from_spec(s);s.loader.exec_module(m);return m
R=load('r74',HERE/'paired-74-13-maintenance-render-review.py')
O,N='a'*64,'b'*64
K='PHARA_MESSENGER_CHANNEL_INFO_ENABLED'
FLAGS={K:'true','PHARA_PRESENCE_ENABLED':'1',**R.VOICE_FLAGS}
def cfg(release):
 s={k:{'image':'phara:'+release,'environment':{},'networks':{},'volumes':[]} for k in ('app','messenger','platform','migrate','messenger-migrate')}
 s['app']['environment']['PHARA_PRESENCE_ENABLED']='1';s['messenger']['environment']={K:'true',**R.VOICE_FLAGS};s['messenger']['networks']['voice-regular-control']={};s['messenger']['volumes']=[{'type':'bind','source':'/etc/phara/voice-regular-direct/runtime','target':R.VOICE_MOUNT,'read_only':True,'bind':{'create_host_path':False}}];s['livekit']={'image':'sfu'}
 return {'name':'phara','services':s,'networks':{'voice-regular-control':{},'voice-regular-media':{}}}
def target():
 b=cfg(N);b['services']['messenger']['environment'][R.DISCUSSIONS_ENV]='false';return b
def baseline(v):
 b=copy.deepcopy(v);b['services'].pop('livekit');b['networks']={};m=b['services']['messenger'];m['networks']={};m['volumes']=[]
 for x in R.VOICE_FLAGS:m['environment'].pop(x)
 return b
class Test(unittest.TestCase):
 def setUp(self):
  self.marker=False
  old={'workspace':72,'messenger':11}
  self.approval={'plan':{'oldRelease':O,'targetRelease':N},'stage':'/opt/phara/.release.reviewfixture','targetSourceSHA256':'c'*64,'oldPresence':{'schema':old,'scope':'scope-fixture','anchors':{'messenger':{'id':'d'*64}}},'oldVoice':{'schema':old}}
  self.prior=R.receipt(cfg(O),baseline(target()),target(),self.approval,FLAGS)
  self.auth={'preparedSHA256':R.sha(self.approval),'oldSchema':old,'actualPreflight':{'renderReceiptSHA256':R.sha(self.prior)}}
  h=R.sha(self.auth);t='e'*64
  self.record={'phase':'approved-drain','sqlStarted':False,'targetVerified':False,'prepoint':None,'postpoint':None,'approved':self.approval,'approvalSHA256':R.sha(self.approval),'streamlinedAuthorization':self.auth,'singleOperatorApprovalSHA256':h,'machineReceipts':{'recipient':{},'transport':{'kind':'transport','authorizationSHA256':h,'receiptSHA256':t}},'transportMachineReceiptSHA256':t,'receiptTransportSHA256':'f'*64}
  self.env=(K+'=true\n').encode('ascii')
  # Execute the real production ordinary guard's AST, unchanged. No fcntl/
  # Linux imports or host calls; only its bounded dependencies are fixtures.
  source=(HERE.parent/'voice-regular-managed-executor.py').read_text(encoding='utf-8')
  node=next(x for x in ast.parse(source).body if isinstance(x,ast.FunctionDef) and x.name=='channel_info_setting')
  class Refusal(ValueError):pass
  def need(ok,reason):
   if not ok:raise Refusal(reason)
  self.refusal=Refusal
  self.ledger=mock.Mock()
  g={'ROOT':pathlib.Path('/opt/phara'),'smallfile':lambda *args:self.env,'need':need,'Refusal':Refusal,'exists':lambda _:self.marker,'schema_gate':lambda:types.SimpleNamespace(ordinary_pin=lambda:old),'ledger':self.ledger}
  exec(compile(ast.Module(body=[node],type_ignores=[]),'real-ordinary-guard','exec'),g)
  v=types.SimpleNamespace(channel_info_setting=g['channel_info_setting'],smallfile=mock.Mock(side_effect=lambda *args:self.env))
  self.p=types.SimpleNamespace(host=types.SimpleNamespace(lock=mock.Mock(),v=v),contract=types.SimpleNamespace(FLAGS=FLAGS),exact=mock.Mock(return_value=True),flag_env=mock.Mock(return_value={K:'true'}))
  self.j=types.SimpleNamespace(exact=mock.Mock())
  self.r=R.Render(self.p,self.j)
  self.r.collect=mock.Mock(side_effect=lambda stage,release,active,flags:cfg(O) if stage==R.ROOT else target() if active else baseline(target()))
 def test_real_ordinary_guard_refuses_existing_marker_and_scoped_check_succeeds(self):
  self.assertEqual(self.r.preflight(self.approval),self.prior)
  self.marker=True
  with self.assertRaisesRegex(self.refusal,'channel-info-maintenance-off'):self.r.preflight(self.approval)
  self.assertEqual(self.r.preoutage(self.record,self.prior),self.prior)
  self.p.exact.assert_called_once_with('oldChecks',{'workspace':72,'messenger':11},'scope-fixture')
  self.p.flag_env.assert_called_once_with('d'*64,(K,))
  self.assertEqual(self.j.exact.call_count,2);self.ledger.assert_called_once()
 def test_bad_phase_authorization_receipt_and_sql_refuse(self):
  self.marker=True
  for delta in ({'phase':'hold-verified'},{'sqlStarted':True},{'targetVerified':True},{'holdIdentitySHA256':'1'*64},{'singleOperatorApprovalSHA256':'2'*64},{'transportMachineReceiptSHA256':'3'*64},{'machineReceipts':{}},{'prepoint':{'x':1}}):
   with self.subTest(delta=delta),self.assertRaises(R.Refused):self.r.preoutage({**self.record,**delta},self.prior)
  with self.assertRaises(R.Refused):R.Render(self.p,None).preoutage(self.record,self.prior)
  self.p.exact.assert_not_called()
 def test_drift_in_env_live_flag_catalog_or_render_refuses(self):
  self.marker=True
  for env in (b'',(K+'=false\n').encode(),(K+'=true\n'+K+'=true\n').encode()):
   self.env=env
   with self.assertRaisesRegex(R.Refused,'channel-info-config'):self.r.preoutage(self.record,self.prior)
  self.env=(K+'=true\n').encode();self.p.flag_env.return_value={K:'false'}
  with self.assertRaisesRegex(R.Refused,'channel-info-live'):self.r.preoutage(self.record,self.prior)
  self.p.flag_env.return_value={K:'true'};self.p.exact.side_effect=ValueError('bad-catalog')
  with self.assertRaisesRegex(ValueError,'bad-catalog'):self.r.preoutage(self.record,self.prior)
  self.p.exact.side_effect=None
  self.r.collect.side_effect=lambda stage,release,active,flags:({**cfg(O),'drift':1} if stage==R.ROOT else target() if active else baseline(target()))
  with self.assertRaises(R.Refused):self.r.preoutage(self.record,self.prior)
 def test_driver_after_transport_uses_only_scoped_gate(self):
  s=(HERE/'paired-74-13-streamlined-driver-review.py').read_text(encoding='utf-8')
  segment=s.split('r=self.machine.transport(r,images,receipt_pin,self.now(),online=None)',1)[1].split('self.root.apply()',1)[0]
  self.assertIn('m.render.Render(p,self.j).preoutage(r,render)==render',segment)
  self.assertNotIn('.preflight(prepared)',segment)
  self.assertIn('verify_receipt_preflight',segment)
  self.assertIn('measure_capacity',segment)
if __name__=='__main__':unittest.main()
