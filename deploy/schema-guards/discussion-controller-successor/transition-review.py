"""Pure staged review contract; no host, Docker, credentials or side effects."""
import copy, hashlib, json, re

KEY="PHARA_MESSENGER_DISCUSSIONS_ENABLED"
class Refused(ValueError): pass
def need(ok):
    if not ok: raise Refused('discussion controller transition refused')
def canonical(x):return json.dumps(x,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(x):return hashlib.sha256(x).hexdigest()
def edit(raw):
    need(type(raw) is bytes and 0<len(raw)<=16384 and raw.endswith(b'\n') and b'\r' not in raw and b'\0' not in raw)
    raw.decode('ascii');lines=raw.splitlines(keepends=True);k=KEY.encode();matched=[i for i,line in enumerate(lines) if re.match(rb'^\s*(?:export\s+)?'+k+rb'\s*=',line)];need(len(matched)<=1)
    if matched:
        i=matched[0];need(lines[i]==k+b'=false\n');lines[i]=k+b'=true\n'
    else:lines.append(k+b'=true\n')
    return b''.join(lines)
def render_pair(off,on):
    a,b=copy.deepcopy(off),copy.deepcopy(on)
    for r,value in ((a,'false'),(b,'true')):
        e=r['services']['messenger']['environment'];need(e.pop(KEY,None)==value and e.get('PHARA_MESSENGER_CHANNEL_INFO_ENABLED')=='true')
        # Whole rendered topology/env compared below; no optional delivery toggle,
        # no new overlay, build, pull or DB/SFU change may ride with activation.
    need(a==b)
def verify_sources(manifest,old,new):
    need(old==manifest['oldSourceMap'] and new==manifest['newSourceMap'] and sha(canonical(old))==manifest['oldSourceMapSHA'] and sha(canonical(new))==manifest['newSourceMapSHA'])
    need(set(old)==set(new) and {k for k in old if old[k]!=new[k]}==set(manifest['files']))
    for k,v in manifest['files'].items():need(old[k]==v['old'] and new[k]==v['new'])
def reanchor(old,new,manifest,enabled,changed_id):
    for r in (old,new):
        need(type(r) is dict and {'release','schema','sources','anchors','network'}<=set(r) and type(r['anchors']) is dict and type(r['network']) is dict and {'app','messenger'}<=set(r['anchors']) and all(type(r['anchors'][k]) is dict and 'id' in r['anchors'][k] for k in ('app','messenger')) and 'members' in r['network'])
    a,b=copy.deepcopy(old),copy.deepcopy(new)
    need(a['schema']==b['schema']==manifest['schema'] and a['release']==b['release']==manifest['baseRelease'])
    if enabled:verify_sources(manifest,a.pop('sources'),b.pop('sources'))
    else:need(a.pop('sources')==manifest['newSourceMap'] and b.pop('sources')==manifest['newSourceMap'])
    oldid=a['anchors']['messenger'].pop('id');newid=b['anchors']['messenger'].pop('id')
    need(re.fullmatch('[a-f0-9]{64}',oldid) and re.fullmatch('[a-f0-9]{64}',newid) and ((oldid!=newid)==changed_id))
    for r,i in ((a,oldid),(b,newid)): need(r['network'].pop('members')==sorted([r['anchors']['app']['id'],i]))
    need(a==b)
