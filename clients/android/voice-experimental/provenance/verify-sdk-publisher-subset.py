#!/usr/bin/env python3
"""Hosted-only exact SDK provenance subset; never execute downloaded artifacts."""
import hashlib
import importlib.util
import json
import os
import pathlib
import re
import sys
import urllib.request
import urllib.parse
import urllib.error

ROOT = pathlib.Path(__file__).resolve().parent
SPEC = importlib.util.spec_from_file_location('source_proof', ROOT/'verify-publisher-signatures.py')
source = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(source)
require = source.require
MANIFEST_SHA256 = 'd9f96a4793f586606972d995084a0e2208400a44b0a538d9a681c2a0b19ba030'
GOOGLE = 'https://dl.google.com/dl/android/maven2/'


def load_manifest():
    raw=(ROOT/'sdk-publisher-proof-candidate.json').read_bytes()
    require(hashlib.sha256(raw).hexdigest()==MANIFEST_SHA256,'reviewed SDK proof manifest drift')
    manifest=json.loads(raw);validate(manifest);return manifest


def validate(m):
    require(m['schema']==1 and m['candidateRun']==52068857776 and m['candidateArtifact']==17960085396 and m['candidateMetadataSha256']=='5d4d1f3f92e74c9178db1997316045c9bb42ce98ba6f053c7a41029108d5580b','wrong SDK inventory identity')
    allowed = {'1a55f091ad28c07f831fa44d7905de25c78ad456': ('1A55F091AD28C07F831FA44D7905DE25C78AD456',
                                                  '1A55F091AD28C07F831FA44D7905DE25C78AD456',
                                                  'https://keyserver.ubuntu.com/pks/lookup?op=get&search=0x1A55F091AD28C07F831FA44D7905DE25C78AD456',
                                                  ['com.google.protobuf'],
                                                  6),
     '32118cf76c9ec5d918e54967ca80d1f0eb6ca4ba': ('32118CF76C9EC5D918E54967CA80D1F0EB6CA4BA',
                                                  '32118CF76C9EC5D918E54967CA80D1F0EB6CA4BA',
                                                  'https://keyserver.ubuntu.com/pks/lookup?op=get&search=0x32118CF76C9EC5D918E54967CA80D1F0EB6CA4BA',
                                                  ['org.codehaus.mojo'],
                                                  1),
     '37c5181bf2066135e771e6dcb263d126c8a7e813': ('37C5181BF2066135E771E6DCB263D126C8A7E813',
                                                  '37C5181BF2066135E771E6DCB263D126C8A7E813',
                                                  'https://keyserver.ubuntu.com/pks/lookup?op=get&search=0x37C5181BF2066135E771E6DCB263D126C8A7E813',
                                                  ['com.vdurmont'],
                                                  1),
     '47504b76cf89c15c0512d9afe16ab52d79fd224f': ('47504B76CF89C15C0512D9AFE16AB52D79FD224F',
                                                  '47504B76CF89C15C0512D9AFE16AB52D79FD224F',
                                                  'https://keyserver.ubuntu.com/pks/lookup?op=get&search=0x47504B76CF89C15C0512D9AFE16AB52D79FD224F',
                                                  ['com.google.api.grpc'],
                                                  1),
     '600ea202b1ec682f4a788e5aac7a514bc9f9bb70': ('600EA202B1EC682F4A788E5AAC7A514BC9F9BB70',
                                                  '600EA202B1EC682F4A788E5AAC7A514BC9F9BB70',
                                                  'https://keyserver.ubuntu.com/pks/lookup?op=get&search=0x600EA202B1EC682F4A788E5AAC7A514BC9F9BB70',
                                                  ['io.opencensus'],
                                                  1),
     '7440f1f7d27bac115f953d55eb095da7d2f6ac0e': ('7440F1F7D27BAC115F953D55EB095DA7D2F6AC0E',
                                                  '7440F1F7D27BAC115F953D55EB095DA7D2F6AC0E',
                                                  'https://keyserver.ubuntu.com/pks/lookup?op=get&search=0x7440F1F7D27BAC115F953D55EB095DA7D2F6AC0E',
                                                  ['org.tensorflow'],
                                                  1),
     'bdb5fa4fe719d787fb3d3197f6d4a1d411e9d1ae': ('BDB5FA4FE719D787FB3D3197F6D4A1D411E9D1AE',
                                                  'BDB5FA4FE719D787FB3D3197F6D4A1D411E9D1AE',
                                                  'https://keyserver.ubuntu.com/pks/lookup?op=get&search=0xBDB5FA4FE719D787FB3D3197F6D4A1D411E9D1AE',
                                                  ['com.google.guava'],
                                                  2),
     'c7be5bcc9fec15518cfda882b0f3710fa64900e7': ('C7BE5BCC9FEC15518CFDA882B0F3710FA64900E7',
                                                  'C7BE5BCC9FEC15518CFDA882B0F3710FA64900E7',
                                                  'https://keyserver.ubuntu.com/pks/lookup?op=get&search=0xC7BE5BCC9FEC15518CFDA882B0F3710FA64900E7',
                                                  ['com.google.auto', 'com.google.auto.service'],
                                                  3),
     'e7dc75fc24fb3c8dfe8086ad3d5839a2262cbbfb': ('BC900CD2FC9A9D906ECBA48BE3822B59020A349D',
                                                  'E7DC75FC24FB3C8DFE8086AD3D5839A2262CBBFB',
                                                  'https://keyserver.ubuntu.com/pks/lookup?op=get&search=0xE7DC75FC24FB3C8DFE8086AD3D5839A2262CBBFB',
                                                  ['org.jetbrains.kotlinx'],
                                                  1),
     'ee0ca873074092f806f59b65d364abaa39a47320': ('EE0CA873074092F806F59B65D364ABAA39A47320',
                                                  'EE0CA873074092F806F59B65D364ABAA39A47320',
                                                  'https://keyserver.ubuntu.com/pks/lookup?op=get&search=0xEE0CA873074092F806F59B65D364ABAA39A47320',
                                                  ['com.google.errorprone'],
                                                  2),
     'fa7929f83ad44c4590f6cc6815c71c0a4e0b8edd': ('FA7929F83AD44C4590F6CC6815C71C0A4E0B8EDD',
                                                  'FA7929F83AD44C4590F6CC6815C71C0A4E0B8EDD',
                                                  'https://keyserver.ubuntu.com/pks/lookup?op=get&search=0xFA7929F83AD44C4590F6CC6815C71C0A4E0B8EDD',
                                                  ['net.java.dev.jna'],
                                                  1),
     'kotlin': ('2FBA29D08D2E25EE84C132C30729A0AFF8999A87',
                '6F538074CCEBF35F28AF9B066A0975F8B1127B83',
                'https://keyserver.ubuntu.com/pks/lookup?op=get&search=0x2FBA29D08D2E25EE84C132C30729A0AFF8999A87',
                ['org.jetbrains.kotlin'],
                35)}
    require(set(m['keys'])==set(allowed),'unreviewed publisher key set')
    require(m['keys']['kotlin']==source.load_manifest()['keys']['kotlin'],'Kotlin signer provenance drift')
    for name,key in m['keys'].items():
        require((key['primary'],key['signer'],key['keyUrl'])==allowed[name][:3] and source.strong(key['keySha256'],64),'unreviewed primary/signer/key URL')
    require(len(m['artifacts'])==55 and len(m['directGoogleLegacy'])==3 and len(m['directMavenLegacy'])==2,'wrong exact reviewed subset')
    seen=set();total=0;counts=dict.fromkeys(allowed,0)
    for row in m['artifacts']:
        g,n,v,f=(row[x] for x in ('group','name','version','file'));owner=row['key']
        require(owner in allowed and g in allowed[owner][3] and row['hashAlgorithm'] in (8,9,10),'unreviewed or weak signer scope')
        require(all(re.fullmatch(r'[A-Za-z0-9._+-]+',x) and '..' not in x for x in (g,n,v,f)) and f.startswith(f'{n}-{v}') and f.endswith(('.jar','.aar')),'unsafe artifact coordinate')
        expected=source.ARTIFACT_ROOT+f'{g.replace(".","/")}/{n}/{v}/{f}'
        require(row['url']==expected and expected not in seen,'unexpected/duplicate artifact URL');seen.add(expected)
        require(source.strong(row['sha256'],64) and source.strong(row['sha512'],128) and source.strong(row['signatureSha256'],64),'missing strong expected digest')
        require(type(row['size']) is int and 0<row['size']<=128*1024*1024 and type(row['signatureSize']) is int and 0<row['signatureSize']<=16384,'artifact cap');total+=row['size'];counts[owner]+=1
    require(total==117539556 and counts=={k:v[4] for k,v in allowed.items()},'binary proof scope/total drift')
    expected_maven={('com.google.dagger','dagger','2.46','dagger-2.46.jar'):'expired-signature-not-accepted',('javax.sip','android-jain-sip-ri','1.3.0-91','android-jain-sip-ri-1.3.0-91.jar'):'weak-signature-not-accepted'}
    found_maven=set()
    for row in m['directMavenLegacy']:
        g,n,v,f=(row[x] for x in ('group','name','version','artifact'));coordinate=(g,n,v,f)
        require(coordinate in expected_maven and coordinate not in found_maven and row['reason']==expected_maven[coordinate],'unreviewed direct Maven proof');found_maven.add(coordinate)
        require(row['url']==source.ARTIFACT_ROOT+f'{g.replace(".","/")}/{n}/{v}/{f}' and source.strong(row['sha256'],64) and source.strong(row['sha512'],128),'direct Maven identity or digest mismatch')
        require(type(row['size']) is int and 0<row['size']<=2*1024*1024,'direct Maven size cap')
    require(found_maven==set(expected_maven) and sum(r['size'] for r in m['directMavenLegacy'])==1166866,'direct Maven scope drift')
    expected_legacy={('androidx.collection','collection','1.0.0','collection-1.0.0.jar'),('androidx.interpolator','interpolator','1.0.0','interpolator-1.0.0.aar'),('androidx.versionedparcelable','versionedparcelable','1.1.1','versionedparcelable-1.1.1.aar')}
    found=set()
    for row in m['directGoogleLegacy']:
        g,n,v,f=(row[x] for x in ('group','name','version','artifact'));require((g,n,v,f) in expected_legacy and (g,n,v,f) not in found,'unreviewed/duplicate legacy artifact');found.add((g,n,v,f))
        require(row['url']==GOOGLE+f'{g.replace(".","/")}/{n}/{v}/{f}' and source.strong(row['sha256'],64) and source.strong(row['sha512'],128) and source.strong(row['publisherSha1'],40),'legacy identity or digest mismatch')
        require(type(row['size']) is int and 0<row['size']<=65536,'legacy size cap')
    require(found==expected_legacy and sum(r['size'] for r in m['directGoogleLegacy'])==77601,'legacy proof scope drift')


