#!/usr/bin/env python3
"""Independent encrypted messenger recovery points. Existing workspace format is unchanged."""
import argparse
from datetime import datetime, timedelta, timezone
import io
import hashlib
import hmac
import stat
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import subprocess
import sys
import tarfile
import tempfile

import importlib.util
_common_spec=importlib.util.spec_from_file_location('phara_backup_common',Path(__file__).with_name('backup.py'))
common=importlib.util.module_from_spec(_common_spec)
_common_spec.loader.exec_module(common)

SERVICE = 'messenger'
FORMAT = 2
SCRATCH = Path('/run/phara-messenger-scratch')
SCRATCH_BYTES = 256 << 20
SCRATCH_RESERVE = 64 << 20
MAX_CIPHERTEXT_BYTES = (SCRATCH_BYTES - SCRATCH_RESERVE) // 2
AUTH_KEY_ENV = 'PHARA_MESSENGER_BACKUP_AUTH_KEY'
MARKER_FIELDS = {'format','service','serverScope','point','schema','postgresMajor','sha256','size'}
AUTH_DOMAIN = b'phara-messenger-ready-v2\0'

UUID = re.compile(r'[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}')
# M007 stable metadata/key counts, not content. pg_dump includes the entire DB.
TABLES = ('messenger_channels','messenger_channel_members','messenger_messages',
          'messenger_receipt_checkpoints','messenger_receipt_ranges','messenger_message_reactions',
          'messenger_message_hides','messenger_channel_pins','messenger_message_refs',
          'messenger_webhook_inbox')
COUNTS = 'json_build_object(' + ','.join("'%s',(SELECT count(*) FROM %s)" % (t,t) for t in TABLES) + ')'
META = "json_build_object('serverScope',(SELECT server_scope::text FROM messenger_platform_config WHERE singleton)," \
       "'schema',(SELECT max(version) FROM messenger_schema_migrations),'postgresMajor',current_setting('server_version_num')::integer / 10000," \
       "'capturedAt',clock_timestamp(),'counts'," + COUNTS + ')'
EMPTY = """SELECT NOT EXISTS (
 SELECT 1 FROM pg_namespace n WHERE n.nspname !~ '^pg_' AND n.nspname NOT IN ('public','information_schema')
 UNION ALL SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'
 UNION ALL SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public'
 UNION ALL SELECT 1 FROM pg_extension e WHERE e.extname<>'plpgsql');"""


def require(ok, message):
    common.require(ok, message)


def auth_key():
    # Consume before spawning pg_dump/age/aws; no inherited key in child tools.
    raw=os.environ.pop(AUTH_KEY_ENV,'')
    require(re.fullmatch(r'[0-9a-f]{64}',raw) and raw!='0'*64,'missing or invalid independent messenger backup authentication key')
    return bytes.fromhex(raw)


def marker_tag(record, key):
    require(type(key) is bytes and len(key)==32 and any(key),'invalid messenger backup authentication key')
    require(set(record)==MARKER_FIELDS,'invalid messenger ready metadata fields')
    return hmac.new(key,AUTH_DOMAIN+common.json_bytes(record),hashlib.sha256).hexdigest()


def scratch_mount_valid(mountinfo):
    # Linux mountinfo is kernel-generated; no configurable mount paths or fallback.
    matches=[]
    for line in mountinfo.splitlines():
        left,separator,right=line.partition(' - ')
        fields=left.split(); after=right.split()
        if separator and len(fields)>=6 and fields[4]==str(SCRATCH) and len(after)==3:
            matches.append(after[0]=='tmpfs' and {'nosuid','nodev','noexec'}<=set(fields[5].split(',')) and 'noswap' in after[2].split(','))
    return matches==[True]


