import copy,importlib.util,pathlib,unittest,io,json,contextlib,urllib.request,urllib.error,hashlib,tempfile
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

    def test_exact_compiler_row_routing_only(self):
        rows=m.load_manifest()['artifacts'];dest=pathlib.Path('synthetic-never-written.jar')
        with patch.object(m,'_fetch_exact_ranges') as ranges, patch.object(m.source,'fetch') as ordinary:
            for i,row in enumerate(rows):m.fetch_artifact(row,i,dest)
            self.assertEqual(ordinary.call_count,54)
            ranges.assert_called_once_with(m.COMPILER_TRANSPORT_URL,dest,m.COMPILER_SIZE,m.COMPILER_SHA256,m.COMPILER_SHA512,m.COMPILER_ETAG,m.COMPILER_CHUNK)
        row=rows[25]
        for mutate in (lambda r:r.update(url='https://repo1.maven.org/maven2/other.jar'),lambda r:r.update(size=1),lambda r:r.update(sha256='0'*64),lambda r:r.update(sha512='0'*128),lambda r:r.update(file='another.jar'),lambda r:r.update(signatureSha256='0'*64)):
            bad=copy.deepcopy(row);mutate(bad)
            with patch.object(m,'_fetch_exact_ranges') as ranges,self.assertRaises(ValueError):m.fetch_compiler_range(bad,25,dest)
            ranges.assert_not_called()
        with patch.object(m,'_fetch_exact_ranges') as ranges,self.assertRaises(ValueError):m.fetch_compiler_range(row,24,dest)
        ranges.assert_not_called()
        for bad_url in ('http://repo1.maven.org/maven2/other.jar','https://repo1.maven.org/maven2/other.jar',m.COMPILER_TRANSPORT_URL+'?extra=1','https://other.invalid'+m.urllib.parse.urlsplit(m.COMPILER_URL).path):
            with patch.object(m,'COMPILER_TRANSPORT_URL',bad_url),patch.object(m,'_fetch_exact_ranges') as ranges,self.assertRaises(ValueError):m.fetch_compiler_range(row,25,dest)
            ranges.assert_not_called()
        self.assertEqual(m.urllib.parse.urlsplit(m.COMPILER_TRANSPORT_URL).path,m.urllib.parse.urlsplit(m.COMPILER_URL).path)

    def test_strict_ordered_ranges_cleanup_and_digest(self):
        data=b'abcdefghijklmnopq';size=len(data);chunk=3;url=m.COMPILER_TRANSPORT_URL;etag=m.COMPILER_ETAG
        h256=hashlib.sha256(data).hexdigest();h512=hashlib.sha512(data).hexdigest()
        class Response(io.BytesIO):
            def __init__(self,body,status,headers,url):super().__init__(body);self.status=status;self.headers=headers;self.url=url
            def geturl(self):return self.url
        class Opener:
            def __init__(self,failure=None):self.failure=failure;self.requests=[]
            def open(self,request,timeout):
                index=len(self.requests);start=index*chunk;end=min(start+chunk,size)-1;n=end-start+1
                self.requests.append((request,timeout))
                self.assert_headers(request,start,end)
                headers={'ETag':etag,'Content-Range':f'bytes {start}-{end}/{size}','Content-Length':str(n),'Content-Encoding':'identity'};body=data[start:end+1];status=206;actual_url=url
                if index==1:
                    if self.failure=='200':status=200
                    elif self.failure=='range':headers['Content-Range']=f'bytes 0-{n-1}/{size}'
                    elif self.failure=='length':headers['Content-Length']=str(n+1)
                    elif self.failure=='etag':headers['ETag']='"different"'
                    elif self.failure=='encoding':headers['Content-Encoding']='gzip'
                    elif self.failure=='short':body=body[:-1]
                    elif self.failure=='long':body+=b'X'
                    elif self.failure=='digest':body=b'X'+body[1:]
                    elif self.failure=='url':actual_url='https://example.test/other'
                    elif self.failure=='redirect':raise m.source.ProofRedirect(url,'https://other.invalid/private',302)
                return Response(body,status,headers,actual_url)
            def assert_headers(self,request,start,end):
                assert request.get_method()=='GET' and request.full_url==url and request.get_header('Range')==f'bytes={start}-{end}' and request.get_header('If-range')==etag and request.get_header('Accept-encoding')=='identity'
        with tempfile.TemporaryDirectory() as temp:
            dest=pathlib.Path(temp)/'fixture.jar';opener=Opener()
            with patch.object(m.urllib.request,'build_opener',return_value=opener):m._fetch_exact_ranges(url,dest,size,h256,h512,etag,chunk)
            self.assertEqual(dest.read_bytes(),data);self.assertEqual(len(opener.requests),6);dest.unlink()
            for failure in ('200','range','length','etag','encoding','short','long','digest','url','redirect'):
                opener=Opener(failure)
                with patch.object(m.urllib.request,'build_opener',return_value=opener),self.assertRaises(ValueError):m._fetch_exact_ranges(url,dest,size,h256,h512,etag,chunk)
                self.assertFalse(dest.exists());self.assertEqual(len(opener.requests),6 if failure=='digest' else 2)
            for wrong256,wrong512 in (('0'*64,h512),(h256,'0'*128)):
                opener=Opener()
                with patch.object(m.urllib.request,'build_opener',return_value=opener),self.assertRaisesRegex(ValueError,'digest/size mismatch'):m._fetch_exact_ranges(url,dest,size,wrong256,wrong512,etag,chunk)
                self.assertFalse(dest.exists());self.assertEqual(len(opener.requests),6)
            dest.write_bytes(b'pre-existing');opener=Opener()
            with patch.object(m.urllib.request,'build_opener',return_value=opener),self.assertRaises(FileExistsError):m._fetch_exact_ranges(url,dest,size,h256,h512,etag,chunk)
            self.assertEqual(dest.read_bytes(),b'pre-existing');self.assertEqual(opener.requests,[])

    def test_local_binary_proof_rejected(self):
        with patch.dict(m.os.environ,{'RUNNER_ENVIRONMENT':'self-hosted'}):
            with self.assertRaises(ValueError):m.proof(m.load_manifest(),pathlib.Path('never-written.json'))
if __name__=='__main__':unittest.main()