def google_proof(row):
    # Google only publishes SHA1 for these legacy files. Compare actual official
    # TLS bytes against independently generated SDK SHA256+SHA512 and recorded
    # size/SHA1, not a publisher signature or a strong published checksum.
    opener=urllib.request.build_opener(source.NoRedirect());url=row['url'];h1=hashlib.sha1();h256=hashlib.sha256();h512=hashlib.sha512();size=0
    with opener.open(urllib.request.Request(url,headers={'Accept-Encoding':'identity'}),timeout=30) as resp:
        require(resp.status==200 and resp.geturl()==url and resp.headers.get('Content-Encoding','identity')=='identity','unexpected legacy response')
        header=resp.headers.get('Content-Length');require(header is None or int(header)==row['size'],'legacy incorrect length')
        while chunk:=resp.read(65536):
            size+=len(chunk);require(size<=row['size'],'legacy byte cap');h1.update(chunk);h256.update(chunk);h512.update(chunk)
    require(size==row['size'] and h1.hexdigest()==row['publisherSha1'] and h256.hexdigest()==row['sha256'] and h512.hexdigest()==row['sha512'],'legacy actual bytes mismatch')
    return {**row,'officialDirectBytesVerified':True,'publisherSignatureVerified':False}


# The reviewed row 25's full GET repeatedly returned an unapproved redirect
# on hosted CI, including Range GET. Use only the explicitly reviewed alternate
# official canonical host and exact same artifact path; keep all manifest pins.
COMPILER_INDEX=25
COMPILER_SIZE=57669938
COMPILER_CHUNK=8*1024*1024
COMPILER_ETAG='"76f57085aa760be91d57ca6f4d12d65a"'
COMPILER_URL=source.ARTIFACT_ROOT+'org/jetbrains/kotlin/kotlin-compiler-embeddable/2.3.10/kotlin-compiler-embeddable-2.3.10.jar'
# Sonatype documents repo1.maven.org as its other canonical TLS endpoint.
# Only this reviewed row may use this explicit alternate transport; no fallback.
COMPILER_TRANSPORT_URL='https://repo1.maven.org/maven2/org/jetbrains/kotlin/kotlin-compiler-embeddable/2.3.10/kotlin-compiler-embeddable-2.3.10.jar'
COMPILER_SHA256='ac6a182785345380b5db5085dbeea3f5f0e925e2e100e54ab059b5787d4f6e40'
COMPILER_SHA512='c1621a6ecdcb45286601378ee0724f462741e8dfc44236d6e52e1f0b2bc6696ad9276dd3835cbdcdc016b38be4b1bb72e83d11495f0f8cc8159e97db8f8181f0'


