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

    def publisher_metadata(self):
        return {'id':283076216,'url':m.COMPILER_RELEASE_URL,'tag_name':'v2.3.10','target_commitish':'2.3.0','draft':False,'prerelease':False,'author':{'id':11723187,'login':'KotlinBuild'},'assets':[{'id':598692328,'name':m.COMPILER_FILE,'url':m.COMPILER_TRANSPORT_URL,'browser_download_url':m.COMPILER_BROWSER_URL,'state':'uploaded','content_type':'application/java-archive','size':m.COMPILER_SIZE,'digest':'sha256:'+m.COMPILER_SHA256,'uploader':{'id':32216159,'login':'woainikk'}}]}
    def test_publisher_release_exact_metadata(self):
        metadata=self.publisher_metadata();m.validate_compiler_release(metadata)
        for mutate in (lambda x:x.update(id=1),lambda x:x.update(tag_name='latest'),lambda x:x.update(draft=True),lambda x:x.update(prerelease=True),lambda x:x['author'].update(login='other'),lambda x:x['assets'][0].update(id=1),lambda x:x['assets'][0].update(size=1),lambda x:x['assets'][0].update(digest='sha256:'+'0'*64),lambda x:x['assets'][0].update(browser_download_url='https://other.invalid'),lambda x:x['assets'][0]['uploader'].update(id=1),lambda x:x['assets'].append(copy.deepcopy(x['assets'][0]))):
            bad=copy.deepcopy(metadata);mutate(bad)
            with self.assertRaises(ValueError):m.validate_compiler_release(bad)
        class Response(io.BytesIO):
            status=200
            headers={'Content-Type':'application/json; charset=utf-8','Content-Encoding':'identity'}
            def geturl(self):return m.COMPILER_RELEASE_URL
        class Opener:
            def open(self,request,timeout):
                assert request.get_method()=='GET' and request.full_url==m.COMPILER_RELEASE_URL and request.get_header('Accept')=='application/vnd.github+json' and not request.has_header('Authorization')
                return Response(json.dumps(metadata).encode())
        with patch.object(m.urllib.request,'build_opener',return_value=Opener()):m._compiler_release_metadata()
    def test_exact_compiler_row_routing_only(self):
        rows=m.load_manifest()['artifacts'];dest=pathlib.Path('synthetic-never-written.jar')
        with patch.object(m,'require_compiler_hosted'),patch.object(m,'_compiler_release_metadata') as metadata,patch.object(m,'_fetch_exact_release_asset') as asset,patch.object(m.source,'fetch') as ordinary:
            for i,row in enumerate(rows):m.fetch_artifact(row,i,dest)
            self.assertEqual(ordinary.call_count,54);metadata.assert_called_once_with()
            asset.assert_called_once_with(dest,m.COMPILER_SIZE,m.COMPILER_SHA256,m.COMPILER_SHA512)
        row=rows[25]
        for mutate in (lambda r:r.update(url='https://repo1.maven.org/maven2/other.jar'),lambda r:r.update(size=1),lambda r:r.update(sha256='0'*64),lambda r:r.update(sha512='0'*128),lambda r:r.update(file='another.jar'),lambda r:r.update(signatureSha256='0'*64)):
            bad=copy.deepcopy(row);mutate(bad)
            with patch.object(m,'require_compiler_hosted'),patch.object(m,'_compiler_release_metadata') as metadata,patch.object(m,'_fetch_exact_release_asset') as asset,self.assertRaises(ValueError):m.fetch_compiler_asset(bad,25,dest)
            metadata.assert_not_called();asset.assert_not_called()
        with patch.object(m,'require_compiler_hosted'),patch.object(m,'_compiler_release_metadata') as metadata,self.assertRaises(ValueError):m.fetch_compiler_asset(row,24,dest)
        metadata.assert_not_called()
        for bad_url in ('http://api.github.com/repos/JetBrains/kotlin/releases/assets/598692328',m.COMPILER_TRANSPORT_URL+'?extra=1','https://other.invalid/asset',m.COMPILER_TRANSPORT_URL.replace('598692328','598692329')):
            with patch.object(m,'require_compiler_hosted'),patch.object(m,'COMPILER_TRANSPORT_URL',bad_url),patch.object(m,'_compiler_release_metadata') as metadata,self.assertRaises(ValueError):m.fetch_compiler_asset(row,25,dest)
            metadata.assert_not_called()
        with patch.dict(m.os.environ,{'RUNNER_ENVIRONMENT':'self-hosted'}),patch.object(m,'_compiler_release_metadata') as metadata,self.assertRaises(ValueError):m.fetch_compiler_asset(row,25,dest)
        metadata.assert_not_called()

    def redirect_url(self):
        return 'https://release-assets.githubusercontent.com/github-production-release-asset/3432266/aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee?sp=r&sr=b&spr=https&sig=opaque%2Btest&response-content-disposition=attachment%3B%20filename%3D'+m.COMPILER_FILE
    def test_exact_single_publisher_redirect(self):
        url=self.redirect_url();self.assertTrue(m.compiler_redirect_allowed(url))
        for bad in (url.replace('https://','http://'),url.replace('release-assets.githubusercontent.com','evil.invalid'),url.replace('release-assets.githubusercontent.com','release-assets.githubusercontent.com.evil.invalid'),url.replace('release-assets.githubusercontent.com','user@release-assets.githubusercontent.com'),url.replace('release-assets.githubusercontent.com','release-assets.githubusercontent.com:443'),url.replace('/3432266/','/3432267/'),url.replace('/3432266/','/3432266/../3432266/'),url.replace('spr=https','spr=http'),url.replace('sp=r','sp=rw'),url.replace('sr=b','sr=c'),url.replace('sig=opaque%2Btest','sig=%GG'),url.replace(m.COMPILER_FILE,'other.jar'),url+'&sig=duplicate',url+'&x=%0Asecret',url+'#fragment',url.split('?')[0],'https://release-assets.githubusercontent.com/other.json?x=y'):
            self.assertFalse(m.compiler_redirect_allowed(bad),bad)
        req=urllib.request.Request(m.COMPILER_TRANSPORT_URL,headers={'Accept':'application/octet-stream','Authorization':'sentinel-not-forwarded','Cookie':'sentinel-not-forwarded'})
        handler=m.CompilerAssetRedirect();redirect=handler.redirect_request(req,None,302,'',{'Location':url},url)
        self.assertEqual(redirect.full_url,url);self.assertEqual(redirect.get_header('Accept-encoding'),'identity');self.assertFalse(redirect.has_header('Authorization'));self.assertFalse(redirect.has_header('Cookie'))
        for source_req,status,location,destination in ((req,302,url,url),(redirect,302,url,url),(req,301,url,url),(req,302,url,url.replace('3432266','3432267'))):
            with self.assertRaises(m.source.ProofRedirect):handler.redirect_request(source_req,None,status,'secret',{'Location':location},destination)
        for bad in (url.replace('/3432266/','/3432267/'),url.replace('https://','http://')):
            with self.assertRaises(m.source.ProofRedirect):m.CompilerAssetRedirect().redirect_request(req,None,302,'',{'Location':bad},bad)
        with self.assertRaises(m.source.ProofRedirect):m.CompilerAssetRedirect().redirect_request(req,None,301,'',{'Location':url},url)
        with self.assertRaises(m.source.ProofRedirect):m.CompilerAssetRedirect().redirect_request(req,None,302,'',{'Location':url+'&x=1'},url)

    def test_strict_release_stream_and_cleanup(self):
        data=b'abcdefghijklmnopq';size=len(data);h256=hashlib.sha256(data).hexdigest();h512=hashlib.sha512(data).hexdigest();url=self.redirect_url()
        class Response(io.BytesIO):
            def __init__(self,body,status,headers,url):super().__init__(body);self.status=status;self.headers=headers;self.url=url
            def geturl(self):return self.url
        class Opener:
            def __init__(self,failure=None,redirect=False):self.failure=failure;self.redirect=redirect;self.requests=[]
            def build(self,handler):self.handler=handler;return self
            def open(self,request,timeout):
                self.requests.append(request)
                assert request.get_method()=='GET' and request.full_url==m.COMPILER_TRANSPORT_URL and request.get_header('Accept')=='application/octet-stream' and request.get_header('Accept-encoding')=='identity' and not request.has_header('Authorization')
                actual_url=request.full_url
                if self.redirect:actual_url=self.handler.redirect_request(request,None,302,'',{'Location':url},url).full_url
                headers={'Content-Length':str(size),'Content-Encoding':'identity','Content-Type':'application/java-archive'};body=data;status=200
                if self.failure=='206':status=206
                elif self.failure=='length':headers['Content-Length']=str(size+1)
                elif self.failure=='encoding':headers['Content-Encoding']='gzip'
                elif self.failure=='type':headers['Content-Type']='application/json'
                elif self.failure=='short':body=body[:-1]
                elif self.failure=='long':body+=b'X'
                elif self.failure=='digest':body=b'X'+body[1:]
                elif self.failure=='url':actual_url='https://other.invalid/private'
                elif self.failure=='redirect':raise m.source.ProofRedirect(request.full_url,'https://other.invalid/private',302)
                return Response(body,status,headers,actual_url)
        with tempfile.TemporaryDirectory() as temp:
            dest=pathlib.Path(temp)/'fixture.jar'
            for redirect in (False,True):
                opener=Opener(redirect=redirect)
                with patch.object(m.urllib.request,'build_opener',side_effect=opener.build):m._fetch_exact_release_asset(dest,size,h256,h512)
                self.assertEqual(dest.read_bytes(),data);self.assertEqual(len(opener.requests),1);dest.unlink()
            for failure in ('206','length','encoding','type','short','long','digest','url','redirect'):
                opener=Opener(failure,redirect=True)
                with patch.object(m.urllib.request,'build_opener',side_effect=opener.build),self.assertRaises(ValueError):m._fetch_exact_release_asset(dest,size,h256,h512)
                self.assertFalse(dest.exists());self.assertEqual(len(opener.requests),1)
            for wrong256,wrong512 in (('0'*64,h512),(h256,'0'*128)):
                opener=Opener()
                with patch.object(m.urllib.request,'build_opener',side_effect=opener.build),self.assertRaisesRegex(ValueError,'release binary verification failed'):m._fetch_exact_release_asset(dest,size,wrong256,wrong512)
                self.assertFalse(dest.exists())
            dest.write_bytes(b'pre-existing');opener=Opener()
            with patch.object(m.urllib.request,'build_opener',side_effect=opener.build),self.assertRaises(FileExistsError):m._fetch_exact_release_asset(dest,size,h256,h512)
            self.assertEqual(dest.read_bytes(),b'pre-existing');self.assertEqual(opener.requests,[])

    def test_google_legacy_length_diagnostic_no_body_or_untrusted_fields(self):
        rows=m.load_manifest()['directGoogleLegacy']
        class Response(io.BytesIO):
            def __init__(self,row,length,media):super().__init__(b'opaque private body');self.status=200;self.url=row['url'];self.headers={'Content-Length':length,'Content-Type':media,'Content-Encoding':'identity','X-Private':'untrusted secret header'};self.reads=0
            def geturl(self):return self.url
            def read(self,*args):self.reads+=1;return super().read(*args)
        class Opener:
            def __init__(self,response):self.response=response
            def open(self,req,timeout):return self.response
        for index,row in enumerate(rows):
            for length,media,reason,announced,media_class in ((str(row['size']+8),'text/html; private=secret','length-mismatch',row['size']+8,'html'),('private-token=opaque','unknown/private-header-secret','length-invalid',None,'other'),('-1','application/octet-stream','length-mismatch',None,'archive')):
                response=Response(row,length,media)
                with patch.object(m.urllib.request,'build_opener',return_value=Opener(response)),contextlib.redirect_stdout(io.StringIO()) as out,self.assertRaisesRegex(ValueError,'Google legacy proof rejected'):
                    m.reviewed_fetch(row,index,'direct-google',lambda:m.google_proof(row))
                self.assertEqual(response.reads,0)
                text=out.getvalue();self.assertTrue(text.startswith('SDK_PROOF_LEGACY_FAILURE '))
                data=json.loads(text.removeprefix('SDK_PROOF_LEGACY_FAILURE '))
                self.assertEqual(data,{'row':index,'phase':'direct-google','coordinate':':'.join(row[k] for k in ('group','name','version'))+':'+row['artifact'],'reason':reason,'expectedLength':row['size'],'announcedLength':announced,'httpStatus':200,'sameURL':True,'contentEncoding':'identity','mediaClass':media_class,'bodyBytesRead':0})
                for private in ('private','opaque','secret','https://','token=','Content-Length','X-Private'):self.assertNotIn(private,text)
    def test_google_legacy_original_size_and_three_hashes_still_required(self):
        raw=b'synthetic digest vector';row=copy.deepcopy(m.load_manifest()['directGoogleLegacy'][0]);row.update(size=len(raw),publisherSha1=hashlib.sha1(raw).hexdigest(),sha256=hashlib.sha256(raw).hexdigest(),sha512=hashlib.sha512(raw).hexdigest())
        class Response(io.BytesIO):
            def __init__(self,body,header):super().__init__(body);self.status=200;self.headers={'Content-Type':'application/octet-stream','Content-Encoding':'identity'};self.headers.update({} if header is None else {'Content-Length':header})
            def geturl(self):return row['url']
        class Opener:
            def __init__(self,body,header):self.response=Response(body,header)
            def open(self,req,timeout):assert req.full_url==row['url'] and req.get_header('Accept-encoding')=='identity';return self.response
        for header in (None,str(len(raw))):
            with patch.object(m.urllib.request,'build_opener',return_value=Opener(raw,header)):
                result=m.google_proof(row);self.assertTrue(result['officialDirectBytesVerified']);self.assertFalse(result['publisherSignatureVerified'])
        for key in ('publisherSha1','sha256','sha512'):
            wrong=copy.deepcopy(row);wrong[key]='0'*len(wrong[key])
            with patch.object(m.urllib.request,'build_opener',return_value=Opener(raw,str(len(raw)))),self.assertRaises(m.GoogleLegacyMismatch):m.google_proof(wrong)
        for body in (raw[:-1],raw+b'x',b'X'+raw[1:]):
            with patch.object(m.urllib.request,'build_opener',return_value=Opener(body,str(len(raw)))),self.assertRaises(m.GoogleLegacyMismatch):m.google_proof(row)

    def test_local_binary_proof_rejected(self):
        with patch.dict(m.os.environ,{'RUNNER_ENVIRONMENT':'self-hosted'}):
            with self.assertRaises(ValueError):m.proof(m.load_manifest(),pathlib.Path('never-written.json'))
if __name__=='__main__':unittest.main()
