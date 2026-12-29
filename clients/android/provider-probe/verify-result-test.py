import importlib.util
import pathlib
import unittest

spec=importlib.util.spec_from_file_location("verify_result",pathlib.Path(__file__).with_name("verify-result.py"))
mod=importlib.util.module_from_spec(spec);spec.loader.exec_module(mod)
PROVIDER="Current WebView package (name, version): (com.google.android.webview, 123.0.6312.106)\n"
PASS="INSTRUMENTATION_RESULT: provider=com.google.android.webview\nINSTRUMENTATION_RESULT: version=123.0.6312.106\nINSTRUMENTATION_RESULT: phara_probe=multi-profile-supported\nINSTRUMENTATION_CODE: -1\n"

class VerifyResult(unittest.TestCase):
    def test_exact_provider_and_capability(self): self.assertEqual(mod.verify(PROVIDER,PASS),"123.0.6312.106")
    def test_negative(self):
        for value in ("unavailable","unexpected-provider","multi-profile-unsupported","profile-identity-mismatch","probe-failed"):
            with self.assertRaisesRegex(ValueError,value): mod.verify(PROVIDER,PASS.replace("multi-profile-supported",value))
    def test_identity_and_code(self):
        for provider,result in ((PROVIDER.replace("com.google.android.webview","unknown"),PASS),(PROVIDER+PROVIDER,PASS),(PROVIDER,PASS.replace("123.0.6312.106","124.0.6312.106")),(PROVIDER,PASS.replace("CODE: -1","CODE: 0")),(PROVIDER,PASS+"INSTRUMENTATION_RESULT: provider=other\n"),(PROVIDER,"")):
            with self.assertRaises(ValueError): mod.verify(provider,result)

if __name__=="__main__": unittest.main()
