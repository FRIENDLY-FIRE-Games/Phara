#!/usr/bin/env python3
"""Independent encrypted messenger recovery points. Existing workspace format is unchanged."""
import argparse
from contextlib import contextmanager, nullcontext
import fcntl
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
LOCAL_ROOT = Path('/run/phara-messenger-backups')
LOCAL_KEEP = 7
LOCAL_FLOOR = 1 << 30
LOCAL_TEMP = re.compile(r'\.pending-[0-9a-f]{24}')
STORAGE_BACKEND_ENV = 'PHARA_MESSENGER_BACKUP_BACKEND'
S3_KEYS = {'PHARA_BACKUP_BUCKET','PHARA_BACKUP_PREFIX','PHARA_BACKUP_ENDPOINT','AWS_DEFAULT_REGION','AWS_ACCESS_KEY_ID','AWS_SECRET_ACCESS_KEY','AWS_SESSION_TOKEN'}

UUID = re.compile(r'[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}')
# M007 stable metadata/key counts, not content. pg_dump includes the entire DB.
TABLES = ('messenger_channels','messenger_channel_members','messenger_messages',
          'messenger_receipt_checkpoints','messenger_receipt_ranges','messenger_message_reactions',
          'messenger_message_hides','messenger_channel_pins','messenger_message_refs',
          'messenger_webhook_inbox')
# Retain the exact old M007 inventory for old authenticated recovery points.
# M008 includes attachment row/byte counts from the SAME exported snapshot.
ATTACHMENT_COUNTS = ('messenger_message_attachments','messenger_attachment_bytes')
IMAGE_COUNTS = ('messenger_attachment_images','messenger_attachment_image_bytes')
# Exact versions whose archive/metadata and restore policy are reviewed.
# A valid authentication tag does not authorize an unknown future schema.
REVIEWED_SCHEMAS = (7,8,9)
def reviewed_schema(schema):
    return type(schema) is int and schema in REVIEWED_SCHEMAS
def meta_expression(schema):
    require(reviewed_schema(schema),'invalid messenger snapshot schema')
    counts = ["'%s',(SELECT count(*) FROM %s)" % (t,t) for t in TABLES]
    if schema>=8:
        counts += ["'messenger_message_attachments',(SELECT count(*) FROM messenger_message_attachments)",
                   "'messenger_attachment_bytes',(SELECT COALESCE(sum(size),0) FROM messenger_message_attachments)"]
    if schema>=9:
        counts += ["'messenger_attachment_images',(SELECT count(*) FROM messenger_message_attachments WHERE presentation='image')",
                   "'messenger_attachment_image_bytes',(SELECT COALESCE(sum(size),0) FROM messenger_message_attachments WHERE presentation='image')"]
    return "json_build_object('serverScope',(SELECT server_scope::text FROM messenger_platform_config WHERE singleton)," \
           "'schema',(SELECT max(version) FROM messenger_schema_migrations),'postgresMajor',current_setting('server_version_num')::integer / 10000," \
           "'capturedAt',clock_timestamp(),'counts',json_build_object("+','.join(counts)+'))'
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


def storage_backend():
    backend=os.environ.get(STORAGE_BACKEND_ENV,'s3')
    require(backend in ('s3','local'),'invalid messenger backup storage backend')
    if backend=='local':
        require(not any(os.environ.get(key) for key in S3_KEYS),'local messenger backup cannot contain S3 configuration')
    return backend


def local_mount_valid(mountinfo, write=False, restore=False, root=None):
    root = LOCAL_ROOT if root is None else root
    matches=[]
    for line in mountinfo.splitlines():
        left,separator,right=line.partition(' - ')
        fields=left.split(); after=right.split()
        if separator and len(fields)>=6 and fields[4]==str(root) and len(after)==3:
            options=set(fields[5].split(','))
            matches.append(after[0] not in ('tmpfs','ramfs','overlay') and
                           (not write or 'rw' in options) and (not restore or 'ro' in options))
    return matches==[True]


