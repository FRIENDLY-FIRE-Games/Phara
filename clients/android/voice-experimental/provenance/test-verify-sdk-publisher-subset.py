import copy,importlib.util,pathlib,unittest,io,json,contextlib,urllib.request,urllib.error
from unittest.mock import patch
spec=importlib.util.spec_from_file_location('sdkproof',pathlib.Path(__file__).with_name('verify-sdk-publisher-subset.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
class Tests(unittest.TestCase):
    def test_exact_manifest_and_scope(self):
        x=m.load_manifest();self.assertEqual(len(x['artifacts']),55);self.assertEqual(len(x['directMavenLegacy']),2);self.assertEqual(len(x['directGoogleLegacy']),3)
        self.assertEqual(len(x['keys']),12);self.assertEqual(sum(r['size'] for r in x['artifacts']),117539556)
    def test_fail_closed_scope(self):
        x=m.load_manifest()
        for mutate in (lambda y:y['artifacts'][0].update(hashAlgorithm=2),lambda y:y['artifacts'][0].update(url='https://example.com/a.jar'),lambda y:y['artifacts'][0].update(group='unreviewed'),lambda y:y['keys'][next(iter(y['keys']))].update(primary='0'*40),lambda y:y['directMavenLegacy'][0].update(reason='signature-verified'),lambda y:y['directGoogleLegacy'][0].update(size=999999),lambda y:y['artifacts'].append(y['artifacts'][0]),lambda y:y['directMavenLegacy'][0].update(url='https://repo.maven.apache.org/other.jar')):
            y=copy.deepcopy(x);mutate(y)
            with self.assertRaises(ValueError):m.validate(y)
    def test_redirect_diagnostic_is_redacted_and_fail_closed(self):
        x=m.load_manifest();row=x['artifacts'][0];url=row['url'];req=urllib.request.Request(url)
        handler=m.source.NoRedirect()
        targets=[(url+'?secret-query=credential#hidden',True,True,'repo.maven.apache.org','https'),('https://username:secret-password@unknown-secret-host.invalid/private-secret-path?secret-token=value',False,False,'other','https'),('http://repo1.maven.org/other-path?secret-value=1',False,False,'repo1.maven.org','http')]
        for target,same_host,same_path,host,scheme in targets:
            callback=lambda:handler.redirect_request(req,None,302,'untrusted-message',{'Location':target,'X-Secret':'hidden-secret'},target)
            with contextlib.redirect_stdout(io.StringIO()) as out, self.assertRaisesRegex(ValueError,'canonical artifact redirect rejected'):
                m.reviewed_fetch(row,0,'artifact',callback)
            text=out.getvalue();self.assertTrue(text.startswith('SDK_PROOF_REDIRECT '));data=json.loads(text.removeprefix('SDK_PROOF_REDIRECT '))
            self.assertEqual(data,{'row':0,'coordinate':':'.join(row[k] for k in ('group','name','version','file')),'phase':'artifact','httpStatus':302,'destinationScheme':scheme,'destinationHost':host,'sameScheme':scheme=='https','sameHost':same_host,'samePath':same_path})
            for private in ('secret-query','credential','hidden','username','secret-password','unknown-secret-host','private-secret-path','secret-token','other-path','untrusted-message','X-Secret'):
                self.assertNotIn(private,text)
        # An ordinary HTTP error also avoids the untrusted message, URL and headers.
        def fail():raise urllib.error.HTTPError(url+'?secret=1',503,'opaque secret message',{'X-Secret':'value'},None)
        with contextlib.redirect_stdout(io.StringIO()) as out, self.assertRaisesRegex(ValueError,'canonical artifact HTTP failure'):
            m.reviewed_fetch(row,0,'signature',fail)
        self.assertEqual(json.loads(out.getvalue().removeprefix('SDK_PROOF_HTTP_FAILURE '))['httpStatus'],503)
        self.assertNotIn('secret',out.getvalue());self.assertNotIn('https://',out.getvalue())

    def test_local_binary_proof_rejected(self):
        with patch.dict(m.os.environ,{'RUNNER_ENVIRONMENT':'self-hosted'}):
            with self.assertRaises(ValueError):m.proof(m.load_manifest(),pathlib.Path('never-written.json'))
if __name__=='__main__':unittest.main()
