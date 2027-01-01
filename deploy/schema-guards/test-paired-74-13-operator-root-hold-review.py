import importlib.util,pathlib,unittest
spec=importlib.util.spec_from_file_location('root_hold',pathlib.Path(__file__).with_name('paired-74-13-operator-root-hold-review.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
P='a'*64;K='b'*64
class Test(unittest.TestCase):
 def setUp(self):
  self.t=m.Transport.__new__(m.Transport);self.t.approval='c'*64;self.t.identity=None;self.t.candidate=None;self.t.deleted=False;self.t.initial='e'*64;self.t.preflight=lambda:'e'*64;self.r={'phase':'hold-dispatched','sqlStarted':False,'privateKeysSHA256':K,'rootPreflightSHA256':'e'*64,'approved':{'ingressInterruption':True,'voiceInterruption':True}};self.t.record=lambda:self.r;self.t.keys=lambda:K;self.t.actual_backend=lambda r:{'transaction':'fixture-only'};self.calls=[];self.t.run=lambda argv,data=None:self.calls.append((argv,data));self.t.observe=lambda:{'identitySHA256':P}
 def test_exact_apply_and_one_use(self):self.assertEqual(self.t.apply(),P);self.assertEqual(self.calls,[(['/usr/sbin/nft','-f','-'],b'fixture-only')]);self.assertEqual(self.t.readback(),P);self.assertRaises(m.Refused,self.t.apply)
 def test_wrong_phase_or_key_no_mutation(self):
  self.r.update(phase='approved-drain');self.assertRaises(m.Refused,self.t.apply);self.r.update(phase='hold-dispatched',privateKeysSHA256='d'*64);self.assertRaises(m.Refused,self.t.apply);self.assertEqual(self.calls,[])
 def test_drift_or_partial_delete_refuses(self):
  self.t.apply();self.t.observe=lambda:{'identitySHA256':'d'*64};self.assertRaises(m.Refused,self.t.readback);self.r.update(phase='hold-delete-dispatched',sqlStarted=True,targetVerified=False);self.assertRaises(m.Refused,self.t.delete_exact,P);self.assertEqual(len(self.calls),1)
 def test_exact_target_runtime_ledgers_and_partial_refusal(self):
  anchors={k:{'id':str(i)*64,'image':'sha256:'+str(i)*64} for i,k in enumerate(('postgres','messenger-postgres','caddy','livekit','app','platform','messenger'),1)};target={'schema':{'workspace':74,'messenger':13},'image':'sha256:'+'a'*64,'anchors':anchors}
  for k in ('app','platform','messenger'):anchors[k]['image']=target['image']
  self.r={'targetMarkers':{'presence':target},'approved':{'oldPresence':{'anchors':anchors}}};states={v['id']:{'.Image':v['image'],'.State.Running':k!='caddy','.State.Health.Status':'healthy'} for k,v in anchors.items()};self.t.docker_view=lambda i,k:states[i][k];self.t.run=lambda argv,data=None:(self.calls.append(argv) or b't\n');self.assertTrue(self.t.verify_target_runtime(self.r));self.assertIn('generate_series(1,74)',self.calls[0][-1]);self.assertIn('generate_series(1,13)',self.calls[1][-1]);self.assertFalse(any('nft' in a[0] for a in self.calls))
  target['schema']={'workspace':74,'messenger':11};self.assertRaises(m.Refused,self.t.verify_target_runtime,self.r);target['schema']={'workspace':74,'messenger':13};self.t.run=lambda argv,data=None:b'f\n';self.assertRaises(m.Refused,self.t.verify_target_runtime,self.r)
if __name__=='__main__':unittest.main()
