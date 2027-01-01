"""Read exact publicly pinned LiveKit manifest bytes, hosted fixture only.
No Docker operations, credentials, networking, registry trust bypass, or
unverified tag resolution here. Actual .Image must equal the child config ID.
"""
import hashlib,json,pathlib,re,sys
INDEX='sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c'
CHILD='sha256:c706987d9ce8f8259cf715c26d1ae079e9b381546a1fb3b012d363bd44ec0e8f'
REPO='livekit/livekit-server';DIGEST=re.compile(r'sha256:[a-f0-9]{64}')
INDEX_TYPES={'application/vnd.oci.image.index.v1+json','application/vnd.docker.distribution.manifest.list.v2+json'}
MANIFEST_TYPES={'application/vnd.oci.image.manifest.v1+json','application/vnd.docker.distribution.manifest.v2+json'}
CONFIG_TYPES={'application/vnd.oci.image.config.v1+json','application/vnd.docker.container.image.v1+json'}
class Refused(ValueError):pass
def need(ok,reason):
    if not ok:raise Refused(reason)
def digest(raw):return 'sha256:'+hashlib.sha256(raw).hexdigest()
def unique(pairs):
    out={}
    for key,value in pairs:need(key not in out,'duplicate-json');out[key]=value
    return out

def pinned(raw,expected):
    need(type(raw) is bytes and 0<len(raw)<=2*1024*1024 and DIGEST.fullmatch(expected),'manifest-bounds')
    # buildx --raw may append a single display newline; accept only if the
    # exact remaining bytes match the independently pre-pinned registry hash.
    if digest(raw)!=expected and raw.endswith(b'\n'):raw=raw[:-1]
    need(digest(raw)==expected,'registry-content-digest')
    value=json.loads(raw,object_pairs_hook=unique);need(type(value) is dict and value.get('schemaVersion')==2,'registry-schema')
    return raw,value

def verify(index_raw,child_raw,image,index_pin=INDEX,child_pin=CHILD):
    _,index=pinned(index_raw,index_pin);need(index.get('mediaType') in INDEX_TYPES and isinstance(index.get('manifests'),list) and 1<=len(index['manifests'])<=128,'registry-index')
    matches=[m for m in index['manifests'] if isinstance(m,dict) and isinstance(m.get('platform'),dict) and m['platform'].get('os')=='linux' and m['platform'].get('architecture')=='amd64' and m['platform'].get('variant','') in ('','v1')]
    need(len(matches)==1,'unique-linux-amd64-child');desc=matches[0];need(desc.get('digest')==child_pin and desc.get('mediaType') in MANIFEST_TYPES and type(desc.get('size')) is int and desc['size']>0,'registry-child-descriptor')
    raw,child=pinned(child_raw,child_pin);need(len(raw)==desc['size'] and child.get('mediaType')==desc['mediaType'],'registry-child-size-type')
    config=child.get('config');need(type(config) is dict and config.get('mediaType') in CONFIG_TYPES and type(config.get('size')) is int and config['size']>0 and type(config.get('digest')) is str and DIGEST.fullmatch(config['digest']),'registry-child-config')
    need(type(image) is dict and set(image)=={'id','os','architecture','repoDigests'} and image['id']==config['digest'] and image['os']=='linux' and image['architecture']=='amd64','local-child-config-identity')
    need(type(image['repoDigests']) is list and all(type(x) is str for x in image['repoDigests']) and any(x in (REPO+'@'+index_pin,'docker.io/'+REPO+'@'+index_pin) for x in image['repoDigests']),'local-pinned-index-repo-digest')
    return config['digest']

def main():
    need(len(sys.argv)==4,'fixed-arguments');index,child,metadata=map(pathlib.Path,sys.argv[1:]);need(all(x.is_file() and not x.is_symlink() and x.stat().st_size<=2*1024*1024 for x in (index,child,metadata)),'manifest-file-boundary')
    print(verify(index.read_bytes(),child.read_bytes(),json.loads(metadata.read_bytes(),object_pairs_hook=unique)))
if __name__=='__main__':
    try:main()
    except (Refused,OSError,ValueError,TypeError,KeyError):sys.exit('Exact ordinary SFU immutable image identity refused')
