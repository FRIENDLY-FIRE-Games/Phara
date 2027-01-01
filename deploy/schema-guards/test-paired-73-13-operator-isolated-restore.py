import importlib.util,pathlib,unittest
spec=importlib.util.spec_from_file_location('restore',pathlib.Path(__file__).with_name('paired-73-13-operator-isolated-restore.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
class Test(unittest.TestCase):
 def test_exact_paged_fingerprints_and_retirement(self):
  x=m.Restore.__new__(m.Restore);rels=['r|a'+str(i) for i in range(25)]+['r|phara_web_sessions','S|z_seq'];calls=[]
  def query(sql):
   calls.append(sql)
   if 'LIMIT 12 OFFSET ' in sql:
    offset=int(sql.split('OFFSET ')[1].rstrip(';'));return '\n'.join(rels[offset:offset+12])
   return sql
  durable=x.fingerprint(query,'workspace');self.assertEqual(sum('LIMIT 12' in q for q in calls),3);self.assertFalse(any('FROM public."phara_web_sessions"' in q for q in calls));calls.clear();self.assertNotEqual(durable,x.fingerprint(query,'workspace',True));self.assertTrue(any('FROM public."phara_web_sessions"' in q for q in calls))
 def test_duplicate_inventory_refuses(self):
  x=m.Restore.__new__(m.Restore);self.assertRaises(m.Refused,x.fingerprint,lambda _: 'r|a\nr|a','workspace')
 def test_keeper_overrides_inherited_pg_volume(self):
  keep={'Type':'volume','Name':'fixture-data','Destination':'/keep','RW':False};opts={m.KEEPER_PG_VOLUME:m.KEEPER_TMPFS};self.assertTrue(m.keeper_mounts_ok([keep],opts,'fixture-data'));self.assertTrue(m.keeper_mounts_ok([keep,{'Type':'tmpfs','Destination':m.KEEPER_PG_VOLUME}],opts,'fixture-data'));self.assertRaises(m.Refused,m.keeper_mounts_ok,[keep,{'Type':'volume','Destination':m.KEEPER_PG_VOLUME}],opts,'fixture-data');self.assertRaises(m.Refused,m.keeper_mounts_ok,[keep],{},'fixture-data');self.assertRaises(m.Refused,m.keeper_mounts_ok,[{**keep,'RW':True}],opts,'fixture-data')
if __name__=='__main__':unittest.main()
