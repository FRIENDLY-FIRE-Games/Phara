"""Tests stage-only controller sources and typed plan; no actual host actions."""
import ast,copy,hashlib,importlib.util,json,pathlib,re,subprocess,sys,types,unittest
HERE=pathlib.Path(__file__).parent;ROOT=HERE.parents[2]
# Import only the pure typed review, not the staged host executors.
spec=importlib.util.spec_from_file_location('transition_review',HERE/'transition-review.py');m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
manifest=json.loads((HERE/'manifest.json').read_bytes())
def blob(path):return subprocess.check_output(['git','-C',str(ROOT),'show',manifest['baseRelease']+':'+path])
class Tests(unittest.TestCase):
 def test_exact_sources(self):
  raw={p:m.sha(blob(p)) for p in manifest['rawSignedSourceMap']};self.assertEqual(raw,manifest['rawSignedSourceMap']);self.assertEqual(m.sha(m.canonical(raw)),manifest['rawSignedSourceMapSHA'])
  topology=manifest['workspaceTopology'];source=blob(topology['source']);self.assertEqual(m.sha(source),topology['sourceSHA']);self.assertEqual(topology['mode'],'workspace-postgres-v2');ns={'__name__':'fixture_topology'};exec(compile(source,'signed-topology','exec'),ns);paths=('compose.yaml','compose.messenger.yaml');old=dict(raw);old.update({p:m.sha(v) for p,v in zip(paths,ns['render'](*(blob(p) for p in paths)))})
  self.assertEqual(m.sha(m.canonical(old)),'f8132893c95c9eee7750aaf99e407a0f121a530b21afce25ca7079837a3ad495');new=dict(old)
  for p,entry in manifest['files'].items():new[p]=m.sha((ROOT/entry['source']).read_bytes())
  m.verify_sources(manifest,old,new)
  self.assertEqual(len(manifest['files']),3)
  self.assertEqual(blob('deploy/schema-guards/verified-74-13-controller-promotion.json'),(ROOT/'deploy/schema-guards/verified-74-13-controller-promotion.json').read_bytes().replace(b'\r\n',b'\n'))
 def test_env_and_scope(self):
  key=m.KEY.encode();env=b'# synthetic\nOTHER=1\n';self.assertEqual(m.edit(env),env+key+b'=true\n');self.assertEqual(m.edit(env+key+b'=false\n'),env+key+b'=true\n')
  for bad in (key+b'=true\n',key+b'=false\n'+key+b'=false\n',b'export '+key+b'=false\n',key+b' =false\n',key+b'=True\n'):
   with self.assertRaises((ValueError,TypeError)):m.edit(bad)
  # Execute only extracted pure setting function with a stub proof boundary.
  src=ast.parse((HERE/'voice-regular-managed-executor.py').read_text());func=next(n for n in src.body if isinstance(n,ast.FunctionDef) and n.name=='discussion_setting');code=compile(ast.Module(body=[func],type_ignores=[]),'staged-setting','exec')
  for raw,exists,schema,expected in [(env,True,True,'false'),(env+key+b'=true\n',True,True,'true'),(env+key+b'=true\n',False,True,None),(env+key+b'=true\n',True,False,None),(env+key+b'=true\n'+key+b'=false\n',True,True,None)]:
   calls=[];ns={'re':re,'ROOT':HERE,'smallfile':lambda p,mode: raw,'need':lambda v,x:m.need(v),'Refusal':m.Refused,'exists':lambda name:exists if name=='.messenger.enabled' else False,'schema_gate':lambda:types.SimpleNamespace(ordinary_pin=lambda:{'workspace':74,'messenger':13} if schema else {'workspace':74,'messenger':12}),'ledger':lambda:calls.append('ledger')};exec(code,ns)
   if expected is None:
    with self.assertRaises(m.Refused):ns['discussion_setting']()
    self.assertEqual(calls,[])
   else:self.assertEqual(ns['discussion_setting'](),expected);self.assertEqual(calls,['ledger'] if expected=='true' else [])
  sh=(HERE/'messenger-vps.sh').read_text();self.assertIn('PHARA_MESSENGER_DISCUSSIONS_ENABLED"}',sh);self.assertIn('Discussions require exact live Messenger13.',sh)
  adapter=(HERE/'presence-private-managed-adapter.py').read_text();self.assertEqual(adapter.count('self.v.discussion_setting()'),2)
 def test_render_anchor(self):
  old={'services':{'messenger':{'environment':{m.KEY:'false','PHARA_MESSENGER_CHANNEL_INFO_ENABLED':'true','PHARA_OPTIONAL_DELIVERY':'false'}}}};new=copy.deepcopy(old);new['services']['messenger']['environment'][m.KEY]='true';m.render_pair(old,new);bad=copy.deepcopy(new);bad['services']['messenger']['environment']['PHARA_OPTIONAL_DELIVERY']='true'
  with self.assertRaises(m.Refused):m.render_pair(old,bad)
  prior={'release':manifest['baseRelease'],'schema':manifest['schema'],'sources':manifest['oldSourceMap'],'anchors':{'app':{'id':'a'*64},'messenger':{'id':'b'*64,'image':'x'},'livekit':{'id':'c'*64}},'network':{'members':['a'*64,'b'*64],'id':'unchanged'},'voiceSHA':'unchanged'}
  target=copy.deepcopy(prior);target['sources']=manifest['newSourceMap'];target['anchors']['messenger']['id']='d'*64;target['network']['members']=['a'*64,'d'*64];m.reanchor(prior,target,manifest,True,True)
  for changed in ('voiceSHA','network','anchors','release'):
   broken=copy.deepcopy(target);broken[changed]='tamper'
   with self.assertRaises((m.Refused,TypeError)):m.reanchor(prior,broken,manifest,True,True)
  rollback=copy.deepcopy(target);rollback['anchors']['messenger']['id']='e'*64;rollback['network']['members']=['a'*64,'e'*64];m.reanchor(target,rollback,manifest,False,True)
if __name__=='__main__':unittest.main()
