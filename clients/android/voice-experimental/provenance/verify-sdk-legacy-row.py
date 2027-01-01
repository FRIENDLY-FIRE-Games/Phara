#!/usr/bin/env python3
"""Verify one fixed legacy direct row, carrying actual prior signatures."""
import hashlib
import importlib.util
import json
import os
import pathlib
import sys
import tempfile

ROOT=pathlib.Path(__file__).resolve().parent
SPEC=importlib.util.spec_from_file_location('complement',ROOT/'verify-sdk-complement.py')
c=importlib.util.module_from_spec(SPEC);SPEC.loader.exec_module(c)
m=c.m
require=m.require
SHARDS={'first':('3d05cffa6f9737bc0237bb853ae08086f27e3523419c7e06bcee64fb4899fab3',range(0,19)),
        'middle':('e0445eed6ee321ab552a8a29c3f1a10c2fb18b52e82b513910c3560da423daf8',range(19,38)),
        'last':('483c8298f3ce8198931a213de4cdd090aacd7f0947ab5769d7b68d2010d9369a',range(38,55))}
ROWS={'google-0':('directGoogleLegacy',0),'google-1':('directGoogleLegacy',1),'google-2':('directGoogleLegacy',2),'maven-0':('directMavenLegacy',0),'maven-1':('directMavenLegacy',1)}
def signed_proofs(manifest,prior,root=ROOT/'pinned-sdk-signatures'):
    require({x.name for x in root.iterdir()}=={k+'.json' for k in SHARDS},'unexpected preserved signature evidence')
    received=[]
    for shard,(pin,indices) in SHARDS.items():
        path=root/(shard+'.json');require(path.is_file() and not path.is_symlink() and 0<path.stat().st_size<=65536,'invalid signature proof file')
        data=path.read_bytes();require(hashlib.sha256(data).hexdigest()==pin,'preserved signature proof hash mismatch')
        doc=json.loads(data)
        require(doc['schema']==1 and doc['shard']==shard and doc['candidateMetadataSha256']==manifest['candidateMetadataSha256'] and doc['directGoogleLegacy']==doc['directMavenLegacy']==[],'signature evidence schema mismatch')
        require([r['index'] for r in doc['artifactProofs']]==list(indices),'incomplete signature coverage')
        for evidence in doc['artifactProofs']:
            i=evidence['index'];row=manifest['artifacts'][i];key=manifest['keys'][row['key']]
            require(all(evidence[k]==v for k,v in row.items()) and evidence['verified'] is True and evidence['primary']==key['primary'] and evidence['signer']==key['signer'] and evidence['digestAlgorithm']==row['hashAlgorithm'],'signature row differs')
            if i==25:
                require(all(evidence[k]==v for k,v in prior.items()) and evidence['reusedCompilerEvidenceArtifact']==18392192910 and evidence['reusedCompilerEvidenceRun']==53117637884,'carried compiler evidence differs')
            else:
                require('reusedCompilerEvidenceArtifact' not in evidence,'unexpected carried row')
            received.append(i)
    require(received==list(range(55)),'incomplete signed SDK coverage')

def proof(manifest,selection,output):
    m.require_compiler_hosted()
    require(selection in ROWS and not output.exists(),'unknown legacy row or output already exists')
    category,index=ROWS[selection];row=manifest[category][index]
    print('PHARA_ANDROID_SDK_LEGACY_ROW_START '+selection,flush=True)
    if category=='directGoogleLegacy':
        evidence=m.reviewed_fetch(row,index,'direct-google',lambda:m.google_proof(row))
    else:
        with tempfile.TemporaryDirectory(prefix='phara-sdk-legacy.',dir=os.environ['RUNNER_TEMP']) as d:
            path=pathlib.Path(d)/'artifact.jar'
            m.reviewed_fetch(row,index,'direct-maven',lambda:m.source.fetch(row['url'],path,row['sha256'],size=row['size'],sha512=row['sha512'],cap=row['size']))
        evidence={**row,'officialDirectBytesVerified':True,'publisherSignatureVerified':False}
    require(all(evidence[k]==v for k,v in row.items()) and evidence['officialDirectBytesVerified'] is True and evidence['publisherSignatureVerified'] is False,'unexpected direct evidence')
    with output.open('x') as out:
        json.dump({'schema':1,'row':selection,'candidateMetadataSha256':manifest['candidateMetadataSha256'],'evidence':evidence},out,sort_keys=True,indent=2);out.write('\n')
    print('PHARA_ANDROID_SDK_LEGACY_ROW_PASS '+selection)

if __name__=='__main__':
    try:
        manifest=m.load_manifest()
        prior=c.validated(manifest,c.read_pinned())
        signed_proofs(manifest,prior)
        if sys.argv[1:]==['--validate-only']:
            print('PHARA_ANDROID_SDK_ALL_55_SIGNED_ROWS_PRESERVED')
        else:
            require(len(sys.argv)==3,'exact evidence path and legacy row required')
            proof(manifest,sys.argv[2],pathlib.Path(sys.argv[1]))
    except ValueError as error:
        # Only exact internal known reason constants, never exception contents.
        reason={'proof content length mismatch':'LENGTH_REFUSED','proof size cap':'SIZE_REFUSED',
                'proof digest/size mismatch':'DIGEST_OR_SIZE_REFUSED','unexpected proof response':'RESPONSE_REFUSED',
                'canonical artifact redirect rejected':'REDIRECT_REFUSED','canonical artifact HTTP failure':'HTTP_REFUSED',
                'Google legacy proof rejected':'GOOGLE_LEGACY_REFUSED'}.get(str(error),'VALIDATION_REFUSED')
        print('PHARA_ANDROID_SDK_LEGACY_REFUSED '+reason,file=sys.stderr)
        sys.exit(1)
    except Exception:
        print('PHARA_ANDROID_SDK_LEGACY_REFUSED TRANSPORT_OR_LOCAL_REFUSED',file=sys.stderr)
        sys.exit(1)
