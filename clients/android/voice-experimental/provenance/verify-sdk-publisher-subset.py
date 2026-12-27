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


class GoogleLegacyMismatch(ValueError):
    """Fixed numeric/categories only: never record response body or raw headers."""
    def __init__(self,reason,row,response,announced,read_bytes):
        require(reason in ('response','length-invalid','length-mismatch','byte-cap','digest-size'),'invalid legacy diagnostic category')
        super().__init__('Google legacy proof rejected')
        media=response.headers.get('Content-Type','')
        kind=media.split(';',1)[0].strip().lower() if isinstance(media,str) and len(media)<=256 else ''
        media_class=('archive' if kind in ('application/java-archive','application/x-java-archive','application/zip','application/octet-stream') else
                     'html' if kind=='text/html' else 'xml-json' if kind in ('application/xml','text/xml','application/json') else
                     'missing' if not media else 'other')
        status=response.status
        self.diagnostic={'reason':reason,'expectedLength':row['size'],
                         'announcedLength':announced if type(announced) is int and 0<=announced<=9007199254740991 else None,
                         'httpStatus':status if type(status) is int and 100<=status<=599 else None,
                         'sameURL':response.geturl()==row['url'],
                         'contentEncoding':'identity' if response.headers.get('Content-Encoding','identity')=='identity' else 'other',
                         'mediaClass':media_class,'bodyBytesRead':read_bytes}


def google_proof(row):
    # Google only publishes SHA1 for these legacy files. Compare actual official
    # TLS bytes against independently generated SDK SHA256+SHA512 and recorded
    # size/SHA1, not a publisher signature or a strong published checksum.
    opener=urllib.request.build_opener(source.NoRedirect());url=row['url'];h1=hashlib.sha1();h256=hashlib.sha256();h512=hashlib.sha512();size=0
    with opener.open(urllib.request.Request(url,headers={'Accept-Encoding':'identity'}),timeout=30) as resp:
        if resp.status!=200 or resp.geturl()!=url or resp.headers.get('Content-Encoding','identity')!='identity':
            raise GoogleLegacyMismatch('response',row,resp,None,size)
        header=resp.headers.get('Content-Length')
        try:announced=None if header is None else int(header)
        except (ValueError,TypeError):
            raise GoogleLegacyMismatch('length-invalid',row,resp,None,size) from None
        if announced is not None and announced!=row['size']:
            raise GoogleLegacyMismatch('length-mismatch',row,resp,announced,size)
        while chunk:=resp.read(65536):
            size+=len(chunk)
            if size>row['size']:raise GoogleLegacyMismatch('byte-cap',row,resp,announced,size)
            h1.update(chunk);h256.update(chunk);h512.update(chunk)
        if not (size==row['size'] and h1.hexdigest()==row['publisherSha1'] and h256.hexdigest()==row['sha256'] and h512.hexdigest()==row['sha512']):
            raise GoogleLegacyMismatch('digest-size',row,resp,announced,size)
    return {**row,'officialDirectBytesVerified':True,'publisherSignatureVerified':False}


# Both documented canonical Maven Central TLS hosts refused this exact row.
# Original publisher JetBrains now lists the exact Maven artifact as a public
# release asset with matching digest, size and fixed IDs. No mirror/fallback.
# https://github.com/JetBrains/kotlin/releases/expanded_assets/v2.3.10
# https://docs.github.com/en/rest/releases/assets
# https://docs.github.com/en/actions/reference/runners/github-hosted-runners
COMPILER_INDEX=25
COMPILER_SIZE=57669938
COMPILER_URL=source.ARTIFACT_ROOT+'org/jetbrains/kotlin/kotlin-compiler-embeddable/2.3.10/kotlin-compiler-embeddable-2.3.10.jar'
COMPILER_RELEASE_URL='https://api.github.com/repos/JetBrains/kotlin/releases/283076216'
COMPILER_TRANSPORT_URL='https://api.github.com/repos/JetBrains/kotlin/releases/assets/598692328'
COMPILER_BROWSER_URL='https://github.com/JetBrains/kotlin/releases/download/v2.3.10/kotlin-compiler-embeddable-2.3.10.jar'
COMPILER_SHA256='ac6a182785345380b5db5085dbeea3f5f0e925e2e100e54ab059b5787d4f6e40'
COMPILER_SHA512='c1621a6ecdcb45286601378ee0724f462741e8dfc44236d6e52e1f0b2bc6696ad9276dd3835cbdcdc016b38be4b1bb72e83d11495f0f8cc8159e97db8f8181f0'
COMPILER_FILE='kotlin-compiler-embeddable-2.3.10.jar'
API_HEADERS={'User-Agent':'Phara-hosted-public-provenance-proof','Accept-Encoding':'identity','X-GitHub-Api-Version':'2022-11-28'}


