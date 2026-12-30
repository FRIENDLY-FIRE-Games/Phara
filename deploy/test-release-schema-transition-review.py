import importlib.util,pathlib,sys,unittest
spec=importlib.util.spec_from_file_location('schema_transition',pathlib.Path(__file__).with_name('release-schema-transition-review.py'))
m=importlib.util.module_from_spec(spec);sys.modules[spec.name]=m;spec.loader.exec_module(m)

def fixture(target=None):
    old={'workspace':69,'messenger':9};target=target or {'workspace':72,'messenger':10}
    steps=[{'kind':k,'version':v,'sqlSHA256':'a'*64,'catalogSHA256':'b'*64,'aclSHA256':'c'*64,'backupCompatibilitySHA256':'d'*64} for k in m.KINDS for v in range(old[k]+1,target[k]+1)]
    r={'oldRelease':'1'*64,'oldImage':'sha256:'+'2'*64,'targetRelease':'3'*64,'targetImage':'sha256:'+'4'*64,'oldSchema':old,'targetSchema':target,'migrationManifestSHA256':m.digest(m.canonical(steps)),'backupPairSHA256':'5'*64,'recoveryProofSHA256':'6'*64,'expiresAt':200}
    kwargs={'source_pin':target,'source_manifest':steps,'verified_pair_sha':'5'*64,'verified_recovery_sha':'6'*64,'approved_plan_sha':m.digest(m.canonical(r)),'now':100}
    return r,kwargs
class Transition(unittest.TestCase):
    def begin(self,target=None):
        r,k=fixture(target);return m.Transaction(m.validate(r,**k))
    def test_multi_pair_and_manifest(self):
        for target in ({'workspace':70,'messenger':9},{'workspace':69,'messenger':10},{'workspace':72,'messenger':10}):
            self.assertEqual(self.begin(target).plan.target_pin,m.pin(target))
        r,k=fixture()
        for change in ('approval','backup','restore','missing-step','wrong-target','expired'):
            a=dict(k)
            if change=='approval':a['approved_plan_sha']='7'*64
            elif change=='backup':a['verified_pair_sha']='7'*64
            elif change=='restore':a['verified_recovery_sha']='7'*64
            elif change=='missing-step':a['source_manifest']=a['source_manifest'][:-1]
            elif change=='wrong-target':a['source_pin']={'workspace':71,'messenger':10}
            elif change=='expired':a['now']=201
            with self.assertRaises(m.Refused):m.validate(r,**a)
    def test_order_and_no_cross_version_old_rollback(self):
        tx=self.begin();old={'workspace':69,'messenger':9};new={'workspace':72,'messenger':10}
        with self.assertRaises(m.Refused):m.advance(tx,m.Event.BEFORE_FIRST_SQL,100)
        t=m.advance(tx,m.Event.PRESTOP_REVERIFIED,100)
        t=m.advance(t,m.Event.VOICE_AND_WRITERS_DRAINED,100)
        f=m.advance(t,m.Event.FAILURE,100)
        self.assertEqual(m.recovery_choice(f,actual_schema=old,old_catalog_acl_verified=True),'old-text-only')
        t=m.advance(t,m.Event.BEFORE_FIRST_SQL,100);f=m.advance(t,m.Event.FAILURE,100)
        self.assertEqual(m.recovery_choice(f,actual_schema=old,old_catalog_acl_verified=True),'approved-database-recovery-required')
        self.assertEqual(m.recovery_choice(f,actual_schema=new,target_catalog_acl_verified=True),'approved-database-recovery-required')
        t=m.advance(t,m.Event.TARGET_CATALOG_ACL_LEDGER_VERIFIED,220);f=m.advance(t,m.Event.FAILURE,220)
        self.assertEqual(m.recovery_choice(f,actual_schema=new,target_catalog_acl_verified=True),'target-text-only')
        self.assertEqual(m.recovery_choice(f,actual_schema=old,old_catalog_acl_verified=True),'approved-database-recovery-required')
        t=m.advance(t,m.Event.TARGET_TEXT_AND_POST_RECOVERY_VERIFIED,220)
        self.assertEqual(m.advance(t,m.Event.TARGET_VOICE_RESTORED,220).phase,m.Phase.VOICE_RESTORED)
if __name__=='__main__':unittest.main()
