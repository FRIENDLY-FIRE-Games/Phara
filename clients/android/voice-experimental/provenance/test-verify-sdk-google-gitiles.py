import base64,hashlib,importlib.util,io,json,pathlib,unittest
spec=importlib.util.spec_from_file_location('gitiles',pathlib.Path(__file__).with_name('verify-sdk-google-gitiles.py'))
g=importlib.util.module_from_spec(spec);spec.loader.exec_module(g)
class Tests(unittest.TestCase):
    def test_exact_prior_evidence(self):
        manifest=g.m.load_manifest();prior=g.v.c.validated(manifest,g.v.c.read_pinned())
        g.v.signed_proofs(manifest,prior);g.maven_proofs(manifest)
        self.assertEqual(len(g.PINS),3)
    def test_exact_original_hashes_and_git_blob(self):
        raw=b'synthetic public bytes';r={'size':len(raw),'publisherSha1':hashlib.sha1(raw).hexdigest(),'sha256':hashlib.sha256(raw).hexdigest(),'sha512':hashlib.sha512(raw).hexdigest()}
        self.assertEqual(g.decode_text(base64.b64encode(raw),len(raw)),raw)
        self.assertEqual(g.decode_text(base64.b64encode(raw)+b'\n',len(raw)),raw)
        g.verify_content(raw,r,g.blob_id(raw))
        for bad in (base64.b64encode(raw)+b'junk',b'!!',base64.b64encode(raw)+b'\n\n'):
            with self.assertRaises((ValueError,TypeError)):g.decode_text(bad,len(raw))
        with self.assertRaises(ValueError):g.verify_content(raw+b'x',r,g.blob_id(raw))
        with self.assertRaises(ValueError):g.verify_content(raw,r,'f'*40)
        for key in ('sha256','sha512','publisherSha1'):
            with self.assertRaises(ValueError):g.verify_content(raw,{**r,key:'f'*len(r[key])},g.blob_id(raw))
    def test_fixed_tree_and_bounded_response(self):
        path,tree,blob,side=g.PINS[0];file=path.rsplit('/',1)[1]
        entries=[{'name':file,'id':blob,'mode':33188,'type':'blob'},{'name':file+'.sha1','id':side,'mode':33188,'type':'blob'}]
        data=b")]}'\n"+json.dumps({'id':tree,'entries':entries}).encode()
        g.validate_tree(data,tree,file,blob,side)
        with self.assertRaises(ValueError):g.validate_tree(data,'f'*40,file,blob,side)
        with self.assertRaises(ValueError):g.validate_tree(data,tree,file,'f'*40,side)
        url=g.BASE+path+'?format=TEXT'
        class Response(io.BytesIO):
            def __init__(self,length,data):
                super().__init__(data); self.status=200;self.headers={'Content-Type':'text/plain; charset=utf-8','Content-Length':str(length)};self.reads=0
            def geturl(self):return url
            def read(self,*args):self.reads+=1;return super().read(*args)
        class Opener:
            def __init__(self,r):self.r=r
            def open(self,req,timeout):
                assert req.full_url==url
                return self.r
        good=Response(4,b'YQ==')
        self.assertEqual(g.bounded_read(url,6,'text/plain',Opener(good)),b'YQ==')
        bad=Response(7,b'secret body')
        with self.assertRaises(ValueError):g.bounded_read(url,6,'text/plain',Opener(bad))
        self.assertEqual(bad.reads,0)
        with self.assertRaises(ValueError):g.bounded_read('https://example.com/',6,'text/plain',Opener(good))
if __name__=='__main__':unittest.main()