class LocalStore:
    """Fixed private persistent mount; all object operations relative to a locked directory fd."""
    def __init__(self, write=False, restore=False, root=None):
        root = LOCAL_ROOT if root is None else root
        require(sys.platform.startswith('linux') and local_mount_valid(Path('/proc/self/mountinfo').read_text(encoding='ascii'),write,restore,root),
                'local messenger backup requires an exact persistent mount (read-only for restore)')
        self.write=write
        self.fd=os.open(root,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW|os.O_CLOEXEC)
        try:
            info=os.fstat(self.fd)
            require(stat.S_ISDIR(info.st_mode) and info.st_uid==os.geteuid() and info.st_gid==os.getegid() and
                    stat.S_IMODE(info.st_mode)==0o700,'invalid local messenger backup directory ownership or permissions')
            fcntl.flock(self.fd,(fcntl.LOCK_EX if write else fcntl.LOCK_SH)|fcntl.LOCK_NB)
        except BaseException:
            os.close(self.fd);raise

    def __enter__(self):return self
    def __exit__(self,*_):os.close(self.fd)

    def uri(self,point,suffix):
        common.point_time(point)
        require(suffix in (common.OBJECT_SUFFIX,common.MARKER_SUFFIX),'invalid local recovery object suffix')
        return point+suffix

    def _object(self,name):
        for suffix,limit in ((common.OBJECT_SUFFIX,MAX_CIPHERTEXT_BYTES-1),(common.MARKER_SUFFIX,16384)):
            if name.endswith(suffix):
                self.uri(name[:-len(suffix)],suffix)
                return limit
        raise common.BackupError('unexpected local recovery object')

    def _regular(self,info,links=(1,)):
        require(stat.S_ISREG(info.st_mode) and info.st_uid==os.geteuid() and info.st_gid==os.getegid() and
                stat.S_IMODE(info.st_mode)==0o600 and info.st_nlink in links,'unsafe local recovery file')
        return info

    def _stat(self,name,links=(1,)):
        return self._regular(os.stat(name,dir_fd=self.fd,follow_symlinks=False),links)

    def _space(self,required=0):
        fs=os.fstatvfs(self.fd)
        require(fs.f_bavail*fs.f_frsize>=LOCAL_FLOOR+required,'insufficient persistent disk reserve for local messenger backup')

    def _names(self):
        result=[]
        with os.scandir(self.fd) as entries:
            for entry in entries:
                require(len(result)<2*(LOCAL_KEEP+2)+4,'too many local recovery files; inspect the dedicated directory')
                result.append(entry.name)
        return result

    def _entries(self):
        objects={};markers=set()
        for name in self._names():
            if LOCAL_TEMP.fullmatch(name):
                # Interrupted publication is not a committed point.
                self._stat(name,(1,2));continue
            limit=self._object(name);info=self._stat(name)
            require(0<info.st_size<=limit,'local recovery object size outside policy')
            if name.endswith(common.MARKER_SUFFIX):markers.add(name[:-len(common.MARKER_SUFFIX)])
            else:objects[name[:-len(common.OBJECT_SUFFIX)]]=info.st_size
        require(markers<=objects.keys(),'local recovery marker is missing its ciphertext')
        require(len(markers)<=LOCAL_KEEP+1,'too many committed local recovery points; inspect storage')
        return objects,markers

    def points(self):
        objects,markers=self._entries()
        return dict(sorted(((point,objects[point]) for point in markers),reverse=True))

    def upload(self,path,uri):
        require(self.write,'read-only local recovery store')
        limit=self._object(uri);size=path.stat().st_size
        require(0<size<=limit,'local recovery upload exceeds size policy')
        self._space(size+65536)
        temp='.pending-'+secrets.token_hex(12)
        fd=os.open(temp,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW|os.O_CLOEXEC,0o600,dir_fd=self.fd)
        try:
            with os.fdopen(fd,'wb') as out,path.open('rb') as source:
                record=common.digest(source,out,expected_size=size)
                require(record['size']==size,'incomplete local recovery upload')
                out.flush();os.fsync(out.fileno())
            # Atomic create without replacement; a crash before unlinking temp
            # leaves at most a harmless hard link, cleaned under the next write lock.
            os.link(temp,uri,src_dir_fd=self.fd,dst_dir_fd=self.fd,follow_symlinks=False)
        finally:
            os.unlink(temp,dir_fd=self.fd)
            os.fsync(self.fd)
        self._space()

    @contextmanager
    def download(self,uri):
        limit=self._object(uri)
        fd=os.open(uri,os.O_RDONLY|os.O_NONBLOCK|os.O_NOFOLLOW|os.O_CLOEXEC,dir_fd=self.fd)
        with os.fdopen(fd,'rb') as source:
            info=self._regular(os.fstat(source.fileno()))
            require(0<info.st_size<=limit,'local recovery download exceeds size policy')
            yield source

    def marker(self,point,size=None):
        with self.download(self.uri(point,common.MARKER_SUFFIX)) as source:
            raw=source.read(16385)
            require(len(raw)<=16384,'local recovery marker too large')
        record=json.loads(raw)
        actual=self._stat(self.uri(point,common.OBJECT_SUFFIX)).st_size
        require(isinstance(record,dict) and record.get('size')==actual and (size is None or size==actual),
                'local ciphertext size differs from marker')
        return record

    def verify_ciphertext(self,point,record):
        with self.download(self.uri(point,common.OBJECT_SUFFIX)) as source:
            actual=common.digest(source,expected_size=record['size'])
        require(actual=={k:record[k] for k in ('sha256','size')},'local recovery ciphertext checksum mismatch')

    def prepare(self,scope,key):
        require(self.write,'read-only local recovery store')
        # The exclusive lock proves no live publisher owns these staging names.
        for name in self._names():
            if LOCAL_TEMP.fullmatch(name):
                self._stat(name,(1,2));os.unlink(name,dir_fd=self.fd)
        os.fsync(self.fd)
        objects,markers=self._entries()
        # Never rotate invalid committed points. A ciphertext without a ready
        # marker is an interrupted publication, never an authenticated point.
        for point in markers:marker_record(self,point,scope,key,objects[point])
        for point in objects.keys()-markers:
            os.unlink(self.uri(point,common.OBJECT_SUFFIX),dir_fd=self.fd)
        os.fsync(self.fd)
        self.rotate(scope,key)
        self._space(MAX_CIPHERTEXT_BYTES+65536)

    def rotate(self,scope,key,newpoint=None):
        require(self.write,'read-only local recovery store')
        points=self.points()
        records={point:marker_record(self,point,scope,key,size) for point,size in points.items()}
        if newpoint is not None:
            require(newpoint in records and newpoint in list(points)[:LOCAL_KEEP],'new local point is not within retention window')
        if len(points)<=LOCAL_KEEP:return
        newest=newpoint or next(iter(points))
        self.verify_ciphertext(newest,records[newest])
        # Delete marker first, then ciphertext; an interruption leaves only an
        # uncommitted ciphertext, never a marker for a missing object.
        for point in list(points)[LOCAL_KEEP:]:
            os.unlink(self.uri(point,common.MARKER_SUFFIX),dir_fd=self.fd);os.fsync(self.fd)
            os.unlink(self.uri(point,common.OBJECT_SUFFIX),dir_fd=self.fd);os.fsync(self.fd)


