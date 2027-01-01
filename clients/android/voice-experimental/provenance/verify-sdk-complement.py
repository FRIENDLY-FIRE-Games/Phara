#!/usr/bin/env python3
"""Complementary official SDK dependency proof; row25 is already verified.
Never activates Gradle verification metadata, installs SDKs, or executes bytes.
"""
import hashlib
import importlib.util
import json
import os
import pathlib
import sys
import tempfile
import xml.etree.ElementTree as ET

ROOT=pathlib.Path(__file__).resolve().parent
SPEC=importlib.util.spec_from_file_location('sdkproof',ROOT/'verify-sdk-publisher-subset.py')
m=importlib.util.module_from_spec(SPEC);SPEC.loader.exec_module(m)
require=m.require
PINNED=ROOT/'pinned-sdk-inventory'
PINS={
    'compiler-evidence.json':'78733040ba530ad6c70b9160cd82321d696107570fc14aed9f6cad956a4a2074',
    'sdk-verification-metadata.xml':'5d4d1f3f92e74c9178db1997316045c9bb42ce98ba6f053c7a41029108d5580b',
    'sdk-gradle.lockfile':'c28ed020b69137f4828c56f8725f3b504c67a3f774a22f03ddc31940fcbd105c',
    'source-audioswitch.reviewed.sha256':'3bee6ab2514c6d0d5db87630af3ab775eeb7bef57f0f2e985dd3615a69ff5b18',
    'source-toolchain.reviewed.sha256':'1fee8bf17890004b082d1b702babbcd6283f07fc7da9d45ca96eaf056ed8bca3'
}
def read_pinned(root=PINNED):
    require({x.name for x in root.iterdir()}==set(PINS),'unexpected preserved inventory')
    files={}
    for name,pin in PINS.items():
        path=root/name
        require(path.is_file() and not path.is_symlink() and 0<path.stat().st_size<=1048576,'invalid preserved evidence file')
        data=path.read_bytes()
        require(hashlib.sha256(data).hexdigest()==pin,'preserved evidence hash mismatch')
        files[name]=data
    return files

def validated(manifest,files):
    index=m.COMPILER_INDEX
    require(index==25 and len(manifest['artifacts'])==55,'unexpected compiler index')
    row=manifest['artifacts'][index]
    evidence=json.loads(files['compiler-evidence.json'])
    require(set(evidence)==set(row)|{'candidateMetadataSha256','digestAlgorithm','primary','publisherAssetID','publisherReleaseID','signatureTimestamp','signer','verified'},'unexpected prior compiler evidence schema')
    key=manifest['keys']['kotlin']
    require(all(evidence[k]==v for k,v in row.items()) and evidence['candidateMetadataSha256']==manifest['candidateMetadataSha256'] and
            evidence['publisherAssetID']==598692328 and evidence['publisherReleaseID']==283076216 and evidence['verified'] is True and
            evidence['digestAlgorithm']==10 and evidence['primary']==key['primary'] and evidence['signer']==key['signer'] and evidence['signatureTimestamp']=='1770204727','prior exact compiler proof differs')
    root=ET.fromstring(files['sdk-verification-metadata.xml'])
    ns={'g':root.tag.split('}')[0][1:]}
    rows={}
    components=root.findall('.//g:component',ns)
    require(len(components)==361,'SDK inventory component count differs')
    for component in components:
        for artifact in component.findall('g:artifact',ns):
            coord=tuple(component.attrib[k] for k in ('group','name','version'))+(artifact.attrib['name'],)
            hashes=[artifact.findall('g:'+kind,ns) for kind in ('sha256','sha512')]
            require(coord not in rows and all(len(x)==1 for x in hashes),'ambiguous SDK inventory artifact')
            rows[coord]=tuple(x[0].attrib['value'] for x in hashes)
    require(len(rows)==625,'SDK inventory artifact count differs')
    for record in [*manifest['artifacts'],*manifest['directMavenLegacy'],*manifest['directGoogleLegacy']]:
        coord=tuple(record[k] for k in ('group','name','version'))+(record.get('file',record.get('artifact')),)
        require(rows.get(coord)==(record['sha256'],record['sha512']),'proof subset differs from exact SDK inventory row')
    return evidence

