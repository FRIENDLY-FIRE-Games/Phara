#!/usr/bin/env python3
"""Exact original Google Gitiles archive proof, not a dependency substitution."""
import base64
import hashlib
import importlib.util
import json
import pathlib
import re
import sys
import urllib.request

ROOT=pathlib.Path(__file__).resolve().parent
SPEC=importlib.util.spec_from_file_location('legacy',ROOT/'verify-sdk-legacy-row.py')
v=importlib.util.module_from_spec(SPEC);SPEC.loader.exec_module(v)
m=v.m
require=m.require
COMMIT='d5d0c0ade8932afe0a3f93e3e524cd56de7037ae'
BASE='https://android.googlesource.com/platform/prebuilts/tools/+/d5d0c0ade8932afe0a3f93e3e524cd56de7037ae/common/m2/repository/'
PINS=[
 ('androidx/collection/collection/1.0.0/collection-1.0.0.jar','acb62c35cccb1ca3461494b7565042e63d37b99e','78ac06c4e4c8a549240bff8333a832f18e4f5ca9','c0232d472546cf113a3b9e82f08398e515364e6d'),
 ('androidx/interpolator/interpolator/1.0.0/interpolator-1.0.0.aar','c3c3d7e851c48e8c2d04ec68a48a7e9cb4abc9ad','bccf86f791ae97dcb4bcc1c245c86d3d73a111e9','6eac331c7502b49d20353caab6aea98a625a990f'),
 ('androidx/versionedparcelable/versionedparcelable/1.1.1/versionedparcelable-1.1.1.aar','f295bc8095c8eb97d27104ee23063f2977a0eca6','4f5acaab35817b9036d729048f85da52b5b42986','a042fa98fc5966daed3c7c027b5ea44b09814ec4')]
MAVEN_PINS=['7f7471fcb938a915265996d5df7d9cacc74d0025d34b0d55517cb6eb784df6cb','f8d64dd94923dbc0697b7483f9c2c4bda474a9826416c7a24e4c717d0dedd5bc']

def maven_proofs(manifest,root=ROOT/'pinned-sdk-legacy'):
    require({p.name for p in root.iterdir()}=={'maven-0.json','maven-1.json'},'unexpected Maven evidence files')
    for i,pin in enumerate(MAVEN_PINS):
        p=root/f'maven-{i}.json';require(p.is_file() and not p.is_symlink() and 0<p.stat().st_size<=4096,'invalid Maven evidence file')
        data=p.read_bytes();require(hashlib.sha256(data).hexdigest()==pin,'Maven evidence digest drift')
        doc=json.loads(data);row=manifest['directMavenLegacy'][i];e=doc['evidence']
        require(doc['schema']==1 and doc['row']==f'maven-{i}' and doc['candidateMetadataSha256']==manifest['candidateMetadataSha256'] and all(e[k]==val for k,val in row.items()) and e['officialDirectBytesVerified'] is True and e['publisherSignatureVerified'] is False,'Maven evidence mismatch')

def bounded_read(url,cap,mime,opener=None):
    # Fixed Google-owned commit/path only. No fallback, redirects or auth.
    allowed={BASE+p[0].rsplit('/',1)[0]+'/?format=JSON' for p in PINS}
    allowed|={BASE+p[0]+suffix for p in PINS for suffix in ('?format=TEXT','.sha1?format=TEXT')}
    require(url in allowed and 0<cap<=65536,'unexpected Gitiles request')
    if opener is None:
        opener=urllib.request.build_opener(urllib.request.ProxyHandler({}),m.source.NoRedirect())
    req=urllib.request.Request(url,headers={'Accept-Encoding':'identity','User-Agent':'Phara-hosted-public-provenance-proof'})
    with opener.open(req,timeout=30) as resp:
        require(resp.status==200 and resp.geturl()==url and resp.headers.get('Content-Encoding','identity')=='identity' and resp.headers.get('Content-Type','').split(';',1)[0].strip()==mime,'unexpected Gitiles response')
        length=resp.headers.get('Content-Length')
        require(length is None or (re.fullmatch(r'[0-9]{1,6}',length) and 0<int(length)<=cap),'unexpected Gitiles length')
        data=resp.read(cap+1)
        require(0<len(data)<=cap and (length is None or len(data)==int(length)),'Gitiles bounded byte refusal')
        return data