def validate_compiler_release(value):
    # Release is mutable: pin exact IDs, authoritative repo URL, tag, author,
    # asset identity, uploader, declared size/digest and launch path every time.
    require(isinstance(value,dict) and type(value.get('id')) is int and value.get('id')==283076216 and value.get('url')==COMPILER_RELEASE_URL and value.get('tag_name')=='v2.3.10' and value.get('target_commitish')=='2.3.0' and value.get('draft') is False and value.get('prerelease') is False,'unexpected publisher release')
    author=value.get('author');require(isinstance(author,dict) and author.get('login')=='KotlinBuild' and type(author.get('id')) is int and author.get('id')==11723187,'unexpected publisher release author')
    assets=value.get('assets');require(isinstance(assets,list) and len(assets)<=64 and all(isinstance(a,dict) for a in assets),'unexpected release assets')
    exact=[a for a in assets if a.get('id')==598692328 or a.get('name')==COMPILER_FILE]
    require(len(exact)==1,'missing or ambiguous exact publisher asset')
    asset=exact[0]
    require(type(asset.get('id')) is int and asset.get('id')==598692328 and asset.get('name')==COMPILER_FILE and asset.get('url')==COMPILER_TRANSPORT_URL and asset.get('browser_download_url')==COMPILER_BROWSER_URL and asset.get('state')=='uploaded' and asset.get('content_type')=='application/java-archive' and type(asset.get('size')) is int and asset.get('size')==COMPILER_SIZE and asset.get('digest')=='sha256:'+COMPILER_SHA256,'publisher asset pins drift')
    uploader=asset.get('uploader');require(isinstance(uploader,dict) and type(uploader.get('id')) is int and uploader.get('id')==32216159 and uploader.get('login')=='woainikk','publisher asset uploader drift')


def _compiler_release_metadata():
    # Metadata only; keep redirects closed and bound the response. No tokens,
    # authentication or private repository access.
    opener=urllib.request.build_opener(source.NoRedirect())
    req=urllib.request.Request(COMPILER_RELEASE_URL,headers={**API_HEADERS,'Accept':'application/vnd.github+json'})
    with opener.open(req,timeout=30) as resp:
        require(resp.status==200 and resp.geturl()==COMPILER_RELEASE_URL and resp.headers.get('Content-Encoding','identity')=='identity' and resp.headers.get('Content-Type','').split(';',1)[0].strip()=='application/json','unexpected release metadata response')
        raw=resp.read(128*1024+1);require(0<len(raw)<=128*1024,'release metadata cap')
    validate_compiler_release(json.loads(raw))


def compiler_redirect_allowed(url):
    # GitHub documents release-assets.githubusercontent.com for release
    # downloads. Accept the repo's exact public ID namespace only; opaque
    # asset UUID and signed query are furnished by the pinned API response.
    # No URL logging, non-default port, userinfo, fragment or extra hop.
    try:
        if not isinstance(url,str) or not 1<=len(url)<=8192 or not url.isascii() or any(ord(c)<33 or ord(c)>126 or c=='\\' for c in url):return False
        p=urllib.parse.urlsplit(url)
        if p.scheme!='https' or p.netloc!='release-assets.githubusercontent.com' or p.fragment or not re.fullmatch(r'/github-production-release-asset/3432266/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}',p.path) or not p.query or re.search(r'%(?![0-9a-fA-F]{2})',p.query):return False
        pairs=urllib.parse.parse_qsl(p.query,strict_parsing=True,max_num_fields=32,encoding='ascii',errors='strict')
        if not pairs or len(set(k for k,_ in pairs))!=len(pairs):return False
        for k,v in pairs:
            if not re.fullmatch(r'[A-Za-z0-9_-]{1,64}',k) or not v or len(v)>4096 or any(ord(c)<32 or ord(c)>126 or c=='\\' for c in v):return False
            if k in ('rscd','response-content-disposition') and v not in (f'attachment; filename={COMPILER_FILE}',f'attachment; filename="{COMPILER_FILE}"'):return False
            if k=='spr' and v!='https':return False
        q=dict(pairs)
        # Fail closed on a different CDN token format; opaque dynamic SAS
        # token stays in-memory only, with a read-only HTTPS object scope.
        return q.get('sp')=='r' and q.get('sr')=='b' and q.get('spr')=='https' and bool(q.get('sig')) and any(k in q for k in ('rscd','response-content-disposition'))
    except (ValueError,TypeError,UnicodeError):
        return False


class CompilerAssetRedirect(urllib.request.HTTPRedirectHandler):
    def __init__(self):
        super().__init__();self.destination=None
    def redirect_request(self,req,fp,code,msg,headers,newurl):
        # Only a single 302 from the exact numeric asset API itself; a second
        # redirect, unexpected source/destination or ambiguous header is denied.
        locations=headers.get_all('Location') if hasattr(headers,'get_all') else [headers.get('Location')]
        if self.destination is not None or req.full_url!=COMPILER_TRANSPORT_URL or req.get_method()!='GET' or code!=302 or locations!=[newurl] or not compiler_redirect_allowed(newurl):
            raise source.ProofRedirect(req.full_url,newurl,code)
        self.destination=newurl
        return urllib.request.Request(newurl,headers={'User-Agent':API_HEADERS['User-Agent'],'Accept-Encoding':'identity'},method='GET')


