#!/usr/bin/env python3
"""Derive Linux fixture-only target helper stack from exact ordinary source. No DB/secret access."""
import argparse, hashlib, json, pathlib, re
HERE=pathlib.Path(__file__).resolve().parent
ROOT=HERE.parents[2]
BASE={'backup.py':'e71d71cb71100e9990dcede8bab5f1bd8096b5cbcf1a0198882e5f56c0452072','messenger-backup.py':'ca4a5df1a33d89ab071f87f0004641c4b6f462c8925f957b8a789e6da9cbc0f8','workspace-local-backup.py':'e1c5eddaa6fd63c584ea49bd6f76f690a6859100728f51a8cb260845f931d9d5'}
def sha(raw):return hashlib.sha256(raw).hexdigest()
def need(ok):
    if not ok:raise ValueError('exact fixture helper derivation refused')
def change(text,old,new,count=1):
    need(text.count(old)==count);return text.replace(old,new)
def retire_body(filename):
    raw=(HERE/filename).read_text(encoding='utf-8');start=raw.index('SET LOCAL search_path=pg_catalog;');end=raw.rindex('COMMIT;');return raw[start:end]
def support():return (HERE/'target-helper-support.review.py').read_text(encoding='utf-8')+'\n'
def workspace(src):
    src=change(src,"if record['schema']==71:verify_m071_dump_inventory(stage/common.DATABASE)","if record['schema']==72:verify_m071_dump_inventory(stage/common.DATABASE)")
    # The source snapshot body is exact current helper with ONLY its explicit target
    # version and exclusions changed. No future/older fallback inside target review.
    start=src.index('def m071_dump_snapshot(destination):');end=src.index('\n\ndef restore_m071_acl():',start)
    dump=src[start:end];a=dump.index("    if schema!='71':");b=dump.index('    m071_pins()',a)
    dump=dump[:a]+"    require(schema=='72','quiet fixture requires exact target workspace72')\n"+dump[b:]
    dump=change(dump,"snapshot.get('schema')==71","snapshot.get('schema')==72")
    dump=change(dump,"for t in M071_VOLATILE","for t in QUIET_OWNER_VOLATILE")
    dump=change(dump,'    m071_pins()','    quiet_pins()')
    src=src[:start]+dump+src[end:]
    adapter=r'''
# Review-only replacement hooks, all ordinary helper sources remain unchanged.
_quiet_base_configure=configure
_quiet_base_marker=marker

def configure(command):
    quiet_review_guard();quiet_pins();_quiet_base_configure(command)

def marker(store,point,key):
    record=_quiet_base_marker(store,point,key)
    require(record['schema']==72,'quiet target requires exact workspace72 point')
    return record

def require_reviewed_restore_schema(schema):
    require(type(schema) is int and schema==72,'unreviewed workspace target schema')
    quiet_pins()

def verify_voice_m069_capture(schema):
    require_reviewed_restore_schema(schema);verify_m071_catalog()

def verify_m071_dump_inventory(path):
    extras=set(M071_DURABLE)-set(QUIET_OWNER_DURABLE)
    quiet_dump_inventory(path,'owner',sorted(extras))

def _repin72(sql):
    # Exact old catalog query bodies preserved; modify only standalone version
    # checks, never arbitrary newer schema. Old Board predicate includes 70,71.
    sql=sql.replace('71 IN(70,71)','72 IN(72)')
    return re.sub(r'(?<![A-Za-z0-9])71(?![A-Za-z0-9])','72',sql)

def verify_m071_catalog(snapshot=None,acl=True):
    quiet_verify('owner',snapshot)
    pins=m071_pins()
    require(m071_query(VOICE_M069_CATALOG_QUERY,snapshot,public=True)==pins['voice'] and m071_query(M071_BOARD_CATALOG,snapshot)==pins['board'],'unchanged voice/Board catalogue mismatch')
    # The independently measured owner31 catalog includes all 11 prior M070
    # tables, exact column/check/index shape, strict private owner ACL and
    # newly added tables. The old 11-only prefix guard cannot admit new names.
    if acl:
        require(m071_query(_repin72(M071_RANK_ACL),snapshot)=='t' and m071_query(_repin72(M071_VOICE_ACL),snapshot,public=True)=='t' and m071_query(_repin72(M071_BOARD_ACL),snapshot)=='t','historical rank/voice/Board ACL mismatch')

def restore_known_acl(schema):
    require_reviewed_restore_schema(schema);verify_m071_catalog(acl=False)
    sql=VOICE_M069_RESTORE
    for old,new,count in (('expected <> 69','expected <> 72',1),('::integer <> 69','::integer <> 72',2),('migrations)<>69','migrations)<>72',1),('generate_series(1,69)','generate_series(1,72)',1)):
        require(sql.count(old)==count,'exact M069 recovery predecessor changed');sql=sql.replace(old,new)
    sql+="\nSELECT set_config('phara.board_m071_restore_review','isolated-m071-recovery-only',true);\n"+_repin72(M071_BOARD_RESTORE)+QUIET_RESTORE_OWNER
    subprocess.run(common.PSQL+['--dbname=phara','--single-transaction','--set=workspace_schema=72','--file=-'],input=sql.encode('utf-8'),check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
    verify_m071_catalog()
'''
    injection=support()+'\nQUIET_RESTORE_OWNER='+repr(retire_body('retire-owner-synthetic.psql'))+'\n'+adapter+'\n'
    return change(src,'\ndef main():','\n'+injection+'\ndef main():')