def _fetch_exact_ranges(url,dest,size,sha256,sha512,etag,chunk_size):
    # Private transport helper, only production caller is fetch_compiler_range
    # below. No retry, redirect, alternate host, full-body fallback or execution.
    opener=urllib.request.build_opener(source.NoRedirect());h256=hashlib.sha256();h512=hashlib.sha512()
    created=False;complete=False;total=0
    try:
        with dest.open('xb') as target:
            created=True
            for start in range(0,size,chunk_size):
                end=min(start+chunk_size,size)-1;length=end-start+1
                require(total==start,'out-of-order range assembly')
                headers={'User-Agent':'Phara-hosted-public-provenance-proof','Accept-Encoding':'identity','Range':f'bytes={start}-{end}','If-Range':etag}
                with opener.open(urllib.request.Request(url,headers=headers),timeout=60) as response:
                    require(response.status==206 and response.geturl()==url,'unexpected range response')
                    require(response.headers.get('Content-Encoding','identity')=='identity' and response.headers.get('ETag')==etag,'range encoding or ETag mismatch')
                    require(response.headers.get('Content-Range')==f'bytes {start}-{end}/{size}' and response.headers.get('Content-Length')==str(length),'range bounds or length mismatch')
                    remaining=length
                    while remaining:
                        data=response.read(min(remaining,65536));require(data and len(data)<=remaining,'truncated/oversized range body')
                        h256.update(data);h512.update(data);target.write(data);remaining-=len(data);total+=len(data)
                    require(not response.read(1),'oversized range body')
        require(total==size and dest.stat().st_size==size and h256.hexdigest()==sha256 and h512.hexdigest()==sha512,'assembled artifact digest/size mismatch')
        complete=True
    finally:
        if created and not complete:
            dest.unlink()