def scratch_dir():
    require(scratch_mount_valid(Path('/proc/self/mountinfo').read_text(encoding='ascii')),'messenger scratch must be an exact non-swappable tmpfs mount')
    identity=SCRATCH.lstat()
    require(stat.S_ISDIR(identity.st_mode) and not SCRATCH.is_symlink() and identity.st_uid==os.geteuid() and stat.S_IMODE(identity.st_mode)==0o700,'invalid messenger scratch ownership or permissions')
    # Linux cgroup v2: require no process-memory swap, too. Unsupported hosts
    # must pass a reviewed equivalent deployment before using this backup.
    require(Path('/sys/fs/cgroup/memory.swap.max').read_text(encoding='ascii').strip()=='0','messenger backup container swap must be disabled')
    require(Path('/sys/fs/cgroup/memory.max').read_text(encoding='ascii').strip()==str(512<<20),'invalid messenger backup container memory bound')
    available=re.search(r'^MemAvailable:\s+([0-9]+) kB$',Path('/proc/meminfo').read_text(encoding='ascii'),re.MULTILINE)
    require(available and int(available.group(1))>=786432,'insufficient memory headroom for messenger recovery scratch')
    capacity=shutil.disk_usage(SCRATCH)
    require(capacity.total==SCRATCH_BYTES and capacity.free>=SCRATCH_BYTES-SCRATCH_RESERVE,'messenger scratch capacity unavailable')
    return SCRATCH


def configuration():
    scope = os.environ.get('PHARA_PLATFORM_SCOPE','')
    require(UUID.fullmatch(scope) and scope != '00000000-0000-0000-0000-000000000000','invalid messenger scope')
    require(os.environ.get('PGHOST') == 'messenger-postgres' and os.environ.get('PGDATABASE') == 'messenger' and
            os.environ.get('PGUSER') == 'phara_messenger','backup must target the independent messenger database')
    # Do not let an inherited libpq address/service override the isolated host.
    for key in ('PGHOSTADDR','PGSERVICE','PGSERVICEFILE','PGOPTIONS','PGPASSFILE'):
        os.environ.pop(key,None)
    os.environ.update(PGPORT='5432',PGSSLMODE='disable')
    prefix=os.environ.get('PHARA_BACKUP_PREFIX','').rstrip('/')
    require(prefix.endswith('/messenger'),'dedicated messenger backup prefix must end in /messenger')
    return scope


def query(sql):
    return subprocess.check_output(common.PSQL+['-c',sql],text=True,encoding='utf-8',stderr=subprocess.DEVNULL).strip()


def metadata(value, scope):
    require(isinstance(value,dict) and value.get('serverScope') == scope and type(value.get('schema')) is int and value['schema']>=7 and
            type(value.get('postgresMajor')) is int and value['postgresMajor']>=17,'messenger scope/schema metadata mismatch')
    counts=value.get('counts')
    require(isinstance(counts,dict) and set(counts)==set(TABLES) and all(type(n) is int and n>=0 for n in counts.values()),'invalid messenger inventory')
    stamp=datetime.fromisoformat(value['capturedAt'])
    require(stamp.tzinfo is not None,'messenger snapshot timestamp missing timezone')
    return value


def marker_record(store, point, scope, key, size=None):
    common.point_time(point)
    record=store.marker(point,size)
    require(isinstance(record,dict) and set(record)==MARKER_FIELDS|{'authTag'} and record.get('point')==point and
            record.get('service')==SERVICE and record.get('serverScope')==scope and record.get('format')==FORMAT and
            type(record.get('schema')) is int and record['schema']>=7 and type(record.get('postgresMajor')) is int and record['postgresMajor']>=17 and
            type(record.get('size')) is int and 0<record['size']<MAX_CIPHERTEXT_BYTES and (size is None or size==record['size']) and
            isinstance(record.get('sha256'),str) and re.fullmatch(r'[0-9a-f]{64}',record['sha256']) and
            isinstance(record.get('authTag'),str) and re.fullmatch(r'[0-9a-f]{64}',record['authTag']),'invalid messenger recovery metadata')
    expected=marker_tag({k:record[k] for k in MARKER_FIELDS},key)
    require(hmac.compare_digest(record['authTag'],expected),'messenger recovery metadata authentication failed')
    return record


def dump_snapshot(destination,scope):
    # Same exported PostgreSQL snapshot for metadata and entire custom dump.
    with common.process(common.PSQL,stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,text=True,encoding='utf-8') as child:
        child.stdin.write("BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;\nSELECT json_build_object('snapshot',pg_export_snapshot(),'meta',"+META+");\n")
        child.stdin.flush()
        line=child.stdout.readline()
        require(line,'could not export messenger snapshot')
        value=json.loads(line);snapshot=value.get('snapshot')
        require(isinstance(snapshot,str) and re.fullmatch(r'[0-9A-Fa-f-]{1,128}',snapshot),'invalid exported snapshot')
        info=metadata(value.get('meta'),scope)
        subprocess.run(['pg_dump','--no-password','--format=custom','--no-owner','--no-privileges','--snapshot='+snapshot,'--file='+str(destination)],check=True,stderr=subprocess.DEVNULL)
        child.stdin.write('ROLLBACK;\n\\q\n');child.stdin.close();common.checked(child,'messenger snapshot')
    return info


