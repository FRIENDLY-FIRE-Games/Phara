import copy,importlib.util,json,pathlib,unittest
P=pathlib.Path(__file__).with_name('messenger-ordinary-sfu-image.py');S=importlib.util.spec_from_file_location('image_pin',P);M=importlib.util.module_from_spec(S);S.loader.exec_module(M)
def raw(r):return json.dumps(r,separators=(',',':')).encode()
def fixture():
 c={'schemaVersion':2,'mediaType':'application/vnd.oci.image.manifest.v1+json','config':{'mediaType':'application/vnd.oci.image.config.v1+json','size':80,'digest':'sha256:'+'1'*64},'layers':[]};cr=raw(c);cp=M.digest(cr)
 i={'schemaVersion':2,'mediaType':'application/vnd.oci.image.index.v1+json','manifests':[{'mediaType':c['mediaType'],'digest':cp,'size':len(cr),'platform':{'os':'linux','architecture':'amd64'}}]};ir=raw(i);ip=M.digest(ir);im={'id':c['config']['digest'],'os':'linux','architecture':'amd64','repoDigests':[M.REPO+'@'+ip]};return i,c,im,ir,cr,ip,cp
class Test(unittest.TestCase):
 def test_exact_with_or_without_display_newline(self):
  _,_,im,ir,cr,ip,cp=fixture();self.assertEqual(M.verify(ir,cr,im,ip,cp),im['id']);self.assertEqual(M.verify(ir+b'\n',cr+b'\n',im,ip,cp),im['id'])
 def test_bytes_and_config_and_repo_fail_closed(self):
  _,_,im,ir,cr,ip,cp=fixture()
  for a,b,n in ((ir+b' ',cr,im),(ir,cr+b' ',im),(ir,cr,{**im,'id':'sha256:'+'2'*64}),(ir,cr,{**im,'repoDigests':[M.REPO+'@'+cp]}),(ir,cr,{**im,'architecture':'arm64'})):
   with self.assertRaises(M.Refused):M.verify(a,b,n,ip,cp)
 def test_duplicate_platform_or_wrong_child_size(self):
  i,c,im,ir,cr,ip,cp=fixture()
  for change in (lambda j:j['manifests'].append(copy.deepcopy(j['manifests'][0])),lambda j:j['manifests'][0].update(size=len(cr)+1)):
   j=copy.deepcopy(i);change(j);r=raw(j);d=M.digest(r)
   with self.assertRaises(M.Refused):M.verify(r,cr,{**im,'repoDigests':[M.REPO+'@'+d]},d,cp)
if __name__=='__main__':unittest.main()