def fetch_compiler_range(row,index,dest):
    require(index==COMPILER_INDEX and (row['group'],row['name'],row['version'],row['file'])==('org.jetbrains.kotlin','kotlin-compiler-embeddable','2.3.10','kotlin-compiler-embeddable-2.3.10.jar'),'unexpected range artifact coordinate')
    require(row['url']==COMPILER_URL and row['size']==COMPILER_SIZE and row['sha256']==COMPILER_SHA256 and row['sha512']==COMPILER_SHA512 and row['key']=='kotlin' and row['hashAlgorithm']==10 and row['signatureSize']==689 and row['signatureSha256']=='9808db5867094bb17a7bd9094f55a94745155e39f461f7ecb98cc5011d48b37a','reviewed compiler proof pins drift')
    require((COMPILER_SIZE+COMPILER_CHUNK-1)//COMPILER_CHUNK==7,'compiler range count drift')
    original=urllib.parse.urlsplit(COMPILER_URL);transport=urllib.parse.urlsplit(COMPILER_TRANSPORT_URL)
    require(transport.scheme=='https' and transport.netloc=='repo1.maven.org' and transport.path==original.path and not transport.query and not transport.fragment,'reviewed alternate canonical transport drift')
    _fetch_exact_ranges(COMPILER_TRANSPORT_URL,dest,COMPILER_SIZE,COMPILER_SHA256,COMPILER_SHA512,COMPILER_ETAG,COMPILER_CHUNK)


def fetch_artifact(row,index,dest):
    if index==COMPILER_INDEX:
        return fetch_compiler_range(row,index,dest)
    return source.fetch(row['url'],dest,row['sha256'],size=row['size'],sha512=row['sha512'],cap=row['size'])


def reviewed_fetch(row,index,phase,callback):
    """Public manifest row diagnostics without untrusted URLs or raw exceptions."""
    require(type(index) is int and 0<=index<55 and phase in ('artifact','signature','direct-maven','direct-google'), 'invalid proof diagnostic context')
    try:
        return callback()
    except source.ProofRedirect as error:
        diagnostic={'row':index,'coordinate':':'.join(row[k] for k in ('group','name','version'))+':'+row.get('file',row.get('artifact','')),'phase':phase,**error.diagnostic}
        print('SDK_PROOF_REDIRECT '+json.dumps(diagnostic,sort_keys=True),flush=True)
        raise ValueError('canonical artifact redirect rejected') from None
    except urllib.error.HTTPError as error:
        diagnostic={'row':index,'coordinate':':'.join(row[k] for k in ('group','name','version'))+':'+row.get('file',row.get('artifact','')),'phase':phase,'httpStatus':error.code if type(error.code) is int and 100<=error.code<=599 else None}
        print('SDK_PROOF_HTTP_FAILURE '+json.dumps(diagnostic,sort_keys=True),flush=True)
        raise ValueError('canonical artifact HTTP failure') from None


def proof(m,output):
    require(sys.platform.startswith('linux') and os.environ.get('GITHUB_ACTIONS')=='true' and os.environ.get('RUNNER_ENVIRONMENT')=='github-hosted','isolated hosted proof only')
    work=pathlib.Path(os.environ['RUNNER_TEMP']).resolve(strict=True)/'phara-sdk-publisher-proof';work.mkdir(mode=0o700)
    rings={}
    for name,key in m['keys'].items():
        directory,narrow=source.keyring(name,key,work);home=directory/'verify-home';home.mkdir(mode=0o700);rings[name]=(home,narrow)
    signed=[]
    for i,row in enumerate(m['artifacts']):
        key=m['keys'][row['key']];home,narrow=rings[row['key']]
        artifact=work/f'artifact-{i}.jar';signature=work/f'artifact-{i}.asc'
        reviewed_fetch(row,i,'artifact',lambda:fetch_artifact(row,i,artifact))
        reviewed_fetch(row,i,'signature',lambda:source.fetch(row['url']+'.asc',signature,row['signatureSha256'],size=row['signatureSize'],cap=row['signatureSize']))
        result=source.command(['gpgv','--homedir',str(home),'--keyring',str(narrow),'--status-fd','1',str(signature),str(artifact)],binary=True)
        evidence={**row,**source.validate_status(result,key,row),'verified':True}
        if i==COMPILER_INDEX:evidence['artifactTransportSource']=COMPILER_TRANSPORT_URL
        signed.append(evidence);artifact.unlink();signature.unlink()
    legacy=[reviewed_fetch(row,i,'direct-google',lambda:google_proof(row)) for i,row in enumerate(m['directGoogleLegacy'])]
    direct=[]
    for i,row in enumerate(m['directMavenLegacy']):
        path=work/f'legacy-maven-{i}.jar'
        reviewed_fetch(row,i,'direct-maven',lambda:source.fetch(row['url'],path,row['sha256'],size=row['size'],sha512=row['sha512'],cap=row['size']));path.unlink()
        direct.append({**row,'officialDirectBytesVerified':True,'publisherSignatureVerified':False})
    require(len(signed)==55 and len(legacy)==3 and len(direct)==2 and not output.exists(),'incomplete/nonfresh output')
    output.write_text(json.dumps({'schema':1,'candidateMetadataSha256':m['candidateMetadataSha256'],'artifactProofs':signed,'directGoogleLegacy':legacy,'directMavenLegacy':direct},indent=2,sort_keys=True)+'\n')
    print('55 exact strong signer proofs and five official direct legacy byte proofs; independent SDK provenance review still required')


if __name__=='__main__':
    m=load_manifest()
    if sys.argv[1:]==['--validate-only']:print('Exact hosted SDK proof subset validated; no downloads')
    else:
        require(len(sys.argv)==2,'evidence path required');proof(m,pathlib.Path(sys.argv[1]))