def write_tar(output,dump,info):
    manifest={'format':FORMAT,'service':SERVICE,**info,'files':{}}
    with tarfile.open(fileobj=output,mode='w|') as archive:
        with dump.open('rb') as source:
            manifest['files'][common.DATABASE]=common.add_member(archive,common.DATABASE,dump.stat().st_size,source)
        content=common.json_bytes(manifest)
        common.add_member(archive,common.MANIFEST,len(content),io.BytesIO(content))


def unpack_tar(source,stage,marker,scope):
    files={};manifest=None
    with tarfile.open(fileobj=source,mode='r|') as archive:
        for entry in archive:
            require(entry.isfile() and entry.size>0 and entry.name in (common.DATABASE,common.MANIFEST),'unexpected messenger archive member')
            require(entry.size<=marker['size'],'messenger archive member exceeds encrypted size')
            part=archive.extractfile(entry)
            if entry.name==common.MANIFEST:
                require(manifest is None and entry.size<=65536,'duplicate or oversized messenger manifest')
                manifest=json.load(part)
            else:
                require(entry.name not in files,'duplicate messenger database dump')
                with (stage/entry.name).open('xb') as target:
                    files[entry.name]=common.digest(part,target,expected_size=entry.size)
                require(files[entry.name]['size']==entry.size,'incomplete messenger database dump')
    require(isinstance(manifest,dict) and manifest.get('format')==FORMAT and manifest.get('service')==SERVICE and
            manifest.get('point')==marker['point'] and manifest.get('serverScope')==scope and
            manifest.get('schema')==marker['schema'] and manifest.get('postgresMajor')==marker['postgresMajor'] and
            manifest.get('files')==files and common.DATABASE in files,'messenger archive manifest mismatch')
    return metadata(manifest,scope)


def create(store,scope,recipients,key):
    require(recipients.is_file(),'age recipients file is missing')
    with tempfile.TemporaryDirectory(prefix='phara-messenger-backup-',dir=scratch_dir()) as name:
        work=Path(name);dump=work/common.DATABASE;encrypted=work/'archive.age';marker=work/'ready.json'
        info=dump_snapshot(dump,scope)
        require(0<dump.stat().st_size<MAX_CIPHERTEXT_BYTES and shutil.disk_usage(work).free>MAX_CIPHERTEXT_BYTES,'messenger dump exceeds bounded recovery scratch capacity')
        captured=datetime.fromisoformat(info['capturedAt']).astimezone(timezone.utc)
        point=captured.strftime(common.POINT_FORMAT)+'-'+secrets.token_hex(6)
        info.update(point=point,capturedAt=captured.isoformat())
        with encrypted.open('xb') as out, common.process(['age','--encrypt','--recipients-file',str(recipients)],stdin=subprocess.PIPE,stdout=out,stderr=subprocess.DEVNULL) as child:
            write_tar(child.stdin,dump,info);child.stdin.close();common.checked(child,'messenger encryption')
        dump.unlink()
        with encrypted.open('rb') as stream: record=common.digest(stream,expected_size=MAX_CIPHERTEXT_BYTES-1)
        require(record['size']>0,'empty encrypted messenger recovery point')
        uri=store.uri(point,common.OBJECT_SUFFIX);store.upload(encrypted,uri)
        with store.download(uri) as stream: uploaded=common.digest(stream,expected_size=record['size'])
        require(uploaded==record,'encrypted messenger copy failed verification')
        record.update(format=FORMAT,service=SERVICE,serverScope=scope,point=point,schema=info['schema'],postgresMajor=info['postgresMajor'])
        record['authTag']=marker_tag(record,key)
        marker.write_bytes(common.json_bytes(record));store.upload(marker,store.uri(point,common.MARKER_SUFFIX))
        require(marker_record(store,point,scope,key,record['size'])==record,'messenger recovery marker failed verification')
        print(point)


