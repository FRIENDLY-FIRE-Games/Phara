#!/usr/bin/env python3
"""Explicit one-time encrypted workspace recovery point, never the default S3 backend."""
import argparse
from datetime import datetime, timezone, timedelta
import hashlib
import hmac
import importlib.util
import os
from pathlib import Path
import re
import secrets
import shutil
import stat
import subprocess
import sys
import tempfile

_spec=importlib.util.spec_from_file_location('phara_messenger_backup',Path(__file__).with_name('messenger-backup.py'))
shared=importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(shared)
common=shared.common
ROOT=Path('/run/phara-workspace-backups')
DATA=Path('/var/lib/phara')
RECIPIENTS=Path('/run/phara-backup/recipients.txt')
KEY_ENV='PHARA_WORKSPACE_LOCAL_BACKUP_AUTH_KEY'
FIELDS={'format','service','point','schema','postgresMajor','size','sha256'}
LIMIT=shared.MAX_CIPHERTEXT_BYTES
require=common.require


def key_from_env():
    value=os.environ.pop(KEY_ENV,'')
    require(re.fullmatch(r'[0-9a-f]{64}',value) and value!='0'*64,'invalid independent workspace local authentication key')
    return bytes.fromhex(value)


def tag(record,key):
    require(set(record)==FIELDS and len(key)==32 and any(key),'invalid workspace ready marker')
    return hmac.new(key,b'phara-workspace-local-ready-v1\0'+common.json_bytes(record),hashlib.sha256).hexdigest()


def marker(store,point,key):
    common.point_time(point)
    record=store.marker(point)
    require(set(record)==FIELDS|{'authTag'} and record['service']=='workspace-local' and record['format']==1 and
            record['point']==point and type(record['schema']) is int and record['schema']>=49 and
            type(record['postgresMajor']) is int and record['postgresMajor']>=17 and
            type(record['size']) is int and 0<record['size']<LIMIT and
            isinstance(record['sha256'],str) and re.fullmatch(r'[0-9a-f]{64}',record['sha256']) and
            isinstance(record['authTag'],str) and re.fullmatch(r'[0-9a-f]{64}',record['authTag']),
            'invalid workspace recovery metadata')
    require(hmac.compare_digest(record['authTag'],tag({k:record[k] for k in FIELDS},key)),
            'workspace recovery marker authentication failed')
    return record


def configure(command):
    restore=command=='restore'
    project=os.environ.get('PHARA_WORKSPACE_BACKUP_PROJECT','')
    require((re.fullmatch(r'phara-workspace-restore-[a-z0-9]{6,32}',project) if restore else project=='phara-workspace-backup'),
            'explicit isolated workspace backup/restore project required')
    require(os.environ.get('PGHOST')==('restore-postgres' if restore else 'postgres') and
            os.environ.get('PGDATABASE')=='phara' and os.environ.get('PGUSER')=='phara' and
            os.environ.get('PGPORT')=='5432' and os.environ.get('PGPASSWORD'),
            'unexpected workspace database target')
    for name in ('PGHOSTADDR','PGSERVICE','PGSERVICEFILE','PGOPTIONS','PGPASSFILE'):
        os.environ.pop(name,None)
    if not restore:os.environ['PGOPTIONS']='-c default_transaction_read_only=on'
    require(not any(os.environ.get(name) for name in shared.S3_KEYS),'workspace local backup cannot use S3 config')


def create(store,key):
    # One-time tool: never remove existing points automatically. Crash remnants
    # are not a ready point and require a separate reviewed cleanup.
    require(not store._names(),'workspace one-time directory must be empty; retain existing recovery data')
    store._space(LIMIT+65536)
    info=RECIPIENTS.lstat()
    require(stat.S_ISREG(info.st_mode) and info.st_nlink==1 and info.st_size<=65536,'invalid age recipients file')
    with tempfile.TemporaryDirectory(prefix='workspace-backup-',dir=shared.scratch_dir()) as name:
        work=Path(name);dump=work/common.DATABASE;encrypted=work/'archive.age'
        snapshot,images=common.dump_snapshot(dump)
        require(type(snapshot['schema']) is int and snapshot['schema']>=49 and type(snapshot['postgresMajor']) is int and
                snapshot['postgresMajor']>=17,'unsupported workspace schema')
        captured=datetime.fromisoformat(snapshot['capturedAt'])
        require(captured.tzinfo is not None,'snapshot timestamp missing timezone')
        captured=captured.astimezone(timezone.utc)
        point=captured.strftime(common.POINT_FORMAT)+'-'+secrets.token_hex(6)
        snapshot.update(point=point,capturedAt=captured.isoformat())
        require(0<dump.stat().st_size and dump.stat().st_size+sum(i['size']+1024 for i in images)+65536<LIMIT,
                'workspace archive exceeds bounded recovery policy')
        require(not (DATA/'attachments').is_symlink(),'unsafe attachment source directory')
        common.write_archive(encrypted,dump,DATA,snapshot,images,RECIPIENTS)
        dump.unlink()
        with encrypted.open('rb') as source:record=common.digest(source,expected_size=LIMIT-1)
        require(record['size']>0,'empty encrypted workspace archive')
        store.upload(encrypted,store.uri(point,common.OBJECT_SUFFIX))
        store.verify_ciphertext(point,record)
        record.update(format=1,service='workspace-local',point=point,schema=snapshot['schema'],postgresMajor=snapshot['postgresMajor'])
        record['authTag']=tag(record,key)
        ready=work/'ready.json';ready.write_bytes(common.json_bytes(record))
        store.upload(ready,store.uri(point,common.MARKER_SUFFIX))
        require(marker(store,point,key)==record,'workspace recovery marker verification failed')
        print(point)


