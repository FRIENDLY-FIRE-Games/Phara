"""Pure source/input staging binding; no CLI, writes, archive load or admission.
External reviewed acceptance is non-circular: it binds predecessor operator
bundle bytes, actual product artifact and proof evidence; a pin-only child is
verified externally using exact byte delta, not included in its own digest.
"""
import hashlib,json,re,pathlib
HEX=re.compile('[a-f0-9]{64}');IMAGE=re.compile('sha256:[a-f0-9]{64}');BINDING='deploy/schema-guards/paired-73-13-operator-binding.py';CLOSED=b'REVIEWED_ACCEPTANCE_SHA256=None'
class Refused(ValueError):pass
def need(ok,r):
    if not ok:raise Refused(r)
def canonical(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def unique(items):
    d={}
    for k,v in items:need(k not in d,'stage-duplicate-key');d[k]=v
    return d
def safe_path(name):
    return type(name) is str and (re.fullmatch(r'deploy/schema-guards/paired-73-13-[a-z0-9-]+(?:\.py|\.json|\.compose\.yaml)',name) or re.fullmatch(r'deploy/schema-guards/paired-73-13-promoted-controller/(?:release-schema-gate\.py|presence-private-managed-transition\.py|voice-regular-managed-executor\.py|messenger-vps\.sh)',name)) is not None

def verify_acceptance(manifest,predecessor_binding,read_stage,receipt_raw):
    fields={'format','driverSourceCommit','driverSourceTree','driverFiles','targetProductCommit','targetProductTree','targetReceiptSHA256','artifact','images','evidence'};need(type(manifest) is dict and set(manifest)==fields and manifest['format']==1 and all(type(manifest[k]) is str and HEX.fullmatch(manifest[k]) for k in ('driverSourceCommit','driverSourceTree','targetProductCommit','targetProductTree','targetReceiptSHA256')),'stage-acceptance-shape')
    files=manifest['driverFiles'];need(type(files) is dict and BINDING in files and len(files)<=128 and all(safe_path(n) and type(pin) is str and HEX.fullmatch(pin) for n,pin in files.items()),'stage-driver-file-inventory');need(type(predecessor_binding) is bytes and sha(predecessor_binding)==files[BINDING] and predecessor_binding.count(CLOSED)==1,'stage-predecessor-binding')
    acceptance_sha=sha(canonical(manifest));expected_binding=predecessor_binding.replace(CLOSED,b"REVIEWED_ACCEPTANCE_SHA256='"+acceptance_sha.encode('ascii')+b"'")
    for name,pin in files.items():
        raw=read_stage(name);need(type(raw) is bytes and (raw==expected_binding if name==BINDING else sha(raw)==pin),'stage-operator-source-drift')
    need(type(receipt_raw) is bytes and sha(receipt_raw)==manifest['targetReceiptSHA256'],'stage-target-receipt-digest');receipt=json.loads(receipt_raw,object_pairs_hook=unique);need(receipt['format']==2 and receipt['sourceSha']==manifest['targetProductCommit'] and receipt['artifact']==manifest['artifact'] and set(receipt['images'])=={'app','backup'},'stage-official-product-receipt')
    images=manifest['images'];need(type(images) is dict and set(images)=={'app','backup'},'stage-image-shape')
    for kind,actual in images.items():
        image=receipt['images'][kind];ident=image['identity'];descriptor=image['manifest'];need(set(actual)=={'archiveSHA256','configID','actualInstalledID'} and all(isinstance(actual[k],str) for k in actual) and actual['archiveSHA256']==image['archiveSha256'] and actual['configID']==ident['id'] and IMAGE.fullmatch(actual['actualInstalledID']) and actual['actualInstalledID'] in ({ident['id']} if descriptor is None else {ident['id'],descriptor['digest']}) and ident['revision']==manifest['targetProductCommit'],'stage-exact-image-receipt')
    ev=manifest['evidence'];need(type(ev) is dict and set(ev)=={'productGate','pairedMedia','nativeHold','operatorRestore','combinedDriver'} and all(type(x) is dict and set(x)=={'source','run','resultSHA256'} and type(x['source']) is str and HEX.fullmatch(x['source']) and type(x['run']) is int and x['run']>0 and type(x['resultSHA256']) is str and HEX.fullmatch(x['resultSHA256']) for x in ev.values()),'stage-evidence-shape');need(ev['productGate']['source']==manifest['targetProductCommit'],'stage-product-gate-source')
    return {'acceptanceSHA256':acceptance_sha,'pinOnlyBindingSHA256':sha(expected_binding),'targetReceiptSHA256':manifest['targetReceiptSHA256']}
