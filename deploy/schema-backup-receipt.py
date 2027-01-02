#!/usr/bin/env python3
"""Read-only authenticated backup status receipt / isolated restore receipt.

Adapter around the exact existing reviewed backup helper stack. It does not
change archive, marker, capture or restore implementation. The caller must
supply the authenticated release's expected helper-stack digest; production
migration is never authorized by a receipt alone.
"""
import contextlib,hashlib,importlib.util,io,json,os,pathlib,re,stat,sys,time

ROOT=pathlib.Path('/opt/phara')
HEX=re.compile('[a-f0-9]{64}')
POINT=re.compile('[0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}')
class Refused(ValueError):pass
def need(ok):
    if not ok:raise Refused('schema recovery receipt refused')
def canonical(x):return json.dumps(x,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def stack_digest(service,root=ROOT):
    names=['backup.py','messenger-backup.py']
    if service=='workspace':names.append('workspace-local-backup.py')
    records={}
    for name in names:
        p=root/name;s=p.lstat()
        need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and not p.is_symlink() and 0<s.st_size<=1024*1024)
        records[name]=sha(p.read_bytes())
    return sha(canonical(records))
def load(service,expected):
    need(service in ('workspace','messenger') and type(expected) is str and HEX.fullmatch(expected) and stack_digest(service)==expected)
    path=ROOT/('workspace-local-backup.py' if service=='workspace' else 'messenger-backup.py')
    spec=importlib.util.spec_from_file_location('schema_receipt_backup',path);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);return m
def receipt(service,record,stack,scope=None):
    need(service in ('workspace','messenger') and type(record) is dict and POINT.fullmatch(record['point']) and type(record['schema']) is int and record['schema']>=1 and type(record['postgresMajor']) is int and record['postgresMajor']>=17 and HEX.fullmatch(record['sha256']) and HEX.fullmatch(stack))
    out={'format':1,'service':service,'point':record['point'],'schema':record['schema'],'postgresMajor':record['postgresMajor'],'ciphertextSHA256':record['sha256'],'authenticatedMarkerSHA256':sha(canonical(record)),'helperStackSHA256':stack}
    if service=='messenger':
        need(type(scope) is str and record['serverScope']==scope)
        out['scopeSHA256']=sha(scope.encode('ascii'))
    elif record['schema'] in (71,72,73,74,75):
        need(type(scope) is str and re.fullmatch('[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}',scope) and scope!='00000000-0000-0000-0000-000000000000')
        out['scopeSHA256']=sha(scope.encode('ascii'))
    return out
def run(service,operation,expected,point=None):
    need(operation in ('status','restore') and ((operation=='status' and point is None) or (operation=='restore' and type(point) is str and POINT.fullmatch(point))))
    m=load(service,expected);os.umask(0o077)
    # Status helpers authenticate the marker, verify local ciphertext, enforce
    # freshness and current live DB/schema/scope. Preserve their existing
    # stdout contract privately and publish only bounded nonsecret receipt.
    if service=='workspace':
        m.configure(operation);key=m.key_from_env();m.shared.scratch_dir()
        storage=m.shared.LocalStore(write=False,restore=operation=='restore',root=m.ROOT)
        with storage as store:
            if operation=='status':
                out=io.StringIO()
                with contextlib.redirect_stdout(out):m.status(store,key)
                point=out.getvalue().strip();need(POINT.fullmatch(point))
            record=m.marker(store,point,key)
            if operation=='restore':
                out=io.StringIO()
                with contextlib.redirect_stdout(out):m.restore(store,point,key)
                need(out.getvalue().strip()==point)
            # Bind current authenticated source/independent restored scope for
            # both post-M070 pair sides, not a caller-supplied scope.
            scope=m.shared.query('SELECT server_scope::text FROM public.phara_platform_config WHERE singleton') if record['schema'] in (71,72,73,74,75) else None
            result=receipt(service,record,expected,scope)
    else:
        scope=m.configuration();key=m.auth_key();m.scratch_dir()
        # Current reviewed local backend only: remote status does not verify
        # whole ciphertext, so cannot qualify for a migration receipt.
        need(m.storage_backend()=='local')
        with m.LocalStore(write=False,restore=operation=='restore') as store:
            if operation=='status':
                os.environ['PGOPTIONS']='-c default_transaction_read_only=on'
                out=io.StringIO()
                with contextlib.redirect_stdout(out):m.status(store,scope,key)
                text=out.getvalue().strip();parts=text.split()
                need(len(parts)==2 and POINT.fullmatch(parts[0]) and re.fullmatch('[0-9]+s',parts[1]));point=parts[0]
            record=m.marker_record(store,point,scope,key)
            if operation=='restore':
                out=io.StringIO()
                with contextlib.redirect_stdout(out):m.restore(store,scope,point,key)
                need(out.getvalue().strip()==point)
            result=receipt(service,record,expected,scope)
    if operation=='restore':
        project=os.environ.get('PHARA_WORKSPACE_BACKUP_PROJECT' if service=='workspace' else 'PHARA_MESSENGER_RESTORE_PROJECT','')
        need(re.fullmatch('phara-'+service+'-restore-[a-z0-9]{6,32}',project))
        result.update(isolatedRestoreVerified=True,restoreProjectSHA256=sha(project.encode('ascii')),verifiedAt=int(time.time()))
    return result
if __name__=='__main__':
    try:
        need(len(sys.argv) in (4,5))
        result=run(*sys.argv[1:]);sys.stdout.buffer.write(canonical(result)+b'\n')
    except Exception:
        sys.exit('Schema recovery receipt refused; verify exact helper, authenticated point and isolated restore')