def status(store,key):
    points=store.points()
    require(len(points)==1,'one committed workspace recovery point required')
    point=next(iter(points))
    record=marker(store,point,key);store._space();store.verify_ciphertext(point,record)
    require(timedelta(0)<=datetime.now(timezone.utc)-common.point_time(point)<common.MAX_AGE,'workspace recovery point is stale')
    require(shared.query('SELECT max(version) FROM phara_schema_migrations')==str(record['schema']) and
            int(shared.query('SHOW server_version_num'))//10000==record['postgresMajor'],'workspace schema changed; a new point is required')
    print(point)


def restore(store,point,key):
    record=marker(store,point,key)
    require(shared.query(shared.EMPTY)=='t','restore target database is not empty')
    require(int(shared.query('SHOW server_version_num'))//10000>=record['postgresMajor'],'restore target PostgreSQL is older')
    target=DATA/'attachments'
    require(DATA.is_dir() and not DATA.is_symlink() and not target.exists() and not target.is_symlink(),
            'fresh isolated workspace attachment volume required')
    require(shutil.disk_usage(DATA).free>=shared.LOCAL_FLOOR+record['size'],'insufficient isolated restore storage')
    with tempfile.TemporaryDirectory(prefix='workspace-restore-',dir=shared.scratch_dir()) as name:
        stage=Path(name);encrypted=stage/'archive.age'
        with encrypted.open('xb') as out,store.download(store.uri(point,common.OBJECT_SUFFIX)) as source:
            actual=common.digest(source,out,record['size'])
        require(actual=={k:record[k] for k in ('sha256','size')},'workspace ciphertext checksum mismatch')
        files=common.unpack(encrypted,stage,'-',point,record)
        encrypted.unlink()
        subprocess.run(['pg_restore','--list',str(stage/common.DATABASE)],check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
        require(shared.query(shared.EMPTY)=='t','restore target no longer empty')
        # Only the intentionally isolated target stores plaintext attachment data;
        # the dump and extraction never leave the non-swappable tmpfs.
        target.mkdir(mode=0o700)
        for part in (stage/'attachments').iterdir():
            with part.open('rb') as source,(target/part.name).open('xb') as out:
                require(common.digest(source,out,expected_size=files['attachments/'+part.name]['size'])==files['attachments/'+part.name],
                        'restored attachment checksum mismatch')
                out.flush();os.fsync(out.fileno())
        common.sync_directory(target);common.sync_directory(DATA)
        subprocess.run(['pg_restore','--no-password','--dbname=phara','--single-transaction','--exit-on-error','--no-owner','--no-privileges',str(stage/common.DATABASE)],
                       check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
        inventory=('phara_attachment_inventory' if shared.query("SELECT to_regclass('phara_attachment_inventory') IS NOT NULL")=='t' else 'phara_document_images')
        expected="\n".join(f"{n[12:]} {files[n]['size']}" for n in sorted(files) if n.startswith('attachments/'))
        require(shared.query(f"SELECT id || ' ' || size FROM {inventory} ORDER BY id")==expected and
                shared.query('SELECT max(version) FROM phara_schema_migrations')==str(record['schema']),
                'restored workspace inventory differs from archive; do not activate')
    print(point)


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    commands=parser.add_subparsers(dest='command',required=True)
    for command in ('create','status'):commands.add_parser(command)
    commands.add_parser('restore').add_argument('point')
    args=parser.parse_args();os.umask(0o077)
    try:
        configure(args.command);key=key_from_env();shared.scratch_dir()
        with shared.LocalStore(write=args.command=='create',restore=args.command=='restore',root=ROOT) as store:
            if args.command=='create':create(store,key)
            elif args.command=='status':status(store,key)
            else:restore(store,args.point,key)
    except common.BackupError as error:
        # Legacy archive errors contain attachment IDs; never print them.
        print('Workspace recovery refused; check schema, capacity, isolation and authenticated recovery point.',file=sys.stderr);return 1
    except (OSError,ValueError,TypeError,KeyError,subprocess.CalledProcessError):
        print('Workspace recovery operation failed.',file=sys.stderr);return 1
    return 0


if __name__=='__main__':sys.exit(main())