def configuration():
    scope = os.environ.get('PHARA_PLATFORM_SCOPE','')
    require(UUID.fullmatch(scope) and scope != '00000000-0000-0000-0000-000000000000','invalid messenger scope')
    require(os.environ.get('PGHOST') == 'messenger-postgres' and os.environ.get('PGDATABASE') == 'messenger' and
            os.environ.get('PGUSER') == 'phara_messenger','backup must target the independent messenger database')
    # Do not let an inherited libpq address/service override the isolated host.
    for key in ('PGHOSTADDR','PGSERVICE','PGSERVICEFILE','PGOPTIONS','PGPASSFILE'):
        os.environ.pop(key,None)
    os.environ.update(PGPORT='5432',PGSSLMODE='disable')
    if storage_backend()=='s3':
        prefix=os.environ.get('PHARA_BACKUP_PREFIX','').rstrip('/')
        require(prefix.endswith('/messenger'),'dedicated messenger backup prefix must end in /messenger')
    return scope


def query(sql):
    return subprocess.check_output(common.PSQL+['-c',sql],text=True,encoding='utf-8',stderr=subprocess.DEVNULL).strip()


def metadata(value, scope):
    require(isinstance(value,dict) and value.get('serverScope') == scope and reviewed_schema(value.get('schema')) and
            type(value.get('postgresMajor')) is int and value['postgresMajor']>=17,'messenger scope/schema metadata mismatch')
    counts=value.get('counts')
    expected=set(TABLES)|(set(ATTACHMENT_COUNTS) if value['schema']>=8 else set())|(set(IMAGE_COUNTS) if value['schema']>=9 else set())
    require(isinstance(counts,dict) and set(counts)==expected and all(type(n) is int and n>=0 for n in counts.values()),'invalid messenger inventory')
    if value['schema']>=8:
        require(counts['messenger_message_attachments']<=512 and counts['messenger_message_attachments']<=counts['messenger_attachment_bytes']<=32<<20,'messenger attachment inventory outside recovery bound')
    if value['schema']>=9:
        require(counts['messenger_attachment_images']<=counts['messenger_message_attachments'] and
                counts['messenger_attachment_images']<=counts['messenger_attachment_image_bytes']<=counts['messenger_attachment_bytes'] and
                (counts['messenger_attachment_images']!=0 or counts['messenger_attachment_image_bytes']==0),'messenger image inventory outside recovery bound')
    stamp=datetime.fromisoformat(value['capturedAt'])
    require(stamp.tzinfo is not None,'messenger snapshot timestamp missing timezone')
    return value