def status(store,scope,key):
    points=store.points();require(points,'no messenger recovery points')
    point=next(iter(points));record=marker_record(store,point,scope,key,points[point])
    age=datetime.now(timezone.utc)-common.point_time(point)
    require(timedelta(0)<=age<common.MAX_AGE,'messenger recovery point is outside 24-hour RPO')
    actual=json.loads(query("SELECT json_build_object('serverScope',(SELECT server_scope::text FROM messenger_platform_config WHERE singleton),'schema',(SELECT max(version) FROM messenger_schema_migrations),'postgresMajor',current_setting('server_version_num')::integer / 10000)"))
    require(isinstance(actual,dict) and actual.get('serverScope')==scope,'current messenger scope differs from recovery point')
    require(actual['schema']==record['schema'] and actual['postgresMajor']==record['postgresMajor'],'fresh backup required for current messenger schema')
    print(f'{point} {int(age.total_seconds())}s')


def restore(store,scope,point,key):
    require(re.fullmatch(r'phara-messenger-restore-[a-z0-9]{6,32}',os.environ.get('PHARA_MESSENGER_RESTORE_PROJECT','')),'restore requires an explicitly isolated messenger restore project')
    record=marker_record(store,point,scope,key)
    require(query(EMPTY)=='t','restore requires an empty messenger database')
    require(int(query('SHOW server_version_num'))//10000>=record['postgresMajor'],'restore PostgreSQL is older than recovery point')
    with tempfile.TemporaryDirectory(prefix='phara-messenger-restore-',dir=scratch_dir()) as name:
        stage=Path(name);encrypted=stage/'archive.age'
        require(shutil.disk_usage(stage).free>record['size']*2+SCRATCH_RESERVE,'insufficient temporary restore space')
        with encrypted.open('xb') as output,store.download(store.uri(point,common.OBJECT_SUFFIX)) as stream:
            actual=common.digest(stream,output,record['size'])
        require(actual=={k:record[k] for k in ('sha256','size')},'messenger recovery point checksum mismatch')
        # Only the operator's stdin carries the age identity, never an env or argument value.
        with common.process(['age','--decrypt','--identity','-',str(encrypted)],stdout=subprocess.PIPE,stderr=subprocess.DEVNULL) as child:
            manifest=unpack_tar(child.stdout,stage,record,scope)
            while child.stdout.read(common.CHUNK): pass
            common.checked(child,'messenger decryption')
        encrypted.unlink();dump=stage/common.DATABASE
        subprocess.run(['pg_restore','--list',str(dump)],check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
        # Recheck empty target immediately before the single atomic DB restore.
        require(query(EMPTY)=='t','restore target is no longer empty')
        subprocess.run(['pg_restore','--no-password','--dbname=messenger','--single-transaction','--exit-on-error','--no-owner','--no-privileges',str(dump)],check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
        restored=metadata(json.loads(query('SELECT '+META)),scope)
        require(restored['schema']==manifest['schema'] and restored['counts']==manifest['counts'],'restored messenger inventory differs from manifest; do not activate')
    print(point)


def main():
    parser=argparse.ArgumentParser(description='Independent encrypted messenger recovery points')
    commands=parser.add_subparsers(dest='command',required=True)
    for command in ('create','status','list'):commands.add_parser(command)
    commands.add_parser('restore').add_argument('point')
    args=parser.parse_args();os.umask(0o077)
    os.environ.update(AWS_PAGER='',AWS_CLI_AUTO_PROMPT='off',AWS_EC2_METADATA_DISABLED='true')
    try:
        scope=configuration();key=auth_key();scratch_dir();store=common.Store()
        if args.command in ('create','status'):os.environ['PGOPTIONS']='-c default_transaction_read_only=on'
        if args.command=='create':create(store,scope,Path('/run/phara-backup/recipients.txt'),key)
        elif args.command=='status':status(store,scope,key)
        elif args.command=='restore':restore(store,scope,args.point,key)
        else:
            for point,size in store.points().items(): marker_record(store,point,scope,key,size);print(point)
    except common.BackupError as error:
        print('Messenger backup: '+str(error),file=sys.stderr);return 1
    except subprocess.CalledProcessError as error:
        print(f'Messenger backup operation failed (exit {error.returncode}).',file=sys.stderr);return 1
    except (OSError,ValueError,TypeError,KeyError,tarfile.TarError):
        print('Messenger backup: invalid or unavailable recovery data.',file=sys.stderr);return 1
    return 0


if __name__=='__main__':sys.exit(main())