def messenger(src):
    src=change(src,'type(schema) is int and schema>=7','type(schema) is int and schema==10')
    src=change(src,"type(value.get('schema')) is int and value['schema']>=7","type(value.get('schema')) is int and value['schema']==10")
    src=change(src,"type(record.get('schema')) is int and record['schema']>=7","type(record.get('schema')) is int and record['schema']==10")
    src=change(src,"info=metadata(value.get('meta'),scope)","info=metadata(value.get('meta'),scope)\n        quiet_verify('messenger',snapshot)")
    anchor="child.stdin.write('ROLLBACK;\\n\\\\q\\n');child.stdin.close();common.checked(child,'messenger snapshot')"
    src=change(src,anchor,"quiet_dump_inventory(destination,'messenger')\n        "+anchor)
    src=change(src,"print(f'{point} {int(age.total_seconds())}s')","quiet_verify('messenger')\n    print(f'{point} {int(age.total_seconds())}s')")
    src=change(src,"subprocess.run(['pg_restore','--list',str(dump)],check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)","quiet_dump_inventory(dump,'messenger')")
    anchor="require(restored['schema']==manifest['schema'] and restored['counts']==manifest['counts'],'restored messenger inventory differs from manifest; do not activate')"
    src=change(src,anchor,anchor+"\n        quiet_verify('messenger')\n        subprocess.run(common.PSQL+['--dbname=messenger','--single-transaction','--file=-'],input=QUIET_RESTORE_MESSENGER.encode('utf-8'),check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)\n        quiet_verify('messenger')")
    adapter=r'''
_quiet_base_configuration=configuration

def configuration():
    quiet_review_guard();quiet_pins();scope=_quiet_base_configuration()
    require(scope==QUIET_SCOPE and storage_backend()=='local','quiet fixture requires fixed synthetic local Messenger scope')
    return scope
'''
    injection=support()+'\nQUIET_RESTORE_MESSENGER='+repr(retire_body('retire-messenger-synthetic.psql'))+'\n'+adapter+'\n'
    return change(src,'\ndef main():','\n'+injection+'\ndef main():')
def build(out):
    need(not out.exists());out.mkdir(mode=0o700)
    base={}
    for name,digest in BASE.items():
        raw=(ROOT/'deploy'/name).read_bytes();need(sha(raw)==digest);base[name]=raw.decode('utf-8')
    # Workspace imports the generated Messenger module only for unchanged
    # LocalStore/scratch/process utilities. Its target-only guard applies only
    # when Messenger entrypoints are invoked, never at import.
    generated={'backup.py':base['backup.py'],'messenger-backup.py':messenger(base['messenger-backup.py']),'workspace-local-backup.py':workspace(base['workspace-local-backup.py'])}
    pins={}
    for name,text in generated.items():
        compile(text,name,'exec');raw=text.encode('utf-8');path=out/name;path.write_bytes(raw)
        # Only generated nonsecret source is readable to container uid10001.
        # Parent stays 0700, bind remains read-only, exact bytes unchanged.
        path.chmod(0o644);pins[name]=sha(raw)
    (out/'helper-source.json').write_text(json.dumps(pins,sort_keys=True,separators=(',',':'))+'\n',encoding='ascii')
    return pins
if __name__=='__main__':
    p=argparse.ArgumentParser();p.add_argument('output',type=pathlib.Path);a=p.parse_args();print(json.dumps(build(a.output),sort_keys=True,separators=(',',':')))