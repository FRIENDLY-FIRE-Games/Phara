#!/usr/bin/env python3
"""Independent encrypted messenger recovery points. Existing workspace format is unchanged."""
import argparse
from datetime import datetime, timedelta, timezone
import io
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
FORMAT = 1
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


def marker_record(store, point, scope, size=None):
    record=store.marker(point,size)
    require(record.get('service')==SERVICE and record.get('serverScope')==scope and record.get('format')==FORMAT and
            type(record.get('schema')) is int and record['schema']>=7 and record['postgresMajor']>=17,'not a messenger recovery point for this scope')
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


def create(store,scope,recipients):
    require(recipients.is_file(),'age recipients file is missing')
    with tempfile.TemporaryDirectory(prefix='phara-messenger-backup-') as name:
        work=Path(name);dump=work/common.DATABASE;encrypted=work/'archive.age';marker=work/'ready.json'
        info=dump_snapshot(dump,scope)
        captured=datetime.fromisoformat(info['capturedAt']).astimezone(timezone.utc)
        point=captured.strftime(common.POINT_FORMAT)+'-'+secrets.token_hex(6)
        info.update(point=point,capturedAt=captured.isoformat())
        with encrypted.open('xb') as out, common.process(['age','--encrypt','--recipients-file',str(recipients)],stdin=subprocess.PIPE,stdout=out,stderr=subprocess.DEVNULL) as child:
            write_tar(child.stdin,dump,info);child.stdin.close();common.checked(child,'messenger encryption')
        dump.unlink()
        with encrypted.open('rb') as stream: record=common.digest(stream)
        uri=store.uri(point,common.OBJECT_SUFFIX);store.upload(encrypted,uri)
        with store.download(uri) as stream: uploaded=common.digest(stream,expected_size=record['size'])
        require(uploaded==record,'encrypted messenger copy failed verification')
        record.update(format=FORMAT,service=SERVICE,serverScope=scope,point=point,schema=info['schema'],postgresMajor=info['postgresMajor'])
        marker.write_bytes(common.json_bytes(record));store.upload(marker,store.uri(point,common.MARKER_SUFFIX))
        require(marker_record(store,point,scope,record['size'])==record,'messenger recovery marker failed verification')
        print(point)


def status(store,scope):
    points=store.points();require(points,'no messenger recovery points')
    point=next(iter(points));record=marker_record(store,point,scope,points[point])
    age=datetime.now(timezone.utc)-common.point_time(point)
    require(timedelta(0)<=age<common.MAX_AGE,'messenger recovery point is outside 24-hour RPO')
    actual=json.loads(query("SELECT json_build_object('serverScope',(SELECT server_scope::text FROM messenger_platform_config WHERE singleton),'schema',(SELECT max(version) FROM messenger_schema_migrations),'postgresMajor',current_setting('server_version_num')::integer / 10000)"))
    require(isinstance(actual,dict) and actual.get('serverScope')==scope,'current messenger scope differs from recovery point')
    require(actual['schema']==record['schema'] and actual['postgresMajor']==record['postgresMajor'],'fresh backup required for current messenger schema')
    print(f'{point} {int(age.total_seconds())}s')


def restore(store,scope,point):
    require(re.fullmatch(r'phara-messenger-restore-[a-z0-9]{6,32}',os.environ.get('PHARA_MESSENGER_RESTORE_PROJECT','')),'restore requires an explicitly isolated messenger restore project')
    record=marker_record(store,point,scope)
    require(query(EMPTY)=='t','restore requires an empty messenger database')
    require(int(query('SHOW server_version_num'))//10000>=record['postgresMajor'],'restore PostgreSQL is older than recovery point')
    with tempfile.TemporaryDirectory(prefix='phara-messenger-restore-') as name:
        stage=Path(name);encrypted=stage/'archive.age'
        require(shutil.disk_usage(stage).free>record['size']*2+64*common.CHUNK,'insufficient temporary restore space')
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
        scope=configuration();store=common.Store()
        if args.command in ('create','status'):os.environ['PGOPTIONS']='-c default_transaction_read_only=on'
        if args.command=='create':create(store,scope,Path('/run/phara-backup/recipients.txt'))
        elif args.command=='status':status(store,scope)
        elif args.command=='restore':restore(store,scope,args.point)
        else:
            for point,size in store.points().items(): marker_record(store,point,scope,size);print(point)
    except common.BackupError as error:
        print('Messenger backup: '+str(error),file=sys.stderr);return 1
    except subprocess.CalledProcessError as error:
        print(f'Messenger backup operation failed (exit {error.returncode}).',file=sys.stderr);return 1
    except (OSError,ValueError,TypeError,KeyError,tarfile.TarError):
        print('Messenger backup: invalid or unavailable recovery data.',file=sys.stderr);return 1
    return 0


if __name__=='__main__':sys.exit(main())