SHARDS={'first':range(0,19),'middle':range(19,38),'last':range(38,55),'legacy':range(0,0)}

def proof(manifest,prior,output,shard):
    m.require_compiler_hosted()
    require(shard in SHARDS and not output.exists(),'unknown shard or output not fresh')
    indices=SHARDS[shard]
    with tempfile.TemporaryDirectory(prefix='phara-sdk-complement.',dir=os.environ['RUNNER_TEMP']) as scratch:
        work=pathlib.Path(scratch)
        rings={}
        names={manifest['artifacts'][i]['key'] for i in indices if i!=m.COMPILER_INDEX}
        for name in sorted(names):
            directory,narrow=m.source.keyring(name,manifest['keys'][name],work)
            home=directory/'verify-home';home.mkdir(mode=0o700);rings[name]=(home,narrow)
        signed=[]
        for i in indices:
            row=manifest['artifacts'][i]
            if i==m.COMPILER_INDEX:
                signed.append({'index':i,**prior,'reusedCompilerEvidenceRun':53117637884,'reusedCompilerEvidenceArtifact':18392192910,'reusedCompilerEvidenceZipSha256':'362c1f9fec14220b6148d3bb578d6cf49df2d052ecc4581006ca53dc27f09660'})
                continue
            key=manifest['keys'][row['key']];home,narrow=rings[row['key']]
            artifact=work/f'artifact-{i}.jar';signature=work/f'artifact-{i}.asc'
            m.reviewed_fetch(row,i,'artifact',lambda:m.fetch_artifact(row,i,artifact))
            m.reviewed_fetch(row,i,'signature',lambda:m.source.fetch(row['url']+'.asc',signature,row['signatureSha256'],size=row['signatureSize'],cap=row['signatureSize']))
            result=m.source.command(['gpgv','--homedir',str(home),'--keyring',str(narrow),'--status-fd','1',str(signature),str(artifact)],binary=True)
            signed.append({'index':i,**row,**m.source.validate_status(result,key,row),'verified':True})
            artifact.unlink();signature.unlink()
        google=[];direct=[]
        if shard=='legacy':
            google=[m.reviewed_fetch(row,i,'direct-google',lambda:m.google_proof(row)) for i,row in enumerate(manifest['directGoogleLegacy'])]
            for i,row in enumerate(manifest['directMavenLegacy']):
                path=work/f'legacy-maven-{i}.jar'
                m.reviewed_fetch(row,i,'direct-maven',lambda:m.source.fetch(row['url'],path,row['sha256'],size=row['size'],sha512=row['sha512'],cap=row['size']))
                path.unlink()
                direct.append({**row,'officialDirectBytesVerified':True,'publisherSignatureVerified':False})
        require([e['index'] for e in signed]==list(indices) and len(google)==(3 if shard=='legacy' else 0) and len(direct)==(2 if shard=='legacy' else 0),'incomplete complement shard')
    with output.open('x') as out:
        json.dump({'schema':1,'shard':shard,'candidateMetadataSha256':manifest['candidateMetadataSha256'],'artifactProofs':signed,'directGoogleLegacy':google,'directMavenLegacy':direct},out,sort_keys=True,indent=2);out.write('\n')
    print('PHARA_ANDROID_SDK_COMPLEMENT_SHARD_PASS '+shard)
if __name__=='__main__':
    try:
        manifest=m.load_manifest()
        prior=validated(manifest,read_pinned())
        if sys.argv[1:]==['--validate-only']:
            print('PHARA_ANDROID_SDK_PINNED_INVENTORY_AND_COMPILER_PROOF_VALIDATED')
        else:
            require(len(sys.argv)==3,'exact evidence output path and shard required')
            proof(manifest,prior,pathlib.Path(sys.argv[1]),sys.argv[2])
    except Exception:
        print('Exact SDK complement proof refused; no dependency acceptance or continuation.',file=sys.stderr)
        sys.exit(1)
