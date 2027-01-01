import copy,importlib.util,pathlib,unittest
spec=importlib.util.spec_from_file_location('hold',pathlib.Path(__file__).with_name('paired-73-13-operator-hold-review.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
class Hold(unittest.TestCase):
 def setUp(self):
  self.approval='a'*64;self.lan='192.168.0.101';self.ports={'7881/tcp':[{'HostIp':self.lan,'HostPort':'7881'}],'7882/udp':[{'HostIp':self.lan,'HostPort':'7882'}]};self.backend={k:True for k in ('linux','rootfulDocker','localUnixSocket','nftSupported','ipv4DNATAfterPriorityMinus310','noOtherPublicSFUBinding','tableAbsent','noForwardingBypass')};self.plan=m.plan(self.approval,self.lan,self.ports,self.backend)
 def test_exact_only(self):
  self.assertFalse(self.plan['dispatchAllowed']);self.assertEqual(m.verify_hold(self.plan,self.plan['desired']),self.plan['desiredSHA256']);self.assertNotIn('flush',self.plan['transaction']);self.assertEqual(self.plan['transaction'].count('counter drop'),2)
  for key in self.backend:
   bad={**self.backend,key:False};self.assertRaises(m.Refused,m.plan,self.approval,self.lan,self.ports,bad)
  self.assertRaises(m.Refused,m.plan,self.approval,self.lan,{**self.ports,'443/tcp':[]},self.backend)
  self.assertRaises(m.Refused,m.plan,self.approval,'0.0.0.0',self.ports,self.backend)
 def test_readback_drift_refuses(self):
  bad=copy.deepcopy(self.plan['desired']);bad['rules'][0]['destinationPort']=443;self.assertRaises(m.Refused,m.verify_hold,self.plan,bad)
  bad=copy.deepcopy(self.plan['desired']);bad['rules'].append(bad['rules'][0]);self.assertRaises(m.Refused,m.verify_hold,self.plan,bad)
 def native(self):
  d=self.plan['desired'];f=d['family'];t=d['table'];c=d['chain'];rows=[{'metainfo':{'version':'1.0.9','release_name':'test','json_schema_version':1}},{'table':{'family':f,'name':t,'handle':1}},{'chain':{'family':f,'table':t,'name':c,'handle':1,'type':'filter','hook':'prerouting','prio':-310,'policy':'accept'}}]
  def match(proto,field,value):return {'match':{'op':'==','left':{'payload':{'protocol':proto,'field':field}},'right':value}}
  for i,q in enumerate(d['rules'],2):rows.append({'rule':{'family':f,'table':t,'chain':c,'handle':i,'expr':[match('ip','daddr',q['destination']),match(q['protocol'],'dport',q['destinationPort']),{'counter':{'packets':0,'bytes':0}},{'drop':None}]}})
  return {'nftables':rows}
 def test_native_json_strict(self):
  doc=self.native();actual=m.nft_readback(self.plan,doc);doc['nftables'][3]['rule']['expr'][2]['counter']['packets']=7;self.assertEqual(actual,m.nft_readback(self.plan,doc));doc['nftables'][3]['rule']['handle']=9;self.assertNotEqual(actual['identitySHA256'],m.nft_readback(self.plan,doc)['identitySHA256'])
  for mutate in [lambda x:x['nftables'][2]['chain'].update(prio=-100),lambda x:x['nftables'][3]['rule']['expr'].append({'accept':None}),lambda x:x['nftables'][3]['rule']['expr'][0]['match'].update(right='0.0.0.0'),lambda x:x['nftables'].append(x['nftables'][3]),lambda x:x['nftables'][3]['rule'].update(comment='foreign')]:
   bad=self.native();mutate(bad);self.assertRaises(m.Refused,m.nft_readback,self.plan,bad)
 def test_release_sticky_target_only(self):
  journal={'phase':'target-markers-committed-held','approvalSHA256':self.approval,'holdSHA256':self.plan['desiredSHA256'],'sqlStarted':True,'targetVerified':True,'commonMarkerHeld':True,'bothComponentMarkersHeld':True,'prepointVerified':True,'postpointVerified':True,'promotedControllerVerified':True};target={'schema':{'workspace':73,'messenger':13},**{k:True for k in ('actualExactScopeReady','directMembersReady','boardReady','channelInfoReady','regularVoiceReady','additionalDeliveryDisabled','caddyStopped','sameIngressIdentityAndKeys','authenticatedPrivateProbe')}}
  self.assertFalse(m.release_plan(self.plan,self.plan['desired'],journal,target)['dispatchAllowed']);self.assertRaises(m.Refused,m.release_plan,self.plan,self.plan['desired'],{**journal,'sqlStarted':False},target);self.assertRaises(m.Refused,m.release_plan,self.plan,self.plan['desired'],journal,{**target,'schema':{'workspace':73,'messenger':11}})
  for key in target:
   if key!='schema':self.assertRaises(m.Refused,m.release_plan,self.plan,self.plan['desired'],journal,{**target,key:False})
if __name__=='__main__':unittest.main()
