import copy,importlib.util,json,os,pathlib,tempfile,unittest
from unittest.mock import patch
spec=importlib.util.spec_from_file_location('complement',pathlib.Path(__file__).with_name('verify-sdk-complement.py'))
c=importlib.util.module_from_spec(spec);spec.loader.exec_module(c)
class Tests(unittest.TestCase):
    def test_exact_pins_and_row25(self):
        manifest=c.m.load_manifest();files=c.read_pinned()
        evidence=c.validated(manifest,files)
        self.assertEqual(evidence['publisherAssetID'],598692328)
        self.assertEqual([i for indices in c.SHARDS.values() for i in indices],list(range(55)))
        for key in ('sha256','signer','verified','publisherReleaseID'):
            bad=dict(files);record=json.loads(bad['compiler-evidence.json'])
            record[key]='wrong';bad['compiler-evidence.json']=json.dumps(record).encode()
            with self.assertRaises(ValueError):c.validated(manifest,bad)
    def test_one_exact_carried_row_never_downloaded(self):
        manifest=c.m.load_manifest();prior=c.validated(manifest,c.read_pinned());seen=[]
        def ring(name,key,work):
            d=work/name;d.mkdir();return d,d/'fake-keyring'
        def fetch_artifact(row,index,dest):
            seen.append(index);dest.write_bytes(b'fixture')
        def fetch(url,dest,*args,**kwargs):dest.write_bytes(b'fixture')
        with tempfile.TemporaryDirectory() as d,patch.dict(os.environ,{'RUNNER_TEMP':d}),patch.object(c.m,'require_compiler_hosted'),patch.object(c.m.source,'keyring',ring),patch.object(c.m,'fetch_artifact',fetch_artifact),patch.object(c.m.source,'fetch',fetch),patch.object(c.m.source,'command',return_value=b'fixture'),patch.object(c.m.source,'validate_status',return_value={'digestAlgorithm':10}),patch.object(c.m,'google_proof',side_effect=lambda row:row):
            records=[]
            for shard in c.SHARDS:
                output=pathlib.Path(d)/(shard+'.json');c.proof(manifest,prior,output,shard);records.append(json.loads(output.read_text()))
            self.assertEqual(seen,[i for i in range(55) if i!=25])
            self.assertEqual([r['index'] for item in records for r in item['artifactProofs']],list(range(55)))
            self.assertEqual(records[1]['artifactProofs'][6]['reusedCompilerEvidenceArtifact'],18392192910)
            self.assertEqual(len(records[3]['directGoogleLegacy']),3)
            self.assertEqual(len(records[3]['directMavenLegacy']),2)
if __name__=='__main__':unittest.main()
