import importlib.util
import pathlib
import sys
import unittest
spec=importlib.util.spec_from_file_location('release_schema_gate',pathlib.Path(__file__).with_name('release-schema-gate.py'))
m=importlib.util.module_from_spec(spec);sys.modules[spec.name]=m;spec.loader.exec_module(m)

class SchemaPin(unittest.TestCase):
    def test_exact_current_and_legacy(self):
        self.assertEqual(m.ordinary_pin(),{'workspace':75,'messenger':13})
        self.assertEqual(m.enabled_pin({}),{'workspace':69,'messenger':9})
        self.assertFalse(m.same_schema(m.enabled_pin({}),m.ordinary_pin()))
        self.assertTrue(m.same_schema(m.enabled_pin({"schema":m.ordinary_pin()}),m.ordinary_pin()))
        self.assertIn('generate_series(1,75)',m.sql('workspace'))
        self.assertIn('generate_series(1,13)',m.sql('messenger'))
        self.assertNotIn('generate_series(1,11)',m.sql('messenger'))
        self.assertNotIn('generate_series(1,72)',m.sql('workspace'))
        for pin in ({'workspace':72,'messenger':11},{'workspace':73,'messenger':13},{'workspace':74,'messenger':12},{'workspace':74,'messenger':13},{'workspace':75,'messenger':14},{'workspace':75.0,'messenger':13},{'workspace':75,'messenger':True},{'workspace':75,'messenger':13,'extra':0},{'workspace':72,'messenger':10},{'workspace':72,'messenger':12},{'workspace':71,'messenger':9},{'workspace':72,'messenger':9},{'workspace':71,'messenger':10},{'workspace':70,'messenger':9},{'workspace':69,'messenger':10},{'workspace':69,'messenger':True},{'workspace':69}):
            self.assertFalse(m.same_schema(pin,m.ordinary_pin()))
    def test_future_reviewed_pin_does_not_upgrade_old_marker(self):
        old=m.CURRENT
        try:
            # Synthetic compatibility case, not a registered migration.
            m.CURRENT={'workspace':old['workspace']+1,'messenger':old['messenger']}
            self.assertEqual(m.enabled_pin({}),m.LEGACY_ENABLED)
            self.assertFalse(m.same_schema(m.enabled_pin({}),m.ordinary_pin()))
            self.assertFalse(m.same_schema(old,m.ordinary_pin()))
            self.assertTrue(m.same_schema(m.ordinary_pin(),m.ordinary_pin()))
        finally:m.CURRENT=old
if __name__=='__main__':unittest.main()