def marker_record(store, point, scope, key, size=None):
    common.point_time(point)
    record=store.marker(point,size)
    require(isinstance(record,dict) and set(record)==MARKER_FIELDS|{'authTag'} and record.get('point')==point and
            record.get('service')==SERVICE and record.get('serverScope')==scope and record.get('format')==FORMAT and
            reviewed_schema(record.get('schema')) and type(record.get('postgresMajor')) is int and record['postgresMajor']>=17 and
            type(record.get('size')) is int and 0<record['size']<MAX_CIPHERTEXT_BYTES and (size is None or size==record['size']) and
            isinstance(record.get('sha256'),str) and re.fullmatch(r'[0-9a-f]{64}',record['sha256']) and
            isinstance(record.get('authTag'),str) and re.fullmatch(r'[0-9a-f]{64}',record['authTag']),'invalid messenger recovery metadata')
    expected=marker_tag({k:record[k] for k in MARKER_FIELDS},key)
    require(hmac.compare_digest(record['authTag'],expected),'messenger recovery metadata authentication failed')
    return record


def dump_snapshot(destination,scope):
    # Same exported PostgreSQL snapshot for metadata and entire custom dump.
    with common.process(common.PSQL,stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,text=True,encoding='utf-8') as child:
        child.stdin.write("BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;\nSELECT max(version) FROM messenger_schema_migrations;\n")
        child.stdin.flush()
        schema_text=child.stdout.readline().strip()
        require(re.fullmatch(r'[0-9]{1,9}',schema_text),'could not read messenger snapshot schema')
        schema=int(schema_text)
        child.stdin.write("SELECT json_build_object('snapshot',pg_export_snapshot(),'meta',"+meta_expression(schema)+");\n")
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
    if isinstance(store,LocalStore):store.prepare(scope,key)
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
        if isinstance(store,LocalStore):store.rotate(scope,key,point)
        print(point)


def status(store,scope,key):
    points=store.points();require(points,'no messenger recovery points')
    point=next(iter(points));record=marker_record(store,point,scope,key,points[point])
    if isinstance(store,LocalStore):
        store._space();store.verify_ciphertext(point,record)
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
        restored=metadata(json.loads(query('SELECT '+meta_expression(manifest['schema']))),scope)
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
        scope=configuration();key=auth_key();scratch_dir()
        storage=LocalStore(write=args.command=='create',restore=args.command=='restore') if storage_backend()=='local' else nullcontext(common.Store())
        with storage as store:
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
