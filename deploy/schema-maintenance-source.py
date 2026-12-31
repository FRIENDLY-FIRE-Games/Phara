#!/usr/bin/env python3
"""Exact source-registered numbered maintenance execution plan.

All SQL/catalog paths and expected values come from authenticated staged
registry source. No arbitrary local manifest SQL or generic version override.
"""
import hashlib,json,pathlib,re,stat
from datetime import datetime,timezone

HEX=re.compile('[a-f0-9]{64}')
POINT=re.compile('[0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}')
KINDS=('workspace','messenger')
class Refused(ValueError):pass
def need(ok):
    if not ok:raise Refused('registered schema maintenance refused')
def canonical(x):return json.dumps(x,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def hex64(x):return type(x) is str and HEX.fullmatch(x) is not None
def pin(x):
    need(type(x) is dict and set(x)==set(KINDS) and all(type(n) is int and 1<=n<=1024 for n in x.values()))
    return tuple(x[k] for k in KINDS)
def source_bytes(stage,name,expected):
    need(type(name) is str and (re.fullmatch(r'(?:cmd/phara/migrations/|internal/messenger/migrations/|internal/visualboard/sql/|internal/auth/|internal/schema71/sql/|internal/schema72/sql/|deploy/schema-guards/)[a-zA-Z0-9_.-]+\.(?:sql|query|json)',name) or re.fullmatch(r'internal/schema11/sql/messenger-(?:catalog11|acl11|quiet-catalog11)\.query',name)) and hex64(expected))
    p=stage/name;s=p.lstat()
    need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and not p.is_symlink() and 0<s.st_size<=1024*1024)
    raw=p.read_bytes();need(sha(raw)==expected);return raw
def registry_entry(stage,registry,old,target):
    a,b=pin(old),pin(target);need(all(y>=x for x,y in zip(a,b)) and a!=b)
    matches=[r for r in registry if r.get('oldSchema')==old and r.get('targetSchema')==target]
    need(len(matches)==1);r=matches[0]
    need(set(r)=={'oldSchema','targetSchema','steps','oldChecks','targetChecks','backupStacks'})
    expected=[(k,v) for k,x,y in zip(KINDS,a,b) for v in range(x+1,y+1)]
    need(type(r['steps']) is list and 0<len(r['steps'])<=128)
    manifest=[];approval={}
    for e in r['steps']:
        need(type(e) is dict and set(e)=={'kind','version','sqlPath','sqlSHA256','catalogSHA256','aclSHA256','backupCompatibilityPath','backupCompatibilitySHA256','approvalSHA256'})
        need(e['kind'] in KINDS and type(e['version']) is int and all(hex64(e[k]) for k in ('sqlSHA256','catalogSHA256','aclSHA256','backupCompatibilitySHA256','approvalSHA256')))
        source_bytes(stage,e['sqlPath'],e['sqlSHA256']);source_bytes(stage,e['backupCompatibilityPath'],e['backupCompatibilitySHA256'])
        manifest.append({k:e[k] for k in ('kind','version','sqlSHA256','catalogSHA256','aclSHA256','backupCompatibilitySHA256')})
        approval[(e['kind'],e['version'])]=e['approvalSHA256']
    need([(x['kind'],x['version']) for x in manifest]==expected)
    for field in ('oldChecks','targetChecks'):
        checks=r[field];need(type(checks) is list and 4<=len(checks)<=32)
        kinds=set()
        for c in checks:
            need(type(c) is dict and set(c)=={'kind','type','role','queryPath','querySHA256','expected'} and c['kind'] in KINDS and c['type'] in ('catalog','acl'))
            need(c['role'] in (('phara',) if c['kind']=='workspace' else ('phara_messenger','phara_messenger_bootstrap')) and c['queryPath'].endswith(('.sql','.query')))
            need((c['type']=='catalog' and hex64(c['expected'])) or (c['type']=='acl' and c['expected']=='t'))
            source_bytes(stage,c['queryPath'],c['querySHA256']);kinds.add((c['kind'],c['type']))
        need(kinds=={(k,t) for k in KINDS for t in ('catalog','acl')})
    # Every migration step's declared target catalog and ACL must be present
    # among the source-pinned target verifier checks. No registration based
    # solely on a contiguous integer ledger.
    for e in manifest:
        need(any(c['kind']==e['kind'] and c['type']=='catalog' and c['expected']==e['catalogSHA256'] for c in r['targetChecks']))
        need(any(c['kind']==e['kind'] and c['type']=='acl' and c['querySHA256']==e['aclSHA256'] for c in r['targetChecks']))
    stacks=r['backupStacks']
    need(type(stacks) is dict and set(stacks)=={'old','target'} and all(type(x) is dict and set(x)==set(KINDS) and all(hex64(y) for y in x.values()) for x in stacks.values()))
    return r,manifest,approval
def verify_pair(status,restored,old,stacks,now,window):
    need(type(window) is dict and set(window)=={'start','end'} and all(type(x) is int for x in window.values()) and 0<=window['end']-window['start']<=1800 and 0<=now-window['end']<86400)
    need(type(status) is dict and type(restored) is dict and set(status)==set(KINDS) and set(restored)==set(KINDS))
    for k in KINDS:
        s,t=status[k],restored[k]
        base={'format','service','point','schema','postgresMajor','ciphertextSHA256','authenticatedMarkerSHA256','helperStackSHA256'}
        if k=='messenger' or old[k] in (71,72):base|={'scopeSHA256'}
        need(type(s) is dict and type(t) is dict and set(s)==base and set(t)==base|{'isolatedRestoreVerified','restoreProjectSHA256','verifiedAt'})
        need(all(s[n]==t[n] for n in base) and s['format']==1 and s['service']==k and POINT.fullmatch(s['point']) and s['schema']==old[k] and type(s['postgresMajor']) is int and s['postgresMajor']>=17)
        need(all(hex64(s[n]) for n in ('ciphertextSHA256','authenticatedMarkerSHA256','helperStackSHA256')) and s['helperStackSHA256']==stacks[k])
        if 'scopeSHA256' in base:need(hex64(s['scopeSHA256']))
        captured=int(datetime.strptime(s['point'].split('-')[0],'%Y%m%dT%H%M%SZ').replace(tzinfo=timezone.utc).timestamp())
        need(window['start']<=captured<=window['end'] and t['isolatedRestoreVerified'] is True and hex64(t['restoreProjectSHA256']) and type(t['verifiedAt']) is int and captured<=t['verifiedAt']<=now and now-t['verifiedAt']<=86400)
    need(restored['workspace']['restoreProjectSHA256']!=restored['messenger']['restoreProjectSHA256'])
    if old['workspace'] in (71,72):need(status['workspace']['scopeSHA256']==status['messenger']['scopeSHA256'])
    return sha(canonical(status)),sha(canonical(restored))
def approvals(kind,approval):
    need(kind in KINDS)
    prefix='PHARA_WORKSPACE_M' if kind=='workspace' else 'PHARA_MESSENGER_M'
    # The only variable names and values that can reach the migration command
    # are derived from reviewed registered source entries, never local plan.
    return tuple(x for (k,v),h in sorted(approval.items()) if k==kind for x in ('-e',prefix+('%03d'%v)+'_APPROVAL='+h))