def decode_text(data,maximum):
    # Gitiles TEXT is base64. Only canonical complete base64 plus optional
    # final CRLF/LF is accepted, never internal whitespace or binary fallback.
    if data.endswith(b'\r\n'): data=data[:-2]
    elif data.endswith(b'\n'): data=data[:-1]
    require(0<len(data)<=4*((maximum+2)//3),'Gitiles base64 size refusal')
    decoded=base64.b64decode(data,validate=True)
    require(0<len(decoded)<=maximum and base64.b64encode(decoded)==data,'Gitiles base64 canonical refusal')
    return decoded

def blob_id(data):
    return hashlib.sha1(b'blob '+str(len(data)).encode('ascii')+b'\0'+data).hexdigest()

def validate_tree(data,tree,filename,artifact,sidecar):
    require(data.startswith(b")]}'\n"),'Gitiles directory prefix refusal')
    doc=json.loads(data[5:])
    require(doc.get('id')==tree and type(doc.get('entries')) is list and len(doc['entries'])<=32,'Gitiles tree identity mismatch')
    for name,pin in ((filename,artifact),(filename+'.sha1',sidecar)):
        entries=[e for e in doc['entries'] if e.get('name')==name]
        require(len(entries)==1 and entries[0].get('id')==pin and entries[0].get('type')=='blob' and entries[0].get('mode')==33188,'Gitiles tree member mismatch')

def verify_content(raw,row,artifact):
    require(len(raw)==row['size'] and blob_id(raw)==artifact and hashlib.sha1(raw).hexdigest()==row['publisherSha1'] and hashlib.sha256(raw).hexdigest()==row['sha256'] and hashlib.sha512(raw).hexdigest()==row['sha512'],'Gitiles original artifact bytes differ')

def proof(manifest,index,output,fetch=bounded_read):
    m.require_compiler_hosted()
    require(type(index) is int and 0<=index<3 and not output.exists(),'unknown Google row or output already exists')
    row=manifest['directGoogleLegacy'][index]
    relative,tree,artifact,sidecar=PINS[index]
    require(row['url']=='https://dl.google.com/dl/android/maven2/'+relative and row['artifact']==relative.rsplit('/',1)[1],'original Google coordinate drift')
    directory,filename=relative.rsplit('/',1)
    validate_tree(fetch(BASE+directory+'/?format=JSON',16384,'application/json'),tree,filename,artifact,sidecar)
    checksum=decode_text(fetch(BASE+relative+'.sha1?format=TEXT',128,'text/plain'),64)
    require(blob_id(checksum)==sidecar and re.fullmatch(rb'[a-f0-9]{40}(?:\r?\n)?',checksum) and checksum.strip().decode('ascii')==row['publisherSha1'],'Google Gitiles sidecar differs')
    print(f'PHARA_GOOGLE_GITILES_PINNED_TREE_SIDECAR_PASS row={index}',flush=True)
    maximum=row['size']
    raw=decode_text(fetch(BASE+relative+'?format=TEXT',4*((maximum+2)//3)+2,'text/plain'),maximum)
    verify_content(raw,row,artifact)
    evidence={**row,'officialDirectBytesVerified':True,'publisherSignatureVerified':False,'gitilesCommit':COMMIT,'gitilesTree':tree,'gitilesBlob':artifact,'gitilesSidecarBlob':sidecar,'gitilesSource':BASE+relative+'?format=TEXT'}
    with output.open('x') as out:
        json.dump({'schema':1,'row':f'google-{index}','candidateMetadataSha256':manifest['candidateMetadataSha256'],'evidence':evidence},out,sort_keys=True,indent=2);out.write('\n')
    print(f'PHARA_GOOGLE_GITILES_EXACT_ORIGINAL_BYTES_PASS row={index}')

if __name__=='__main__':
    try:
        manifest=m.load_manifest()
        prior=v.c.validated(manifest,v.c.read_pinned());v.signed_proofs(manifest,prior);maven_proofs(manifest)
        if sys.argv[1:]==['--validate-only']:
            print('PHARA_ANDROID_SDK_55_SIGNATURES_2_LEGACY_PRESERVED')
        else:
            require(len(sys.argv)==3 and sys.argv[2] in ('0','1','2'),'exact evidence path and Google row required')
            proof(manifest,int(sys.argv[2]),pathlib.Path(sys.argv[1]))
    except ValueError as error:
        reason={'Gitiles original artifact bytes differ':'ORIGINAL_BYTES_REFUSED','Google Gitiles sidecar differs':'SIDECAR_REFUSED',
                'Gitiles tree member mismatch':'TREE_MEMBER_REFUSED','Gitiles tree identity mismatch':'TREE_ID_REFUSED',
                'unexpected Gitiles response':'RESPONSE_REFUSED','unexpected Gitiles length':'LENGTH_REFUSED',
                'Gitiles bounded byte refusal':'BYTE_LIMIT_REFUSED','Gitiles base64 canonical refusal':'BASE64_REFUSED',
                'Gitiles base64 size refusal':'BASE64_SIZE_REFUSED'}.get(str(error),'VALIDATION_REFUSED')
        print('PHARA_GOOGLE_GITILES_REFUSED '+reason,file=sys.stderr);sys.exit(1)
    except Exception:
        print('PHARA_GOOGLE_GITILES_REFUSED TRANSPORT_OR_LOCAL_REFUSED',file=sys.stderr);sys.exit(1)
