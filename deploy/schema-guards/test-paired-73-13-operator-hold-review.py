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
 def test_release_sticky_target_only(self):
  journal={'phase':'target-markers-committed-held','approvalSHA256':self.approval,'holdSHA256':self.plan['desiredSHA256'],'sqlStarted':True,'targetVerified':True,'commonMarkerHeld':True,'bothComponentMarkersHeld':True,'prepointVerified':True,'postpointVerified':True,'promotedControllerVerified':True};target={'schema':{'workspace':73,'messenger':13},**{k:True for k in ('actualExactScopeReady','directMembersReady','boardReady','channelInfoReady','regularVoiceReady','additionalDeliveryDisabled','caddyStopped','sameIngressIdentityAndKeys','authenticatedPrivateProbe')}}
  self.assertFalse(m.release_plan(self.plan,self.plan['desired'],journal,target)['dispatchAllowed']);self.assertRaises(m.Refused,m.release_plan,self.plan,self.plan['desired'],{**journal,'sqlStarted':False},target);self.assertRaises(m.Refused,m.release_plan,self.plan,self.plan['desired'],journal,{**target,'schema':{'workspace':73,'messenger':11}})
  for key in target:
   if key!='schema':self.assertRaises(m.Refused,m.release_plan,self.plan,self.plan['desired'],journal,{**target,key:False})
if __name__=='__main__':unittest.main()
