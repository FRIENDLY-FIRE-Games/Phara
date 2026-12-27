"""Pure shell policy tests: replace adb with a fixed result, never use a device."""
import os,pathlib,re,subprocess,unittest

SOURCE=pathlib.Path(__file__).with_name('rehearsal-emulator.sh').read_text(encoding='utf-8')
GATE=re.search(r'^require_system_ca_path\(\)\{\n[\s\S]+?^\}',SOURCE,re.M).group()
BASH=os.environ.get('PHARA_TEST_BASH','bash')

class SystemCAGate(unittest.TestCase):
    def run_gate(self,state,exit_code=0):
        env={**os.environ,'PHARA_MOCK_STATE':state,'PHARA_MOCK_EXIT':str(exit_code)}
        command='set -euo pipefail\nserial=emulator-5554\nadb(){ printf "%s\\n" "$PHARA_MOCK_STATE"; return "$PHARA_MOCK_EXIT"; }\n'+GATE+'\nrequire_system_ca_path'
        return subprocess.run([BASH,'-c',command],env=env,capture_output=True,text=True,timeout=10)
    def test_only_absent_or_empty_system_fallback(self):
        for state in ('absent','empty'):
            result=self.run_gate(state); self.assertEqual(result.returncode,0); self.assertIn('app TLS still required',result.stdout)
    def test_active_apex_and_ambiguity_stop(self):
        for state in ('nonempty','unknown','','absent\nempty','arbitrary'):
            result=self.run_gate(state);self.assertNotEqual(result.returncode,0);self.assertIn('BLOCKED:',result.stderr);self.assertNotIn(state if state=='arbitrary' else 'app TLS still required',result.stdout+result.stderr)
        self.assertNotEqual(self.run_gate('absent',1).returncode,0)

if __name__=='__main__': unittest.main()