def _fetch_exact_release_asset(dest,size,sha256,sha512):
    # Only caller is the exact reviewed row below. Full binary stream, bounded
    # byte count and original independent SHA256/SHA512, no range retry or
    # fallback. Keep original detached signature verification in proof().
    handler=CompilerAssetRedirect();opener=urllib.request.build_opener(handler)
    req=urllib.request.Request(COMPILER_TRANSPORT_URL,headers={**API_HEADERS,'Accept':'application/octet-stream'})
    created=False;complete=False;total=0;h256=hashlib.sha256();h512=hashlib.sha512()
    try:
        with dest.open('xb') as target:
            created=True
            with opener.open(req,timeout=60) as response:
                actual=response.geturl()
                require(response.status==200 and actual==(handler.destination or COMPILER_TRANSPORT_URL),'unexpected release download response')
                require(response.headers.get('Content-Encoding','identity')=='identity' and response.headers.get('Content-Type','').split(';',1)[0].strip() in ('application/octet-stream','application/java-archive','application/x-java-archive') and response.headers.get('Content-Length')==str(size),'release binary encoding/type/length mismatch')
                while chunk:=response.read(65536):
                    total+=len(chunk);require(total<=size,'release binary byte cap')
                    h256.update(chunk);h512.update(chunk);target.write(chunk)
        require(total==size and dest.stat().st_size==size and h256.hexdigest()==sha256 and h512.hexdigest()==sha512,'release binary digest/size mismatch')
        complete=True
    except (source.ProofRedirect,urllib.error.HTTPError,FileExistsError):
        raise
    except Exception:
        # Never leak transient signed CDN query or network exception text.
        raise ValueError('publisher release binary verification failed') from None
    finally:
        if created and not complete:dest.unlink()


def require_compiler_hosted():
    require(sys.platform.startswith('linux') and os.environ.get('GITHUB_ACTIONS')=='true' and os.environ.get('RUNNER_ENVIRONMENT')=='github-hosted','isolated hosted publisher binary only')

def fetch_compiler_asset(row,index,dest):
    require_compiler_hosted()
    require(index==COMPILER_INDEX and (row['group'],row['name'],row['version'],row['file'])==('org.jetbrains.kotlin','kotlin-compiler-embeddable','2.3.10','kotlin-compiler-embeddable-2.3.10.jar'),'unexpected publisher asset coordinate')
    require(row['url']==COMPILER_URL and row['size']==COMPILER_SIZE and row['sha256']==COMPILER_SHA256 and row['sha512']==COMPILER_SHA512 and row['key']=='kotlin' and row['hashAlgorithm']==10 and row['signatureSize']==689 and row['signatureSha256']=='9808db5867094bb17a7bd9094f55a94745155e39f461f7ecb98cc5011d48b37a','reviewed compiler proof pins drift')
    require(COMPILER_RELEASE_URL=='https://api.github.com/repos/JetBrains/kotlin/releases/283076216' and COMPILER_TRANSPORT_URL=='https://api.github.com/repos/JetBrains/kotlin/releases/assets/598692328' and COMPILER_BROWSER_URL=='https://github.com/JetBrains/kotlin/releases/download/v2.3.10/kotlin-compiler-embeddable-2.3.10.jar','reviewed publisher release URL drift')
    _compiler_release_metadata()
    _fetch_exact_release_asset(dest,COMPILER_SIZE,COMPILER_SHA256,COMPILER_SHA512)


def fetch_artifact(row,index,dest):
    if index==COMPILER_INDEX:
        return fetch_compiler_asset(row,index,dest)
    return source.fetch(row['url'],dest,row['sha256'],size=row['size'],sha512=row['sha512'],cap=row['size'])


def reviewed_fetch(row,index,phase,callback):
    """Public manifest row diagnostics without untrusted URLs or raw exceptions."""
    require(type(index) is int and 0<=index<55 and phase in ('artifact','signature','direct-maven','direct-google'), 'invalid proof diagnostic context')
    try:
        return callback()
    except GoogleLegacyMismatch as error:
        require(phase=='direct-google' and index<3,'invalid legacy diagnostic context')
        diagnostic={'row':index,'coordinate':':'.join(row[k] for k in ('group','name','version'))+':'+row['artifact'],'phase':phase,**error.diagnostic}
        print('SDK_PROOF_LEGACY_FAILURE '+json.dumps(diagnostic,sort_keys=True),flush=True)
        raise ValueError('Google legacy proof rejected') from None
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
        if i==COMPILER_INDEX:evidence.update(artifactTransportSource=COMPILER_TRANSPORT_URL,publisherReleaseID=283076216,publisherAssetID=598692328,publisherReleaseSHA256=COMPILER_SHA256)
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
