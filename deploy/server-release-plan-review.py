"""Pure reviewed server release stream metadata; no tag, build, deploy or publish.
Server display version never replaces immutable source SHA/image identity or
numbered database schema. Legacy native releases/catalogs remain independent.
"""
import hashlib,json,re
VERSION=re.compile(r'1\.0\.([1-9][0-9]{0,8})');HEX=re.compile('[a-f0-9]{64}');IMAGE=re.compile('sha256:[a-f0-9]{64}');LEGACY_SEED='1.0.15601'
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(b):return hashlib.sha256(b).hexdigest()
def unique(items):
 d={}
 for k,v in items:need(k not in d,'server-release-duplicate-json');d[k]=v
 return d
def build(v):
 need(type(v)is str and VERSION.fullmatch(v) is not None,'server-version-shape');return int(VERSION.fullmatch(v).group(1))
def prepare(version,previous,source,receipt_raw):
 # previous must come from explicit verified server-stream history, never
 # GitHub latest/native versions. One reviewed seed only for first adoption.
 need(type(previous)is dict and set(previous)=={'stream','version','provenance'} and previous['stream']=='server' and previous['provenance'] in ('reviewed-legacy-seed','verified-server-release'),'server-previous-stream');need(previous['provenance']!='reviewed-legacy-seed' or previous['version']==LEGACY_SEED,'server-initial-seed');need(build(version)>build(previous['version']) and type(source)is str and HEX.fullmatch(source),'server-version-monotonic-source');need(type(receipt_raw)is bytes and 0<len(receipt_raw)<=1<<20,'server-image-receipt-bound');r=json.loads(receipt_raw,object_pairs_hook=unique);need(type(r)is dict and set(r)=={'format','sourceSha','artifact','images'} and r['format']==2 and r['sourceSha']==source and set(r['images'])=={'app','backup'},'server-image-receipt-source');images={}
 for k,item in r['images'].items():
  config=item['identity']['id'];manifest=item['manifest'];need(type(config)is str and IMAGE.fullmatch(config) and item['identity']['revision']==source and (manifest is None or IMAGE.fullmatch(manifest['digest'])),'server-image-identity');images[k]={'configID':config,'manifestID':None if manifest is None else manifest['digest'],'archiveSHA256':item['archiveSha256']};need(HEX.fullmatch(images[k]['archiveSHA256']),'server-image-archive')
 return {'format':1,'stream':'server','state':'built-not-deployed','version':version,'tag':'server-v'+version,'previousVersion':previous['version'],'sourceSHA256':source,'imageReceiptSHA256':sha(receipt_raw),'images':images}
def verified_deployment(metadata,actual):
 # Trusted actual deployment verifier must observe these facts; this pure
 # plan cannot establish health itself and does not create a tag.
 need(type(metadata)is dict and metadata['stream']=='server' and metadata['state']=='built-not-deployed' and metadata['tag']=='server-v'+metadata['version'],'server-built-metadata');need(type(actual)is dict and set(actual)=={'sourceSHA256','metadataSHA256','imageReceiptSHA256','installedImages','actualHealthSHA256','databaseSchema','markerClearSHA256'} and actual['sourceSHA256']==metadata['sourceSHA256'] and actual['metadataSHA256']==sha(canon(metadata)) and actual['imageReceiptSHA256']==metadata['imageReceiptSHA256'] and all(HEX.fullmatch(actual[k]) for k in ('actualHealthSHA256','markerClearSHA256')),'server-actual-deploy-proof');need(set(actual['installedImages'])=={'app','backup'} and all(actual['installedImages'][k] in {v['configID'],v['manifestID']}-{None} for k,v in metadata['images'].items()),'server-actual-image-id');schema=actual['databaseSchema'];need(type(schema)is dict and set(schema)=={'workspace','messenger'} and all(type(v)is int and v>0 for v in schema.values()),'server-schema-observation')
 return {'format':1,'stream':'server','state':'verified-deployed','version':metadata['version'],'tag':metadata['tag'],'sourceSHA256':metadata['sourceSHA256'],'metadataSHA256':actual['metadataSHA256'],'actualDeployment':actual,'publishAllowedByThisPurePlan':False}
