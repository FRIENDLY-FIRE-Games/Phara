"""Synthetic pure contract tests, no command, Docker, backup or network IO."""
import importlib.util, pathlib, sys, unittest
HERE=pathlib.Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('paired_review',HERE/'paired-73-13-maintenance-review.py')
m=importlib.util.module_from_spec(spec);sys.modules[spec.name]=m;spec.loader.exec_module(m)
NOW=1798761600 # synthetic UTC 2027-01-01

def h(n):return '%064x'%n
class ReviewTest(unittest.TestCase):
    def setUp(self):
        self.source=m.load_source(HERE.parents[1]);self.plan={'oldRelease':h(1),'oldImage':'sha256:'+h(2),'targetRelease':h(3),'targetImage':'sha256:'+h(4),'sourceSHA256':m.SOURCE_SHA,'scopeSHA256':h(5),'incarnationSHA256':h(6),'immutableAnchorsSHA256':h(7),'privateConfigurationSHA256':h(8),'activeFlagsSHA256':m.sha(m.canonical(m.FLAGS)),'expiresAt':NOW+3600}
    def checks(self,phase):return {n:self.source['checks'][n] for n in self.source[phase]}
    def obs(self,target=False):
        schema=m.TARGET if target else m.OLD;prefix='target' if target else 'old'
        return {'release':self.plan[prefix+'Release'],'image':self.plan[prefix+'Image'],'schema':schema,'scopeSHA256':h(5),'incarnationSHA256':h(6),'immutableAnchorsSHA256':h(7),'privateConfigurationSHA256':h(8),'flags':dict(m.FLAGS),'presenceReadySchema':schema,'boardReady':True,'channelInfoReady':True,'voiceReady':True,'roleScopeVerified':True,'originalLockHeld':True,'additionalDeliveryDisabled':True}
    def begin(self):return m.begin(self.source,self.plan,m.sha(m.canonical(self.plan)),NOW,self.checks('oldChecks'),self.obs())
    def receipts(self,which):
        status={};restored={};schema=m.OLD if which=='old' else m.TARGET
        for i,k in enumerate(m.KINDS,1):
            at=NOW+(20 if which=='old' else 120)+i
            point=m.datetime.fromtimestamp(at,m.timezone.utc).strftime('%Y%m%dT%H%M%SZ')+'-%012x'%i
            status[k]={'format':1,'service':k,'point':point,'schema':schema[k],'postgresMajor':17,'ciphertextSHA256':h(10+i),'authenticatedMarkerSHA256':h(20+i),'helperStackSHA256':self.source['backupStacks'][which][k],'scopeSHA256':h(5)}
            restored[k]={**status[k],'isolatedRestoreVerified':True,'restoreProjectSHA256':h(30+i),'verifiedAt':at+5}
        return status,restored
    def stopped(self):return m.quiesce(self.begin(),NOW+10,self.checks('oldChecks'),self.source,True)
    def bind(self,t,status,restored):
        approval=m.sha(m.canonical({'planSHA256':m.sha(m.canonical(t.plan)),'pairSHA256':m.sha(m.canonical(status)),'restoreSHA256':m.sha(m.canonical(restored))}))
        return m.bind_prepoint(t,self.source,status,restored,NOW+60,approval,True,True)
    def test_exact_positive_and_no_old_after_sql(self):
        t=self.stopped();s,r=self.receipts('old');t=self.bind(t,s,r)
        t=m.before_sql(t,NOW+61,True,self.checks('oldChecks'),self.source)
        self.assertEqual(m.recovery_choice(m.failure(t),m.OLD,True),'explicit-paired-database-recovery-review')
        t=m.target_catalogue(t,self.source,self.checks('targetChecks'),self.checks('intermediateMessengerChecks'),True)
        self.assertEqual(m.recovery_choice(m.failure(t),m.TARGET,True),'explicit-target-only-combined-recovery-review')
        s,r=self.receipts('target');t=m.bind_postpoint(t,self.source,s,r,NOW+150,NOW+100,True,True)
        self.assertEqual(m.complete(t,self.obs(True)).phase,'complete')
    def test_refuses_missing_approval_old_health_and_scope(self):
        obs=self.obs();obs['flags']['PHARA_PRESENCE_MEMBERS_ENABLED']='0'
        for bad in (obs,{**self.obs(),'presenceReadySchema':m.TARGET},{**self.obs(),'voiceReady':False},{**self.obs(),'scopeSHA256':h(99)}):
            with self.assertRaises(m.Refused):m.begin(self.source,self.plan,m.sha(m.canonical(self.plan)),NOW,self.checks('oldChecks'),bad)
        with self.assertRaises(m.Refused):m.begin(self.source,self.plan,h(99),NOW,self.checks('oldChecks'),self.obs())
    def test_plan_cannot_drift_after_approval(self):
        t=self.begin();t.plan['scopeSHA256']=h(99)
        with self.assertRaises(m.Refused):m.quiesce(t,NOW+10,self.checks('oldChecks'),self.source,True)
    def test_refuses_wrong_pair_restore_barrier_and_expiry(self):
        t=self.stopped()
        for field,value in [('schema',13),('scopeSHA256',h(99)),('helperStackSHA256',h(99)),('postgresMajor',18),('point','20261231T230000Z-000000000001')]:
            s,r=self.receipts('old');s['messenger'][field]=value;r['messenger'][field]=value
            with self.assertRaises(m.Refused):self.bind(t,s,r)
        s,r=self.receipts('old');r['messenger']['restoreProjectSHA256']=r['workspace']['restoreProjectSHA256']
        with self.assertRaises(m.Refused):self.bind(t,s,r)
        s,r=self.receipts('old');r['messenger']['isolatedRestoreVerified']=False
        with self.assertRaises(m.Refused):self.bind(t,s,r)
        s,r=self.receipts('old');t=self.bind(t,s,r)
        for now,barrier in ((NOW+3601,True),(NOW+61,False)):
            with self.assertRaises(m.Refused):m.before_sql(t,now,barrier,self.checks('oldChecks'),self.source)
    def test_refuses_catalogue_mix_and_target_publication_without_recovery(self):
        t=self.stopped();s,r=self.receipts('old');t=self.bind(t,s,r);t=m.before_sql(t,NOW+61,True,self.checks('oldChecks'),self.source)
        bad=self.checks('targetChecks');bad['internal/schema13/sql/messenger-catalog13.query']=h(77)
        with self.assertRaises(m.Refused):m.target_catalogue(t,self.source,bad,self.checks('intermediateMessengerChecks'),True)
        t=m.target_catalogue(t,self.source,self.checks('targetChecks'),self.checks('intermediateMessengerChecks'),True)
        with self.assertRaises(m.Refused):m.complete(t,self.obs(True))
        s,r=self.receipts('target');t=m.bind_postpoint(t,self.source,s,r,NOW+150,NOW+100,True,True)
        for bad in ({**self.obs(True),'presenceReadySchema':m.OLD},{**self.obs(True),'privateConfigurationSHA256':h(99)},{**self.obs(True),'additionalDeliveryDisabled':False}):
            with self.assertRaises(m.Refused):m.complete(t,bad)

if __name__=='__main__':unittest.main()
