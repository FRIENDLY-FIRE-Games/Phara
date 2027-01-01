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
REVIEWED_SCHEMAS = (7,8,9,10,11,12,13)
M011_DURABLE=("messenger_channel_personal_preferences","messenger_channel_info_metadata")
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
    if schema>=11:
        counts += ["'%s',(SELECT count(*) FROM public.%s)" % (t,t) for t in M011_DURABLE]
    if schema>=12:
        counts += ["'%s',(SELECT count(*) FROM public.%s)" % (t,t) for t in M012_DURABLE]
    if schema==13:
        counts += ["'%s',(SELECT count(*) FROM public.%s)" % (t,t) for t in M013_DURABLE]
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
    expected=set(TABLES)|(set(ATTACHMENT_COUNTS) if value['schema']>=8 else set())|(set(IMAGE_COUNTS) if value['schema']>=9 else set())|(set(M011_DURABLE) if value['schema']>=11 else set())|(set(M012_DURABLE) if value['schema']>=12 else set())|(set(M013_DURABLE) if value['schema']==13 else set())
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
    if record['schema'] in (10,11,12,13):require(storage_backend()=='local','M010-M013 recovery requires reviewed local backend')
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
        if schema==10:verify_m010_catalog(scope,snapshot)
        elif schema==11:
            verify_m011_catalog(scope,snapshot);verify_m011_explicit_acl(snapshot)
        elif schema==12:verify_m012_catalog(scope,snapshot);verify_m012_explicit_acl(snapshot)
        elif schema==13:verify_m013_catalog(scope,snapshot);verify_m013_explicit_acl(snapshot)
        subprocess.run(['pg_dump','--no-password','--format=custom','--no-owner','--no-privileges','--snapshot='+snapshot,'--file='+str(destination)],check=True,stderr=subprocess.DEVNULL)
        if schema==10:verify_m010_dump_inventory(destination)
        elif schema==11:verify_m011_dump_inventory(destination)
        elif schema==12:verify_m012_dump_inventory(destination)
        elif schema==13:verify_m013_dump_inventory(destination)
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
        # Do not rotate or clean old backups on refused/unknown snapshot schema.
        if isinstance(store,LocalStore):store.prepare(scope,key)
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
    if record['schema']==10:verify_m010_catalog(scope)
    elif record['schema']==11:
        verify_m011_catalog(scope);verify_m011_explicit_acl()
    elif record['schema']==12:verify_m012_catalog(scope);verify_m012_explicit_acl()
    elif record['schema']==13:verify_m013_catalog(scope);verify_m013_explicit_acl()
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
        if record['schema']==10:verify_m010_dump_inventory(dump)
        elif record['schema']==11:verify_m011_dump_inventory(dump)
        elif record['schema']==12:verify_m012_dump_inventory(dump)
        elif record['schema']==13:verify_m013_dump_inventory(dump)
        else:subprocess.run(['pg_restore','--list',str(dump)],check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
        # Recheck empty target immediately before the single atomic DB restore.
        require(query(EMPTY)=='t','restore target is no longer empty')
        subprocess.run(['pg_restore','--no-password','--dbname=messenger','--single-transaction','--exit-on-error','--no-owner','--no-privileges',str(dump)],check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
        restored=metadata(json.loads(query('SELECT '+meta_expression(manifest['schema']))),scope)
        require(restored['schema']==manifest['schema'] and restored['counts']==manifest['counts'],'restored messenger inventory differs from manifest; do not activate')
        if record['schema']==10:restore_m010(scope)
        elif record['schema']==11:restore_m011(scope)
        elif record['schema']==12:restore_m012(scope)
        elif record['schema']==13:restore_m013(scope)
    print(point)



M010_PIN="548dd9d324a8488550ebe447ea35180020fbc6faf33693fe03f89af3040cefec"
M009_PIN="67c59b82440cb163b54958454952a2401470826b98e2b9d0a58d3f8f520a4879"
M010_DURABLE=('messenger_channel_mention_review_dispatch', 'messenger_channel_mention_review_intent', 'messenger_channel_mention_review_rate', 'messenger_draft_quiet_fence_context', 'messenger_draft_quiet_fence_expected', 'messenger_draft_quiet_fence_inbox', 'messenger_draft_quiet_fence_nonces', 'messenger_draft_quiet_fence_recipient', 'messenger_draft_quiet_receiver_leases', 'messenger_draft_quiet_writer_claims')
M010_CATALOG='BEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\nWITH names(name,persistence) AS (VALUES (\'messenger_channel_mention_review_dispatch\',\'p\'),(\'messenger_channel_mention_review_intent\',\'p\'),(\'messenger_channel_mention_review_rate\',\'p\'),(\'messenger_draft_quiet_fence_context\',\'p\'),(\'messenger_draft_quiet_fence_expected\',\'p\'),(\'messenger_draft_quiet_fence_inbox\',\'p\'),(\'messenger_draft_quiet_fence_nonces\',\'p\'),(\'messenger_draft_quiet_fence_recipient\',\'p\'),(\'messenger_draft_quiet_receiver_leases\',\'p\'),(\'messenger_draft_quiet_writer_claims\',\'p\')),\n rel AS (SELECT c.*,e.persistence FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace JOIN names e ON e.name=c.relname WHERE n.nspname=\'public\'),\n idx AS (SELECT i.* FROM pg_index i JOIN rel r ON r.oid=i.indrelid),\n entries AS (\n SELECT jsonb_build_array(\'table\',relname,relkind,relpersistence,relrowsecurity,relforcerowsecurity,relispartition)::text line FROM rel\n UNION ALL SELECT jsonb_build_array(\'column\',r.relname,a.attnum,a.attname,format_type(a.atttypid,a.atttypmod),a.attnotnull,a.attidentity,a.attgenerated,coalesce(a.attcollation::regcollation::text,\'\'),coalesce(pg_get_expr(d.adbin,d.adrelid),\'\'))::text FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum WHERE a.attnum>0 AND NOT a.attisdropped\n UNION ALL SELECT jsonb_build_array(\'constraint\',r.relname,k.conname,k.convalidated,k.condeferrable,k.condeferred,k.connoinherit,pg_get_constraintdef(k.oid,false))::text FROM rel r JOIN pg_constraint k ON k.conrelid=r.oid\n UNION ALL SELECT jsonb_build_array(\'index\',r.relname,i.indisvalid,i.indisready,i.indislive,i.indisunique,i.indisprimary,i.indisexclusion,pg_get_indexdef(i.indexrelid))::text FROM rel r JOIN idx i ON i.indrelid=r.oid),\n exact AS (SELECT current_database()=\'messenger\' AND current_user=\'phara_messenger\' AND current_user=session_user\n AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND oid<>10 AND rolcanlogin AND NOT(rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls))\n AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member=current_user::regrole OR roleid=current_user::regrole)\n AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=\'phara_messenger_bootstrap\' AND rolcanlogin AND rolsuper AND rolname<>current_user)\n AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba=\'phara_messenger_bootstrap\'::regrole)\n AND (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations)=ARRAY(SELECT generate_series(1,10))\n AND EXISTS(SELECT 1 FROM public.messenger_platform_config WHERE singleton AND server_scope<>\'00000000-0000-0000-0000-000000000000\'::uuid)\n AND (SELECT count(*) FROM rel)=10\n AND NOT EXISTS(SELECT 1 FROM rel WHERE relkind<>\'r\' OR relpersistence::text<>persistence OR relowner<>current_user::regrole OR relrowsecurity OR relforcerowsecurity OR relispartition)\n AND NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=\'public\' AND (starts_with(c.relname,\'messenger_draft_quiet_\') OR starts_with(c.relname,\'messenger_channel_mention_review_\')) AND c.oid NOT IN(SELECT oid FROM rel) AND c.oid NOT IN(SELECT indexrelid FROM idx))\n AND NOT EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname=\'public\' AND (starts_with(p.proname,\'messenger_draft_quiet_\') OR starts_with(p.proname,\'messenger_channel_mention_review_\')))\n AND NOT EXISTS(SELECT 1 FROM pg_trigger t JOIN rel r ON r.oid=t.tgrelid WHERE NOT t.tgisinternal OR t.tgenabled<>\'O\')\n AND NOT EXISTS(SELECT 1 FROM pg_policy p JOIN rel r ON r.oid=p.polrelid)\n AND NOT EXISTS(SELECT 1 FROM pg_rewrite w JOIN rel r ON r.oid=w.ev_class)\n AND NOT EXISTS(SELECT 1 FROM pg_constraint k JOIN rel r ON r.oid=k.conrelid WHERE NOT k.convalidated)\n AND NOT EXISTS(SELECT 1 FROM idx WHERE NOT indisvalid OR NOT indisready OR NOT indislive)\n AND NOT EXISTS(SELECT 1 FROM rel r WHERE NOT EXISTS(SELECT 1 FROM pg_constraint k WHERE k.conrelid=r.oid AND k.contype=\'p\'))\n AND NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a WHERE d.defaclrole=current_user::regrole AND d.defaclobjtype=\'r\' AND d.defaclnamespace IN(0,(SELECT oid FROM pg_namespace WHERE nspname=\'public\')) AND (a.grantee<>d.defaclrole OR a.grantor<>d.defaclrole))\n AND NOT EXISTS(SELECT 1 FROM rel r CROSS JOIN LATERAL aclexplode(COALESCE(r.relacl,acldefault(\'r\',r.relowner))) a WHERE a.grantee<>r.relowner OR a.grantor<>r.relowner)\n AND NOT EXISTS(SELECT 1 FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid WHERE a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL)\n AND NOT EXISTS(SELECT 1 FROM rel r CROSS JOIN pg_roles candidate WHERE candidate.rolcanlogin AND NOT candidate.rolsuper AND candidate.oid<>r.relowner AND (pg_has_role(candidate.oid,r.relowner,\'MEMBER\') OR has_table_privilege(candidate.oid,r.oid,\'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER\') OR has_any_column_privilege(candidate.oid,r.oid,\'SELECT,INSERT,UPDATE,REFERENCES\'))) AS ok)\n SELECT CASE WHEN (SELECT ok FROM exact) THEN encode(sha256(convert_to(string_agg(line,chr(10) ORDER BY line COLLATE "C"),\'UTF8\')),\'hex\') ELSE \'refused\' END FROM entries;\nCOMMIT;\n'
M009_SHAPE10='-- Unchanged Messenger9 exact old/target scope. Measure independently; must match.\nBEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\nWITH rel AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=\'public\' AND c.relname=ANY(ARRAY[\'messenger_schema_migrations\',\'messenger_platform_config\',\'messenger_webhook_inbox\',\'messenger_webhook_nonces\',\'messenger_identity_projection\',\'messenger_session_revocations\',\'messenger_channels\',\'messenger_channel_members\',\'messenger_direct_pairs\',\'messenger_navigation_preferences\',\'messenger_categories\',\'messenger_category_items\',\'messenger_direct_preferences\',\'messenger_channel_streams\',\'messenger_messages\',\'messenger_channel_event_log\',\'messenger_stream_acknowledgements\',\'messenger_receipt_checkpoints\',\'messenger_receipt_ranges\',\'messenger_message_reactions\',\'messenger_message_refs\',\'messenger_message_hides\',\'messenger_channel_pins\',\'messenger_message_action_audit\',\'messenger_context_revisions\',\'messenger_voice_moderation\',\'messenger_voice_moderation_audit\',\'messenger_voice_social_preferences\',\'messenger_voice_ring_requests\',\'messenger_message_attachments\'])),\n seq AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=\'public\' AND c.relname=ANY(ARRAY[\'messenger_channel_members_id_seq\',\'messenger_receipt_ranges_id_seq\',\'messenger_message_action_audit_id_seq\',\'messenger_voice_moderation_audit_id_seq\'])),\n fn AS (SELECT p.* FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname=\'public\' AND p.proname=ANY(ARRAY[\'messenger_channel_membership_wake\',\'messenger_channel_archive_wake\',\'messenger_invalidate_member_context\',\'messenger_invalidate_channel_context\',\'messenger_delete_message_attachments\'])),\n idx AS (SELECT i.* FROM pg_index i JOIN rel r ON r.oid=i.indrelid),\n trg AS (SELECT t.* FROM pg_trigger t JOIN rel r ON r.oid=t.tgrelid WHERE NOT t.tgisinternal),\n exact AS (SELECT\n (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations)=ARRAY(SELECT generate_series(1,10))\n AND (SELECT count(*) FROM rel)=30 AND (SELECT count(*) FROM seq)=4 AND (SELECT count(*) FROM fn)=5\n AND (SELECT count(*) FROM trg)=7 AND NOT EXISTS(SELECT 1 FROM trg WHERE NOT tgname=ANY(ARRAY[\'messenger_channel_membership_wake\',\'messenger_channel_archive_wake\',\'messenger_invalidate_member_context\',\'messenger_invalidate_hide_context\',\'messenger_invalidate_archive_context\',\'messenger_invalidate_delete_context\',\'messenger_delete_message_attachments\']))\n AND NOT EXISTS(SELECT 1 FROM rel WHERE relkind<>\'r\' OR relpersistence<>\'p\' OR relrowsecurity OR relforcerowsecurity OR relispartition)\n AND NOT EXISTS(SELECT 1 FROM seq WHERE relkind<>\'S\' OR relpersistence<>\'p\')\n AND NOT EXISTS(SELECT 1 FROM fn WHERE prokind<>\'f\' OR pronargs<>0 OR prorettype<>\'trigger\'::regtype OR prosecdef)\n AND NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=\'public\'\n AND c.oid NOT IN(SELECT oid FROM rel) AND c.oid NOT IN(SELECT oid FROM seq) AND c.oid NOT IN(SELECT indexrelid FROM idx) AND NOT(c.relkind=\'r\' AND c.relname IN (\'messenger_channel_mention_review_dispatch\',\'messenger_channel_mention_review_intent\',\'messenger_channel_mention_review_rate\',\'messenger_draft_quiet_fence_context\',\'messenger_draft_quiet_fence_expected\',\'messenger_draft_quiet_fence_inbox\',\'messenger_draft_quiet_fence_nonces\',\'messenger_draft_quiet_fence_recipient\',\'messenger_draft_quiet_receiver_leases\',\'messenger_draft_quiet_writer_claims\')) AND NOT(c.relkind=\'i\' AND EXISTS(SELECT 1 FROM pg_index i JOIN pg_class x ON x.oid=i.indrelid JOIN pg_namespace n2 ON n2.oid=x.relnamespace WHERE i.indexrelid=c.oid AND n2.nspname=\'public\' AND x.relname IN (\'messenger_channel_mention_review_dispatch\',\'messenger_channel_mention_review_intent\',\'messenger_channel_mention_review_rate\',\'messenger_draft_quiet_fence_context\',\'messenger_draft_quiet_fence_expected\',\'messenger_draft_quiet_fence_inbox\',\'messenger_draft_quiet_fence_nonces\',\'messenger_draft_quiet_fence_recipient\',\'messenger_draft_quiet_receiver_leases\',\'messenger_draft_quiet_writer_claims\'))))\n AND NOT EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname=\'public\' AND p.oid NOT IN(SELECT oid FROM fn))\n AS ok),\n entries AS (\n SELECT \'table|\'||relname||\'|\'||relkind::text||\'|\'||relpersistence::text||\'|\'||relrowsecurity||\'|\'||relforcerowsecurity AS line FROM rel\n UNION ALL SELECT \'column|\'||r.relname||\'|\'||a.attnum||\'|\'||a.attname||\'|\'||format_type(a.atttypid,a.atttypmod)||\'|\'||a.attnotnull||\'|\'||a.attidentity::text||\'|\'||a.attgenerated::text||\'|\'||coalesce(n.nspname||\'.\'||co.collname,\'\')||\'|\'||coalesce(pg_get_expr(d.adbin,d.adrelid),\'\')\n FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid LEFT JOIN pg_attrdef d ON d.adrelid=r.oid AND d.adnum=a.attnum LEFT JOIN pg_collation co ON co.oid=a.attcollation LEFT JOIN pg_namespace n ON n.oid=co.collnamespace WHERE a.attnum>0 AND NOT a.attisdropped\n UNION ALL SELECT \'constraint|\'||r.relname||\'|\'||k.conname||\'|\'||k.convalidated||\'|\'||k.condeferrable||\'|\'||k.condeferred||\'|\'||k.connoinherit||\'|\'||pg_get_constraintdef(k.oid,false) FROM rel r JOIN pg_constraint k ON k.conrelid=r.oid\n UNION ALL SELECT \'index|\'||r.relname||\'|\'||i.indisvalid||\'|\'||i.indisready||\'|\'||i.indislive||\'|\'||i.indisunique||\'|\'||i.indisprimary||\'|\'||i.indisexclusion||\'|\'||pg_get_indexdef(i.indexrelid) FROM rel r JOIN idx i ON i.indrelid=r.oid\n UNION ALL SELECT \'sequence|\'||s.relname||\'|\'||format_type(q.seqtypid,NULL)||\'|\'||q.seqstart||\'|\'||q.seqincrement||\'|\'||q.seqmax||\'|\'||q.seqmin||\'|\'||q.seqcache||\'|\'||q.seqcycle||\'|\'||r.relname||\'|\'||a.attname||\'|\'||d.deptype::text\n FROM seq s JOIN pg_sequence q ON q.seqrelid=s.oid JOIN pg_depend d ON d.classid=\'pg_class\'::regclass AND d.objid=s.oid AND d.refclassid=\'pg_class\'::regclass AND d.deptype=\'i\' JOIN rel r ON r.oid=d.refobjid JOIN pg_attribute a ON a.attrelid=r.oid AND a.attnum=d.refobjsubid\n UNION ALL SELECT \'function|\'||p.proname||\'|\'||pg_get_functiondef(p.oid) FROM fn p\n UNION ALL SELECT \'trigger|\'||r.relname||\'|\'||t.tgenabled::text||\'|\'||pg_get_triggerdef(t.oid,false) FROM trg t JOIN rel r ON r.oid=t.tgrelid\n )\nSELECT CASE WHEN (SELECT ok FROM exact) AND (SELECT count(*) FROM entries WHERE left(line,9)=\'sequence|\')=4\n THEN encode(sha256(convert_to(string_agg(line,chr(10) ORDER BY line COLLATE "C"),\'UTF8\')),\'hex\') ELSE NULL END FROM entries;\nCOMMIT;\n'
M009_ACL10="-- Preserve unchanged Messenger9 exact ACL including existing PUBLIC EXECUTE on its trigger functions.\nBEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\nWITH rel AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=ANY(ARRAY['messenger_schema_migrations','messenger_platform_config','messenger_webhook_inbox','messenger_webhook_nonces','messenger_identity_projection','messenger_session_revocations','messenger_channels','messenger_channel_members','messenger_direct_pairs','messenger_navigation_preferences','messenger_categories','messenger_category_items','messenger_direct_preferences','messenger_channel_streams','messenger_messages','messenger_channel_event_log','messenger_stream_acknowledgements','messenger_receipt_checkpoints','messenger_receipt_ranges','messenger_message_reactions','messenger_message_refs','messenger_message_hides','messenger_channel_pins','messenger_message_action_audit','messenger_context_revisions','messenger_voice_moderation','messenger_voice_moderation_audit','messenger_voice_social_preferences','messenger_voice_ring_requests','messenger_message_attachments'])),\n seq AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=ANY(ARRAY['messenger_channel_members_id_seq','messenger_receipt_ranges_id_seq','messenger_message_action_audit_id_seq','messenger_voice_moderation_audit_id_seq'])),\n fn AS (SELECT p.* FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND p.proname=ANY(ARRAY['messenger_channel_membership_wake','messenger_channel_archive_wake','messenger_invalidate_member_context','messenger_invalidate_channel_context','messenger_delete_message_attachments'])),\n idx AS (SELECT i.* FROM pg_index i JOIN rel r ON r.oid=i.indrelid),\n trg AS (SELECT t.* FROM pg_trigger t JOIN rel r ON r.oid=t.tgrelid WHERE NOT t.tgisinternal),\n exact AS (SELECT\n (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations)=ARRAY(SELECT generate_series(1,10))\n AND (SELECT count(*) FROM rel)=30 AND (SELECT count(*) FROM seq)=4 AND (SELECT count(*) FROM fn)=5\n AND (SELECT count(*) FROM trg)=7 AND NOT EXISTS(SELECT 1 FROM trg WHERE NOT tgname=ANY(ARRAY['messenger_channel_membership_wake','messenger_channel_archive_wake','messenger_invalidate_member_context','messenger_invalidate_hide_context','messenger_invalidate_archive_context','messenger_invalidate_delete_context','messenger_delete_message_attachments']))\n AND NOT EXISTS(SELECT 1 FROM rel WHERE relkind<>'r' OR relpersistence<>'p' OR relrowsecurity OR relforcerowsecurity OR relispartition)\n AND NOT EXISTS(SELECT 1 FROM seq WHERE relkind<>'S' OR relpersistence<>'p')\n AND NOT EXISTS(SELECT 1 FROM fn WHERE prokind<>'f' OR pronargs<>0 OR prorettype<>'trigger'::regtype OR prosecdef)\n AND NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'\n AND c.oid NOT IN(SELECT oid FROM rel) AND c.oid NOT IN(SELECT oid FROM seq) AND c.oid NOT IN(SELECT indexrelid FROM idx) AND NOT(c.relkind='r' AND c.relname IN ('messenger_channel_mention_review_dispatch','messenger_channel_mention_review_intent','messenger_channel_mention_review_rate','messenger_draft_quiet_fence_context','messenger_draft_quiet_fence_expected','messenger_draft_quiet_fence_inbox','messenger_draft_quiet_fence_nonces','messenger_draft_quiet_fence_recipient','messenger_draft_quiet_receiver_leases','messenger_draft_quiet_writer_claims')) AND NOT(c.relkind='i' AND EXISTS(SELECT 1 FROM pg_index i JOIN pg_class x ON x.oid=i.indrelid JOIN pg_namespace n2 ON n2.oid=x.relnamespace WHERE i.indexrelid=c.oid AND n2.nspname='public' AND x.relname IN ('messenger_channel_mention_review_dispatch','messenger_channel_mention_review_intent','messenger_channel_mention_review_rate','messenger_draft_quiet_fence_context','messenger_draft_quiet_fence_expected','messenger_draft_quiet_fence_inbox','messenger_draft_quiet_fence_nonces','messenger_draft_quiet_fence_recipient','messenger_draft_quiet_receiver_leases','messenger_draft_quiet_writer_claims'))))\n AND NOT EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND p.oid NOT IN(SELECT oid FROM fn))\n AS ok),\n owner AS (SELECT oid FROM pg_roles WHERE rolname=current_user AND rolname='phara_messenger' AND NOT rolsuper AND NOT rolcreaterole AND NOT rolcreatedb AND NOT rolreplication AND NOT rolbypassrls),\n db AS (SELECT * FROM pg_database WHERE datname=current_database() AND datname='messenger'),\n pub AS (SELECT * FROM pg_namespace WHERE nspname='public')\nSELECT (SELECT ok FROM exact) AND current_user=session_user AND (SELECT count(*) FROM owner)=1\n AND (SELECT count(*) FROM db)=1 AND (SELECT count(*) FROM pub)=1\n AND EXISTS(SELECT 1 FROM db JOIN pg_roles u ON u.oid=datdba WHERE u.rolname='phara_messenger_bootstrap')\n AND NOT EXISTS(SELECT 1 FROM db CROSS JOIN LATERAL aclexplode(coalesce(datacl,acldefault('d',datdba))) a WHERE a.grantee=0)\n AND NOT EXISTS(SELECT 1 FROM pub CROSS JOIN LATERAL aclexplode(coalesce(nspacl,acldefault('n',nspowner))) a WHERE a.grantee=0 AND a.privilege_type='CREATE')\n AND has_database_privilege(current_user,current_database(),'CONNECT') AND has_schema_privilege(current_user,'public','USAGE,CREATE')\n AND NOT EXISTS(SELECT 1 FROM rel r,owner o WHERE r.relowner<>o.oid\n  OR EXISTS(SELECT 1 FROM aclexplode(coalesce(r.relacl,acldefault('r',r.relowner))) a WHERE a.grantee<>o.oid OR a.grantor<>o.oid)\n  OR EXISTS(SELECT 1 FROM pg_attribute c CROSS JOIN LATERAL aclexplode(c.attacl) a WHERE c.attrelid=r.oid AND c.attnum>0 AND NOT c.attisdropped AND (a.grantee<>o.oid OR a.grantor<>o.oid))\n  OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid AND (pg_has_role(u.oid,o.oid,'MEMBER') OR has_table_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER') OR has_any_column_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,REFERENCES'))))\n AND NOT EXISTS(SELECT 1 FROM seq s,owner o WHERE s.relowner<>o.oid\n  OR EXISTS(SELECT 1 FROM aclexplode(coalesce(s.relacl,acldefault('s',s.relowner))) a WHERE a.grantee<>o.oid OR a.grantor<>o.oid)\n  OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid AND has_sequence_privilege(u.oid,s.oid,'USAGE,SELECT,UPDATE')))\n AND NOT EXISTS(SELECT 1 FROM fn p,owner o WHERE p.proowner<>o.oid\n  OR NOT EXISTS(SELECT 1 FROM aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a WHERE a.grantee=0 AND a.grantor=o.oid AND a.privilege_type='EXECUTE' AND NOT a.is_grantable)\n  OR EXISTS(SELECT 1 FROM aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a WHERE a.grantor<>o.oid OR NOT(a.grantee=o.oid OR (a.grantee=0 AND a.privilege_type='EXECUTE' AND NOT a.is_grantable))))\n AND NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a,owner o WHERE d.defaclrole=o.oid AND d.defaclobjtype IN('r','S') AND d.defaclnamespace IN(0,(SELECT oid FROM pub)) AND (a.grantee<>o.oid OR a.grantor<>o.oid));\nCOMMIT;\n"
M010_RETIRE="SET LOCAL search_path=pg_catalog;\nDO $$\nDECLARE fresh_epoch uuid:=gen_random_uuid(); current_scope uuid;\nBEGIN\n SELECT server_scope INTO STRICT current_scope FROM public.messenger_platform_config WHERE singleton;\n IF current_scope='00000000-0000-0000-0000-000000000000' THEN RAISE EXCEPTION 'restored Messenger scope unavailable'; END IF;\n IF current_database()<>'messenger' OR current_user<>'phara_messenger' OR session_user<>'phara_messenger'\n OR (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations) IS DISTINCT FROM ARRAY(SELECT generate_series(1,10))\n OR NOT EXISTS(SELECT 1 FROM public.messenger_platform_config WHERE singleton AND server_scope=current_scope) THEN RAISE EXCEPTION 'exact recovery target mismatch'; END IF;\n IF EXISTS(SELECT 1 FROM public.messenger_draft_quiet_fence_context WHERE incarnation=fresh_epoch OR server_scope<>current_scope) OR EXISTS(SELECT 1 FROM public.messenger_channel_mention_review_intent WHERE incarnation=fresh_epoch) OR EXISTS(SELECT 1 FROM public.messenger_draft_quiet_fence_inbox WHERE incarnation=fresh_epoch) OR EXISTS(SELECT 1 FROM public.messenger_draft_quiet_writer_claims WHERE incarnation=fresh_epoch) THEN RAISE EXCEPTION 'recovery incarnation replay'; END IF;\n UPDATE public.messenger_draft_quiet_fence_context SET incarnation=fresh_epoch,phase='unknown',event_id=NULL WHERE singleton;\n UPDATE public.messenger_draft_quiet_fence_recipient SET phase='unknown',event_id=NULL;\n UPDATE public.messenger_draft_quiet_receiver_leases SET state='closed',lease_until=LEAST(lease_until,clock_timestamp()) WHERE state<>'closed';\n UPDATE public.messenger_draft_quiet_fence_inbox SET drain_state='unconfirmed',terminal_at=clock_timestamp() WHERE drain_state='pending';\n UPDATE public.messenger_channel_mention_review_dispatch SET state='suppressed' WHERE state IN ('pending','consumed');\n IF EXISTS(SELECT 1 FROM public.messenger_draft_quiet_fence_context WHERE phase<>'unknown') OR EXISTS(SELECT 1 FROM public.messenger_draft_quiet_fence_recipient WHERE phase<>'unknown') OR EXISTS(SELECT 1 FROM public.messenger_draft_quiet_receiver_leases WHERE state<>'closed') OR EXISTS(SELECT 1 FROM public.messenger_draft_quiet_fence_inbox WHERE drain_state='pending') OR EXISTS(SELECT 1 FROM public.messenger_channel_mention_review_dispatch WHERE state IN ('pending','consumed')) THEN RAISE EXCEPTION 'old receiver admission survived'; END IF;\nEND $$;\n"

def m010_query(sql,snapshot=None):
    body='\n'.join(line for line in sql.splitlines() if line.strip() not in ('BEGIN READ ONLY;','COMMIT;','SET LOCAL search_path=pg_catalog;'))
    command='BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;\n'
    if snapshot is not None:
        require(isinstance(snapshot,str) and re.fullmatch(r'[0-9A-Fa-f]{8}-[0-9A-Fa-f]{8}-[0-9]{1,10}',snapshot),'invalid M010 snapshot')
        command+="SET TRANSACTION SNAPSHOT '"+snapshot+"';\n"
    command+='SET LOCAL search_path=pg_catalog;\n'+body+'\nCOMMIT;'
    return subprocess.check_output(common.PSQL+['-c',command],text=True,encoding='utf-8',stderr=subprocess.DEVNULL).strip()

def verify_m010_catalog(scope,snapshot=None):
    require(storage_backend()=='local','M010 capture/restore requires reviewed local backend')
    require(UUID.fullmatch(scope) and scope!='00000000-0000-0000-0000-000000000000','invalid M010 scope')
    require(m010_query("SELECT EXISTS(SELECT 1 FROM public.messenger_platform_config WHERE singleton AND server_scope='"+scope+"'::uuid);",snapshot)=='t','M010 current scope mismatch')
    require(m010_query(M009_SHAPE10,snapshot)==M009_PIN and m010_query(M009_ACL10,snapshot)=='t' and m010_query(M010_CATALOG,snapshot)==M010_PIN,'M010 exact prior and new catalogue/ACL mismatch')

def verify_m010_dump_inventory(path):
    raw=subprocess.check_output(['pg_restore','--list',str(path)],text=True,encoding='utf-8',stderr=subprocess.DEVNULL)
    require(len(raw)<=4*1024*1024,'M010 archive inventory exceeds bound')
    tables=re.findall(r'^\d+; \d+ \d+ TABLE public ([a-z0-9_]+) [^\r\n]+$',raw,re.M);data=re.findall(r'^\d+; \d+ \d+ TABLE DATA public ([a-z0-9_]+) [^\r\n]+$',raw,re.M)
    require(all(tables.count(t)==1 and data.count(t)==1 for t in M010_DURABLE),'M010 durable archive inventory mismatch')

def restore_m010(scope):
    verify_m010_catalog(scope)
    subprocess.run(common.PSQL+['--dbname=messenger','--single-transaction','--file=-'],input=M010_RETIRE.encode('utf-8'),check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
    verify_m010_catalog(scope)


# Exact M011 catalogue and ACL source; historical schema10 constants remain unchanged.
M011_PIN="7ec3c13c692eea579dc85d47ed715b7b79893502ced8cbfde7efe5c1ee640882"
M011_CATALOG='-- Exact Messenger11 complete ordinary catalogue including M011; M010 independently pinned.\nBEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\nWITH rel AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=\'public\' AND c.relname=ANY(ARRAY[\'messenger_schema_migrations\',\'messenger_platform_config\',\'messenger_webhook_inbox\',\'messenger_webhook_nonces\',\'messenger_identity_projection\',\'messenger_session_revocations\',\'messenger_channels\',\'messenger_channel_members\',\'messenger_direct_pairs\',\'messenger_navigation_preferences\',\'messenger_categories\',\'messenger_category_items\',\'messenger_direct_preferences\',\'messenger_channel_streams\',\'messenger_messages\',\'messenger_channel_event_log\',\'messenger_stream_acknowledgements\',\'messenger_receipt_checkpoints\',\'messenger_receipt_ranges\',\'messenger_message_reactions\',\'messenger_message_refs\',\'messenger_message_hides\',\'messenger_channel_pins\',\'messenger_message_action_audit\',\'messenger_context_revisions\',\'messenger_voice_moderation\',\'messenger_voice_moderation_audit\',\'messenger_voice_social_preferences\',\'messenger_voice_ring_requests\',\'messenger_message_attachments\',\'messenger_channel_personal_preferences\',\'messenger_channel_info_metadata\'])),\n seq AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=\'public\' AND c.relname=ANY(ARRAY[\'messenger_channel_members_id_seq\',\'messenger_receipt_ranges_id_seq\',\'messenger_message_action_audit_id_seq\',\'messenger_voice_moderation_audit_id_seq\'])),\n fn AS (SELECT p.* FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname=\'public\' AND p.proname=ANY(ARRAY[\'messenger_channel_membership_wake\',\'messenger_channel_archive_wake\',\'messenger_invalidate_member_context\',\'messenger_invalidate_channel_context\',\'messenger_delete_message_attachments\'])),\n idx AS (SELECT i.* FROM pg_index i JOIN rel r ON r.oid=i.indrelid),\n trg AS (SELECT t.* FROM pg_trigger t JOIN rel r ON r.oid=t.tgrelid WHERE NOT t.tgisinternal),\n exact AS (SELECT\n (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations)=ARRAY(SELECT generate_series(1,11))\n AND (SELECT count(*) FROM rel)=32 AND (SELECT count(*) FROM seq)=4 AND (SELECT count(*) FROM fn)=5\n AND (SELECT count(*) FROM trg)=7 AND NOT EXISTS(SELECT 1 FROM trg WHERE NOT tgname=ANY(ARRAY[\'messenger_channel_membership_wake\',\'messenger_channel_archive_wake\',\'messenger_invalidate_member_context\',\'messenger_invalidate_hide_context\',\'messenger_invalidate_archive_context\',\'messenger_invalidate_delete_context\',\'messenger_delete_message_attachments\']))\n AND NOT EXISTS(SELECT 1 FROM rel WHERE relkind<>\'r\' OR relpersistence<>\'p\' OR relrowsecurity OR relforcerowsecurity OR relispartition)\n AND NOT EXISTS(SELECT 1 FROM seq WHERE relkind<>\'S\' OR relpersistence<>\'p\')\n AND NOT EXISTS(SELECT 1 FROM fn WHERE prokind<>\'f\' OR pronargs<>0 OR prorettype<>\'trigger\'::regtype OR prosecdef)\n AND NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=\'public\'\n AND c.oid NOT IN(SELECT oid FROM rel) AND c.oid NOT IN(SELECT oid FROM seq) AND c.oid NOT IN(SELECT indexrelid FROM idx) AND NOT(c.relkind=\'r\' AND c.relname IN (\'messenger_channel_mention_review_dispatch\',\'messenger_channel_mention_review_intent\',\'messenger_channel_mention_review_rate\',\'messenger_draft_quiet_fence_context\',\'messenger_draft_quiet_fence_expected\',\'messenger_draft_quiet_fence_inbox\',\'messenger_draft_quiet_fence_nonces\',\'messenger_draft_quiet_fence_recipient\',\'messenger_draft_quiet_receiver_leases\',\'messenger_draft_quiet_writer_claims\')) AND NOT(c.relkind=\'i\' AND EXISTS(SELECT 1 FROM pg_index i JOIN pg_class x ON x.oid=i.indrelid JOIN pg_namespace n2 ON n2.oid=x.relnamespace WHERE i.indexrelid=c.oid AND n2.nspname=\'public\' AND x.relname IN (\'messenger_channel_mention_review_dispatch\',\'messenger_channel_mention_review_intent\',\'messenger_channel_mention_review_rate\',\'messenger_draft_quiet_fence_context\',\'messenger_draft_quiet_fence_expected\',\'messenger_draft_quiet_fence_inbox\',\'messenger_draft_quiet_fence_nonces\',\'messenger_draft_quiet_fence_recipient\',\'messenger_draft_quiet_receiver_leases\',\'messenger_draft_quiet_writer_claims\'))))\n AND NOT EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname=\'public\' AND p.oid NOT IN(SELECT oid FROM fn))\n AS ok),\n entries AS (\n SELECT \'table|\'||relname||\'|\'||relkind::text||\'|\'||relpersistence::text||\'|\'||relrowsecurity||\'|\'||relforcerowsecurity AS line FROM rel\n UNION ALL SELECT \'column|\'||r.relname||\'|\'||a.attnum||\'|\'||a.attname||\'|\'||format_type(a.atttypid,a.atttypmod)||\'|\'||a.attnotnull||\'|\'||a.attidentity::text||\'|\'||a.attgenerated::text||\'|\'||coalesce(n.nspname||\'.\'||co.collname,\'\')||\'|\'||coalesce(pg_get_expr(d.adbin,d.adrelid),\'\')\n FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid LEFT JOIN pg_attrdef d ON d.adrelid=r.oid AND d.adnum=a.attnum LEFT JOIN pg_collation co ON co.oid=a.attcollation LEFT JOIN pg_namespace n ON n.oid=co.collnamespace WHERE a.attnum>0 AND NOT a.attisdropped\n UNION ALL SELECT \'constraint|\'||r.relname||\'|\'||k.conname||\'|\'||k.convalidated||\'|\'||k.condeferrable||\'|\'||k.condeferred||\'|\'||k.connoinherit||\'|\'||pg_get_constraintdef(k.oid,false) FROM rel r JOIN pg_constraint k ON k.conrelid=r.oid\n UNION ALL SELECT \'index|\'||r.relname||\'|\'||i.indisvalid||\'|\'||i.indisready||\'|\'||i.indislive||\'|\'||i.indisunique||\'|\'||i.indisprimary||\'|\'||i.indisexclusion||\'|\'||pg_get_indexdef(i.indexrelid) FROM rel r JOIN idx i ON i.indrelid=r.oid\n UNION ALL SELECT \'sequence|\'||s.relname||\'|\'||format_type(q.seqtypid,NULL)||\'|\'||q.seqstart||\'|\'||q.seqincrement||\'|\'||q.seqmax||\'|\'||q.seqmin||\'|\'||q.seqcache||\'|\'||q.seqcycle||\'|\'||r.relname||\'|\'||a.attname||\'|\'||d.deptype::text\n FROM seq s JOIN pg_sequence q ON q.seqrelid=s.oid JOIN pg_depend d ON d.classid=\'pg_class\'::regclass AND d.objid=s.oid AND d.refclassid=\'pg_class\'::regclass AND d.deptype=\'i\' JOIN rel r ON r.oid=d.refobjid JOIN pg_attribute a ON a.attrelid=r.oid AND a.attnum=d.refobjsubid\n UNION ALL SELECT \'function|\'||p.proname||\'|\'||pg_get_functiondef(p.oid) FROM fn p\n UNION ALL SELECT \'trigger|\'||r.relname||\'|\'||t.tgenabled::text||\'|\'||pg_get_triggerdef(t.oid,false) FROM trg t JOIN rel r ON r.oid=t.tgrelid\n )\nSELECT CASE WHEN (SELECT ok FROM exact) AND (SELECT count(*) FROM entries WHERE left(line,9)=\'sequence|\')=4\n THEN encode(sha256(convert_to(string_agg(line,chr(10) ORDER BY line COLLATE "C"),\'UTF8\')),\'hex\') ELSE NULL END FROM entries;\nCOMMIT;\n'
M011_ACL="-- Exact Messenger11 complete ordinary catalogue including M011; M010 independently pinned.\nBEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\nWITH rel AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=ANY(ARRAY['messenger_schema_migrations','messenger_platform_config','messenger_webhook_inbox','messenger_webhook_nonces','messenger_identity_projection','messenger_session_revocations','messenger_channels','messenger_channel_members','messenger_direct_pairs','messenger_navigation_preferences','messenger_categories','messenger_category_items','messenger_direct_preferences','messenger_channel_streams','messenger_messages','messenger_channel_event_log','messenger_stream_acknowledgements','messenger_receipt_checkpoints','messenger_receipt_ranges','messenger_message_reactions','messenger_message_refs','messenger_message_hides','messenger_channel_pins','messenger_message_action_audit','messenger_context_revisions','messenger_voice_moderation','messenger_voice_moderation_audit','messenger_voice_social_preferences','messenger_voice_ring_requests','messenger_message_attachments','messenger_channel_personal_preferences','messenger_channel_info_metadata'])),\n seq AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=ANY(ARRAY['messenger_channel_members_id_seq','messenger_receipt_ranges_id_seq','messenger_message_action_audit_id_seq','messenger_voice_moderation_audit_id_seq'])),\n fn AS (SELECT p.* FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND p.proname=ANY(ARRAY['messenger_channel_membership_wake','messenger_channel_archive_wake','messenger_invalidate_member_context','messenger_invalidate_channel_context','messenger_delete_message_attachments'])),\n idx AS (SELECT i.* FROM pg_index i JOIN rel r ON r.oid=i.indrelid),\n trg AS (SELECT t.* FROM pg_trigger t JOIN rel r ON r.oid=t.tgrelid WHERE NOT t.tgisinternal),\n exact AS (SELECT\n (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations)=ARRAY(SELECT generate_series(1,11))\n AND (SELECT count(*) FROM rel)=32 AND (SELECT count(*) FROM seq)=4 AND (SELECT count(*) FROM fn)=5\n AND (SELECT count(*) FROM trg)=7 AND NOT EXISTS(SELECT 1 FROM trg WHERE NOT tgname=ANY(ARRAY['messenger_channel_membership_wake','messenger_channel_archive_wake','messenger_invalidate_member_context','messenger_invalidate_hide_context','messenger_invalidate_archive_context','messenger_invalidate_delete_context','messenger_delete_message_attachments']))\n AND NOT EXISTS(SELECT 1 FROM rel WHERE relkind<>'r' OR relpersistence<>'p' OR relrowsecurity OR relforcerowsecurity OR relispartition)\n AND NOT EXISTS(SELECT 1 FROM seq WHERE relkind<>'S' OR relpersistence<>'p')\n AND NOT EXISTS(SELECT 1 FROM fn WHERE prokind<>'f' OR pronargs<>0 OR prorettype<>'trigger'::regtype OR prosecdef)\n AND NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'\n AND c.oid NOT IN(SELECT oid FROM rel) AND c.oid NOT IN(SELECT oid FROM seq) AND c.oid NOT IN(SELECT indexrelid FROM idx) AND NOT(c.relkind='r' AND c.relname IN ('messenger_channel_mention_review_dispatch','messenger_channel_mention_review_intent','messenger_channel_mention_review_rate','messenger_draft_quiet_fence_context','messenger_draft_quiet_fence_expected','messenger_draft_quiet_fence_inbox','messenger_draft_quiet_fence_nonces','messenger_draft_quiet_fence_recipient','messenger_draft_quiet_receiver_leases','messenger_draft_quiet_writer_claims')) AND NOT(c.relkind='i' AND EXISTS(SELECT 1 FROM pg_index i JOIN pg_class x ON x.oid=i.indrelid JOIN pg_namespace n2 ON n2.oid=x.relnamespace WHERE i.indexrelid=c.oid AND n2.nspname='public' AND x.relname IN ('messenger_channel_mention_review_dispatch','messenger_channel_mention_review_intent','messenger_channel_mention_review_rate','messenger_draft_quiet_fence_context','messenger_draft_quiet_fence_expected','messenger_draft_quiet_fence_inbox','messenger_draft_quiet_fence_nonces','messenger_draft_quiet_fence_recipient','messenger_draft_quiet_receiver_leases','messenger_draft_quiet_writer_claims'))))\n AND NOT EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND p.oid NOT IN(SELECT oid FROM fn))\n AS ok),\n owner AS (SELECT oid FROM pg_roles WHERE rolname=current_user AND rolname='phara_messenger' AND NOT rolsuper AND NOT rolcreaterole AND NOT rolcreatedb AND NOT rolreplication AND NOT rolbypassrls),\n db AS (SELECT * FROM pg_database WHERE datname=current_database() AND datname='messenger'),\n pub AS (SELECT * FROM pg_namespace WHERE nspname='public')\nSELECT (SELECT ok FROM exact) AND current_user=session_user AND (SELECT count(*) FROM owner)=1\n AND (SELECT count(*) FROM db)=1 AND (SELECT count(*) FROM pub)=1\n AND EXISTS(SELECT 1 FROM db JOIN pg_roles u ON u.oid=datdba WHERE u.rolname='phara_messenger_bootstrap')\n AND NOT EXISTS(SELECT 1 FROM db CROSS JOIN LATERAL aclexplode(coalesce(datacl,acldefault('d',datdba))) a WHERE a.grantee=0)\n AND NOT EXISTS(SELECT 1 FROM pub CROSS JOIN LATERAL aclexplode(coalesce(nspacl,acldefault('n',nspowner))) a WHERE a.grantee=0 AND a.privilege_type='CREATE')\n AND has_database_privilege(current_user,current_database(),'CONNECT') AND has_schema_privilege(current_user,'public','USAGE,CREATE')\n AND NOT EXISTS(SELECT 1 FROM rel r,owner o WHERE r.relowner<>o.oid\n  OR EXISTS(SELECT 1 FROM aclexplode(coalesce(r.relacl,acldefault('r',r.relowner))) a WHERE a.grantee<>o.oid OR a.grantor<>o.oid)\n  OR EXISTS(SELECT 1 FROM pg_attribute c CROSS JOIN LATERAL aclexplode(c.attacl) a WHERE c.attrelid=r.oid AND c.attnum>0 AND NOT c.attisdropped AND (a.grantee<>o.oid OR a.grantor<>o.oid))\n  OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid AND (pg_has_role(u.oid,o.oid,'MEMBER') OR has_table_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER') OR has_any_column_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,REFERENCES'))))\n AND NOT EXISTS(SELECT 1 FROM seq s,owner o WHERE s.relowner<>o.oid\n  OR EXISTS(SELECT 1 FROM aclexplode(coalesce(s.relacl,acldefault('s',s.relowner))) a WHERE a.grantee<>o.oid OR a.grantor<>o.oid)\n  OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid AND has_sequence_privilege(u.oid,s.oid,'USAGE,SELECT,UPDATE')))\n AND NOT EXISTS(SELECT 1 FROM fn p,owner o WHERE p.proowner<>o.oid\n  OR NOT EXISTS(SELECT 1 FROM aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a WHERE a.grantee=0 AND a.grantor=o.oid AND a.privilege_type='EXECUTE' AND NOT a.is_grantable)\n  OR EXISTS(SELECT 1 FROM aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a WHERE a.grantor<>o.oid OR NOT(a.grantee=o.oid OR (a.grantee=0 AND a.privilege_type='EXECUTE' AND NOT a.is_grantable))))\n AND NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a,owner o WHERE d.defaclrole=o.oid AND d.defaclobjtype IN('r','S') AND d.defaclnamespace IN(0,(SELECT oid FROM pub)) AND (a.grantee<>o.oid OR a.grantor<>o.oid));\nCOMMIT;\n"
M010_CATALOG11='BEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\nWITH names(name,persistence) AS (VALUES (\'messenger_channel_mention_review_dispatch\',\'p\'),(\'messenger_channel_mention_review_intent\',\'p\'),(\'messenger_channel_mention_review_rate\',\'p\'),(\'messenger_draft_quiet_fence_context\',\'p\'),(\'messenger_draft_quiet_fence_expected\',\'p\'),(\'messenger_draft_quiet_fence_inbox\',\'p\'),(\'messenger_draft_quiet_fence_nonces\',\'p\'),(\'messenger_draft_quiet_fence_recipient\',\'p\'),(\'messenger_draft_quiet_receiver_leases\',\'p\'),(\'messenger_draft_quiet_writer_claims\',\'p\')),\n rel AS (SELECT c.*,e.persistence FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace JOIN names e ON e.name=c.relname WHERE n.nspname=\'public\'),\n idx AS (SELECT i.* FROM pg_index i JOIN rel r ON r.oid=i.indrelid),\n entries AS (\n SELECT jsonb_build_array(\'table\',relname,relkind,relpersistence,relrowsecurity,relforcerowsecurity,relispartition)::text line FROM rel\n UNION ALL SELECT jsonb_build_array(\'column\',r.relname,a.attnum,a.attname,format_type(a.atttypid,a.atttypmod),a.attnotnull,a.attidentity,a.attgenerated,coalesce(a.attcollation::regcollation::text,\'\'),coalesce(pg_get_expr(d.adbin,d.adrelid),\'\'))::text FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum WHERE a.attnum>0 AND NOT a.attisdropped\n UNION ALL SELECT jsonb_build_array(\'constraint\',r.relname,k.conname,k.convalidated,k.condeferrable,k.condeferred,k.connoinherit,pg_get_constraintdef(k.oid,false))::text FROM rel r JOIN pg_constraint k ON k.conrelid=r.oid\n UNION ALL SELECT jsonb_build_array(\'index\',r.relname,i.indisvalid,i.indisready,i.indislive,i.indisunique,i.indisprimary,i.indisexclusion,pg_get_indexdef(i.indexrelid))::text FROM rel r JOIN idx i ON i.indrelid=r.oid),\n exact AS (SELECT current_database()=\'messenger\' AND current_user=\'phara_messenger\' AND current_user=session_user\n AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND oid<>10 AND rolcanlogin AND NOT(rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls))\n AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member=current_user::regrole OR roleid=current_user::regrole)\n AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=\'phara_messenger_bootstrap\' AND rolcanlogin AND rolsuper AND rolname<>current_user)\n AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba=\'phara_messenger_bootstrap\'::regrole)\n AND (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations)=ARRAY(SELECT generate_series(1,11))\n AND EXISTS(SELECT 1 FROM public.messenger_platform_config WHERE singleton AND server_scope<>\'00000000-0000-0000-0000-000000000000\'::uuid)\n AND (SELECT count(*) FROM rel)=10\n AND NOT EXISTS(SELECT 1 FROM rel WHERE relkind<>\'r\' OR relpersistence::text<>persistence OR relowner<>current_user::regrole OR relrowsecurity OR relforcerowsecurity OR relispartition)\n AND NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=\'public\' AND (starts_with(c.relname,\'messenger_draft_quiet_\') OR starts_with(c.relname,\'messenger_channel_mention_review_\')) AND c.oid NOT IN(SELECT oid FROM rel) AND c.oid NOT IN(SELECT indexrelid FROM idx))\n AND NOT EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname=\'public\' AND (starts_with(p.proname,\'messenger_draft_quiet_\') OR starts_with(p.proname,\'messenger_channel_mention_review_\')))\n AND NOT EXISTS(SELECT 1 FROM pg_trigger t JOIN rel r ON r.oid=t.tgrelid WHERE NOT t.tgisinternal OR t.tgenabled<>\'O\')\n AND NOT EXISTS(SELECT 1 FROM pg_policy p JOIN rel r ON r.oid=p.polrelid)\n AND NOT EXISTS(SELECT 1 FROM pg_rewrite w JOIN rel r ON r.oid=w.ev_class)\n AND NOT EXISTS(SELECT 1 FROM pg_constraint k JOIN rel r ON r.oid=k.conrelid WHERE NOT k.convalidated)\n AND NOT EXISTS(SELECT 1 FROM idx WHERE NOT indisvalid OR NOT indisready OR NOT indislive)\n AND NOT EXISTS(SELECT 1 FROM rel r WHERE NOT EXISTS(SELECT 1 FROM pg_constraint k WHERE k.conrelid=r.oid AND k.contype=\'p\'))\n AND NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a WHERE d.defaclrole=current_user::regrole AND d.defaclobjtype=\'r\' AND d.defaclnamespace IN(0,(SELECT oid FROM pg_namespace WHERE nspname=\'public\')) AND (a.grantee<>d.defaclrole OR a.grantor<>d.defaclrole))\n AND NOT EXISTS(SELECT 1 FROM rel r CROSS JOIN LATERAL aclexplode(COALESCE(r.relacl,acldefault(\'r\',r.relowner))) a WHERE a.grantee<>r.relowner OR a.grantor<>r.relowner)\n AND NOT EXISTS(SELECT 1 FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid WHERE a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL)\n AND NOT EXISTS(SELECT 1 FROM rel r CROSS JOIN pg_roles candidate WHERE candidate.rolcanlogin AND NOT candidate.rolsuper AND candidate.oid<>r.relowner AND (pg_has_role(candidate.oid,r.relowner,\'MEMBER\') OR has_table_privilege(candidate.oid,r.oid,\'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER\') OR has_any_column_privilege(candidate.oid,r.oid,\'SELECT,INSERT,UPDATE,REFERENCES\'))) AS ok)\n SELECT CASE WHEN (SELECT ok FROM exact) THEN encode(sha256(convert_to(string_agg(line,chr(10) ORDER BY line COLLATE "C"),\'UTF8\')),\'hex\') ELSE \'refused\' END FROM entries;\nCOMMIT;\n'
# The exact historical retirement differs only in the independently admitted ledger.
M010_RETIRE11=M010_RETIRE.replace('generate_series(1,10)','generate_series(1,11)')

# M011 migration explicitly revoked PUBLIC privileges on these two exact tables.
# pg_restore --no-privileges restores default (NULL) ACLs; reproduce only the
# original explicit owner-only representation after the complete effective ACL
# gate, never repair unexpected grants or normalize historical objects.
# Both predicates cover exactly the new relation names and their ordinary owner;
# NULL is accepted only before the repair, if the effective privileges are
# exactly the defaults. Lock both targets and recheck in the restore transaction.
M011_EFFECTIVE_ACL_PREDICATE="""(SELECT count(*)=2 AND bool_and(c.relkind='r' AND c.relowner=current_user::regrole AND coalesce(c.relacl,acldefault('r',c.relowner))=acldefault('r',c.relowner) AND NOT EXISTS(SELECT 1 FROM aclexplode(coalesce(c.relacl,acldefault('r',c.relowner))) a WHERE a.grantee<>c.relowner OR a.grantor<>c.relowner))
 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname IN ('messenger_channel_personal_preferences','messenger_channel_info_metadata'))"""
M011_EXPLICIT_ACL_PREDICATE="""(SELECT count(*)=2 AND bool_and(c.relkind='r' AND c.relowner=current_user::regrole AND c.relacl IS NOT NULL AND c.relacl=acldefault('r',c.relowner) AND NOT EXISTS(SELECT 1 FROM aclexplode(c.relacl) a WHERE a.grantee<>c.relowner OR a.grantor<>c.relowner))
 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname IN ('messenger_channel_personal_preferences','messenger_channel_info_metadata'))"""
M011_EXPLICIT_ACL="SELECT "+M011_EXPLICIT_ACL_PREDICATE+";"
M011_RESTORE_ACL="""LOCK TABLE public.messenger_channel_personal_preferences,public.messenger_channel_info_metadata IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN IF NOT """+M011_EFFECTIVE_ACL_PREDICATE+""" THEN RAISE EXCEPTION 'exact M011 owner ACL precondition refused'; END IF; END $$;
REVOKE ALL ON public.messenger_channel_personal_preferences,public.messenger_channel_info_metadata FROM PUBLIC;
DO $$ BEGIN IF NOT """+M011_EXPLICIT_ACL_PREDICATE+""" THEN RAISE EXCEPTION 'exact M011 explicit owner ACL restoration refused'; END IF; END $$;
"""

def verify_m011_catalog(scope,snapshot=None):
    require(re.fullmatch(r'[a-f0-9]{64}',M011_PIN),'M011 exact independently measured catalogue unavailable')
    require(storage_backend()=='local' and UUID.fullmatch(scope) and scope!='00000000-0000-0000-0000-000000000000','M011 scope/backend mismatch')
    require(m010_query("SELECT EXISTS(SELECT 1 FROM public.messenger_platform_config WHERE singleton AND server_scope='"+scope+"'::uuid);",snapshot)=='t','M011 current scope mismatch')
    require(m010_query(M011_CATALOG,snapshot)==M011_PIN and m010_query(M011_ACL,snapshot)=='t' and m010_query(M010_CATALOG11,snapshot)==M010_PIN,'M011 exact catalogue/ACL or M010 preservation mismatch')

def verify_m011_dump_inventory(path):
    raw=subprocess.check_output(['pg_restore','--list',str(path)],text=True,encoding='utf-8',stderr=subprocess.DEVNULL)
    require(len(raw)<=4*1024*1024,'M011 archive inventory exceeds bound')
    tables=re.findall(r'^\d+; \d+ \d+ TABLE public ([a-z0-9_]+) [^\r\n]+$',raw,re.M);data=re.findall(r'^\d+; \d+ \d+ TABLE DATA public ([a-z0-9_]+) [^\r\n]+$',raw,re.M)
    require(all(tables.count(t)==1 and data.count(t)==1 for t in M010_DURABLE+M011_DURABLE),'M011 durable archive inventory mismatch')

def verify_m011_explicit_acl(snapshot=None):
    require(m010_query(M011_EXPLICIT_ACL,snapshot)=='t','M011 exact explicit owner ACL mismatch')

def restore_m011(scope):
    # Full target schema/effective ACL check first. A foreign grant must fail
    # here before the explicit PUBLIC revoke can change any representation.
    verify_m011_catalog(scope)
    subprocess.run(common.PSQL+['--dbname=messenger','--single-transaction','--file=-'],input=(M010_RETIRE11+M011_RESTORE_ACL).encode('utf-8'),check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
    verify_m011_catalog(scope)
    verify_m011_explicit_acl()



# M012 preserves both historical terminal history and prospective attempts;
# restored in-flight attempts stay unconfirmed, never become delivery ACKs.
M012_DURABLE=("messenger_quiet_prospective_attempts","messenger_quiet_prospective_epochs","messenger_quiet_prospective_fence_events","messenger_quiet_prospective_policy_fences")
M012_PIN="3ed7f0cb1394091b119568eeb7d6512fd94fc56a6960c55b3c2e325e7e714f85"
M012_CATALOG='-- Exact Messenger11 complete ordinary catalogue including M011; M010 independently pinned.\nBEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\nWITH rel AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=\'public\' AND c.relname=ANY(ARRAY[\'messenger_schema_migrations\',\'messenger_platform_config\',\'messenger_webhook_inbox\',\'messenger_webhook_nonces\',\'messenger_identity_projection\',\'messenger_session_revocations\',\'messenger_channels\',\'messenger_channel_members\',\'messenger_direct_pairs\',\'messenger_navigation_preferences\',\'messenger_categories\',\'messenger_category_items\',\'messenger_direct_preferences\',\'messenger_channel_streams\',\'messenger_messages\',\'messenger_channel_event_log\',\'messenger_stream_acknowledgements\',\'messenger_receipt_checkpoints\',\'messenger_receipt_ranges\',\'messenger_message_reactions\',\'messenger_message_refs\',\'messenger_message_hides\',\'messenger_channel_pins\',\'messenger_message_action_audit\',\'messenger_context_revisions\',\'messenger_voice_moderation\',\'messenger_voice_moderation_audit\',\'messenger_voice_social_preferences\',\'messenger_voice_ring_requests\',\'messenger_message_attachments\',\'messenger_channel_personal_preferences\',\'messenger_channel_info_metadata\',\'messenger_quiet_prospective_attempts\',\'messenger_quiet_prospective_epochs\',\'messenger_quiet_prospective_fence_events\',\'messenger_quiet_prospective_policy_fences\'])),\n seq AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=\'public\' AND c.relname=ANY(ARRAY[\'messenger_channel_members_id_seq\',\'messenger_receipt_ranges_id_seq\',\'messenger_message_action_audit_id_seq\',\'messenger_voice_moderation_audit_id_seq\'])),\n fn AS (SELECT p.* FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname=\'public\' AND p.proname=ANY(ARRAY[\'messenger_channel_membership_wake\',\'messenger_channel_archive_wake\',\'messenger_invalidate_member_context\',\'messenger_invalidate_channel_context\',\'messenger_delete_message_attachments\'])),\n idx AS (SELECT i.* FROM pg_index i JOIN rel r ON r.oid=i.indrelid),\n trg AS (SELECT t.* FROM pg_trigger t JOIN rel r ON r.oid=t.tgrelid WHERE NOT t.tgisinternal),\n exact AS (SELECT\n (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations)=ARRAY(SELECT generate_series(1,12))\n AND (SELECT count(*) FROM rel)=36 AND (SELECT count(*) FROM seq)=4 AND (SELECT count(*) FROM fn)=5\n AND (SELECT count(*) FROM trg)=7 AND NOT EXISTS(SELECT 1 FROM trg WHERE NOT tgname=ANY(ARRAY[\'messenger_channel_membership_wake\',\'messenger_channel_archive_wake\',\'messenger_invalidate_member_context\',\'messenger_invalidate_hide_context\',\'messenger_invalidate_archive_context\',\'messenger_invalidate_delete_context\',\'messenger_delete_message_attachments\']))\n AND NOT EXISTS(SELECT 1 FROM rel WHERE relkind<>\'r\' OR relpersistence<>\'p\' OR relrowsecurity OR relforcerowsecurity OR relispartition)\n AND NOT EXISTS(SELECT 1 FROM seq WHERE relkind<>\'S\' OR relpersistence<>\'p\')\n AND NOT EXISTS(SELECT 1 FROM fn WHERE prokind<>\'f\' OR pronargs<>0 OR prorettype<>\'trigger\'::regtype OR prosecdef)\n AND NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=\'public\'\n AND c.oid NOT IN(SELECT oid FROM rel) AND c.oid NOT IN(SELECT oid FROM seq) AND c.oid NOT IN(SELECT indexrelid FROM idx) AND NOT(c.relkind=\'r\' AND c.relname IN (\'messenger_channel_mention_review_dispatch\',\'messenger_channel_mention_review_intent\',\'messenger_channel_mention_review_rate\',\'messenger_draft_quiet_fence_context\',\'messenger_draft_quiet_fence_expected\',\'messenger_draft_quiet_fence_inbox\',\'messenger_draft_quiet_fence_nonces\',\'messenger_draft_quiet_fence_recipient\',\'messenger_draft_quiet_receiver_leases\',\'messenger_draft_quiet_writer_claims\')) AND NOT(c.relkind=\'i\' AND EXISTS(SELECT 1 FROM pg_index i JOIN pg_class x ON x.oid=i.indrelid JOIN pg_namespace n2 ON n2.oid=x.relnamespace WHERE i.indexrelid=c.oid AND n2.nspname=\'public\' AND x.relname IN (\'messenger_channel_mention_review_dispatch\',\'messenger_channel_mention_review_intent\',\'messenger_channel_mention_review_rate\',\'messenger_draft_quiet_fence_context\',\'messenger_draft_quiet_fence_expected\',\'messenger_draft_quiet_fence_inbox\',\'messenger_draft_quiet_fence_nonces\',\'messenger_draft_quiet_fence_recipient\',\'messenger_draft_quiet_receiver_leases\',\'messenger_draft_quiet_writer_claims\'))))\n AND NOT EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname=\'public\' AND p.oid NOT IN(SELECT oid FROM fn))\n AS ok),\n entries AS (\n SELECT \'table|\'||relname||\'|\'||relkind::text||\'|\'||relpersistence::text||\'|\'||relrowsecurity||\'|\'||relforcerowsecurity AS line FROM rel\n UNION ALL SELECT \'column|\'||r.relname||\'|\'||a.attnum||\'|\'||a.attname||\'|\'||format_type(a.atttypid,a.atttypmod)||\'|\'||a.attnotnull||\'|\'||a.attidentity::text||\'|\'||a.attgenerated::text||\'|\'||coalesce(n.nspname||\'.\'||co.collname,\'\')||\'|\'||coalesce(pg_get_expr(d.adbin,d.adrelid),\'\')\n FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid LEFT JOIN pg_attrdef d ON d.adrelid=r.oid AND d.adnum=a.attnum LEFT JOIN pg_collation co ON co.oid=a.attcollation LEFT JOIN pg_namespace n ON n.oid=co.collnamespace WHERE a.attnum>0 AND NOT a.attisdropped\n UNION ALL SELECT \'constraint|\'||r.relname||\'|\'||k.conname||\'|\'||k.convalidated||\'|\'||k.condeferrable||\'|\'||k.condeferred||\'|\'||k.connoinherit||\'|\'||pg_get_constraintdef(k.oid,false) FROM rel r JOIN pg_constraint k ON k.conrelid=r.oid\n UNION ALL SELECT \'index|\'||r.relname||\'|\'||i.indisvalid||\'|\'||i.indisready||\'|\'||i.indislive||\'|\'||i.indisunique||\'|\'||i.indisprimary||\'|\'||i.indisexclusion||\'|\'||pg_get_indexdef(i.indexrelid) FROM rel r JOIN idx i ON i.indrelid=r.oid\n UNION ALL SELECT \'sequence|\'||s.relname||\'|\'||format_type(q.seqtypid,NULL)||\'|\'||q.seqstart||\'|\'||q.seqincrement||\'|\'||q.seqmax||\'|\'||q.seqmin||\'|\'||q.seqcache||\'|\'||q.seqcycle||\'|\'||r.relname||\'|\'||a.attname||\'|\'||d.deptype::text\n FROM seq s JOIN pg_sequence q ON q.seqrelid=s.oid JOIN pg_depend d ON d.classid=\'pg_class\'::regclass AND d.objid=s.oid AND d.refclassid=\'pg_class\'::regclass AND d.deptype=\'i\' JOIN rel r ON r.oid=d.refobjid JOIN pg_attribute a ON a.attrelid=r.oid AND a.attnum=d.refobjsubid\n UNION ALL SELECT \'function|\'||p.proname||\'|\'||pg_get_functiondef(p.oid) FROM fn p\n UNION ALL SELECT \'trigger|\'||r.relname||\'|\'||t.tgenabled::text||\'|\'||pg_get_triggerdef(t.oid,false) FROM trg t JOIN rel r ON r.oid=t.tgrelid\n )\nSELECT CASE WHEN (SELECT ok FROM exact) AND (SELECT count(*) FROM entries WHERE left(line,9)=\'sequence|\')=4\n THEN encode(sha256(convert_to(string_agg(line,chr(10) ORDER BY line COLLATE "C"),\'UTF8\')),\'hex\') ELSE NULL END FROM entries;\nCOMMIT;\n'
M012_ACL="-- Exact Messenger11 complete ordinary catalogue including M011; M010 independently pinned.\nBEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\nWITH rel AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=ANY(ARRAY['messenger_schema_migrations','messenger_platform_config','messenger_webhook_inbox','messenger_webhook_nonces','messenger_identity_projection','messenger_session_revocations','messenger_channels','messenger_channel_members','messenger_direct_pairs','messenger_navigation_preferences','messenger_categories','messenger_category_items','messenger_direct_preferences','messenger_channel_streams','messenger_messages','messenger_channel_event_log','messenger_stream_acknowledgements','messenger_receipt_checkpoints','messenger_receipt_ranges','messenger_message_reactions','messenger_message_refs','messenger_message_hides','messenger_channel_pins','messenger_message_action_audit','messenger_context_revisions','messenger_voice_moderation','messenger_voice_moderation_audit','messenger_voice_social_preferences','messenger_voice_ring_requests','messenger_message_attachments','messenger_channel_personal_preferences','messenger_channel_info_metadata','messenger_quiet_prospective_attempts','messenger_quiet_prospective_epochs','messenger_quiet_prospective_fence_events','messenger_quiet_prospective_policy_fences'])),\n seq AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=ANY(ARRAY['messenger_channel_members_id_seq','messenger_receipt_ranges_id_seq','messenger_message_action_audit_id_seq','messenger_voice_moderation_audit_id_seq'])),\n fn AS (SELECT p.* FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND p.proname=ANY(ARRAY['messenger_channel_membership_wake','messenger_channel_archive_wake','messenger_invalidate_member_context','messenger_invalidate_channel_context','messenger_delete_message_attachments'])),\n idx AS (SELECT i.* FROM pg_index i JOIN rel r ON r.oid=i.indrelid),\n trg AS (SELECT t.* FROM pg_trigger t JOIN rel r ON r.oid=t.tgrelid WHERE NOT t.tgisinternal),\n exact AS (SELECT\n (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations)=ARRAY(SELECT generate_series(1,12))\n AND (SELECT count(*) FROM rel)=36 AND (SELECT count(*) FROM seq)=4 AND (SELECT count(*) FROM fn)=5\n AND (SELECT count(*) FROM trg)=7 AND NOT EXISTS(SELECT 1 FROM trg WHERE NOT tgname=ANY(ARRAY['messenger_channel_membership_wake','messenger_channel_archive_wake','messenger_invalidate_member_context','messenger_invalidate_hide_context','messenger_invalidate_archive_context','messenger_invalidate_delete_context','messenger_delete_message_attachments']))\n AND NOT EXISTS(SELECT 1 FROM rel WHERE relkind<>'r' OR relpersistence<>'p' OR relrowsecurity OR relforcerowsecurity OR relispartition)\n AND NOT EXISTS(SELECT 1 FROM seq WHERE relkind<>'S' OR relpersistence<>'p')\n AND NOT EXISTS(SELECT 1 FROM fn WHERE prokind<>'f' OR pronargs<>0 OR prorettype<>'trigger'::regtype OR prosecdef)\n AND NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'\n AND c.oid NOT IN(SELECT oid FROM rel) AND c.oid NOT IN(SELECT oid FROM seq) AND c.oid NOT IN(SELECT indexrelid FROM idx) AND NOT(c.relkind='r' AND c.relname IN ('messenger_channel_mention_review_dispatch','messenger_channel_mention_review_intent','messenger_channel_mention_review_rate','messenger_draft_quiet_fence_context','messenger_draft_quiet_fence_expected','messenger_draft_quiet_fence_inbox','messenger_draft_quiet_fence_nonces','messenger_draft_quiet_fence_recipient','messenger_draft_quiet_receiver_leases','messenger_draft_quiet_writer_claims')) AND NOT(c.relkind='i' AND EXISTS(SELECT 1 FROM pg_index i JOIN pg_class x ON x.oid=i.indrelid JOIN pg_namespace n2 ON n2.oid=x.relnamespace WHERE i.indexrelid=c.oid AND n2.nspname='public' AND x.relname IN ('messenger_channel_mention_review_dispatch','messenger_channel_mention_review_intent','messenger_channel_mention_review_rate','messenger_draft_quiet_fence_context','messenger_draft_quiet_fence_expected','messenger_draft_quiet_fence_inbox','messenger_draft_quiet_fence_nonces','messenger_draft_quiet_fence_recipient','messenger_draft_quiet_receiver_leases','messenger_draft_quiet_writer_claims'))))\n AND NOT EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND p.oid NOT IN(SELECT oid FROM fn))\n AS ok),\n owner AS (SELECT oid FROM pg_roles WHERE rolname=current_user AND rolname='phara_messenger' AND NOT rolsuper AND NOT rolcreaterole AND NOT rolcreatedb AND NOT rolreplication AND NOT rolbypassrls),\n db AS (SELECT * FROM pg_database WHERE datname=current_database() AND datname='messenger'),\n pub AS (SELECT * FROM pg_namespace WHERE nspname='public')\nSELECT (SELECT ok FROM exact) AND current_user=session_user AND (SELECT count(*) FROM owner)=1\n AND (SELECT count(*) FROM db)=1 AND (SELECT count(*) FROM pub)=1\n AND EXISTS(SELECT 1 FROM db JOIN pg_roles u ON u.oid=datdba WHERE u.rolname='phara_messenger_bootstrap')\n AND NOT EXISTS(SELECT 1 FROM db CROSS JOIN LATERAL aclexplode(coalesce(datacl,acldefault('d',datdba))) a WHERE a.grantee=0)\n AND NOT EXISTS(SELECT 1 FROM pub CROSS JOIN LATERAL aclexplode(coalesce(nspacl,acldefault('n',nspowner))) a WHERE a.grantee=0 AND a.privilege_type='CREATE')\n AND has_database_privilege(current_user,current_database(),'CONNECT') AND has_schema_privilege(current_user,'public','USAGE,CREATE')\n AND NOT EXISTS(SELECT 1 FROM rel r,owner o WHERE r.relowner<>o.oid\n  OR EXISTS(SELECT 1 FROM aclexplode(coalesce(r.relacl,acldefault('r',r.relowner))) a WHERE a.grantee<>o.oid OR a.grantor<>o.oid)\n  OR EXISTS(SELECT 1 FROM pg_attribute c CROSS JOIN LATERAL aclexplode(c.attacl) a WHERE c.attrelid=r.oid AND c.attnum>0 AND NOT c.attisdropped AND (a.grantee<>o.oid OR a.grantor<>o.oid))\n  OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid AND (pg_has_role(u.oid,o.oid,'MEMBER') OR has_table_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER') OR has_any_column_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,REFERENCES'))))\n AND NOT EXISTS(SELECT 1 FROM seq s,owner o WHERE s.relowner<>o.oid\n  OR EXISTS(SELECT 1 FROM aclexplode(coalesce(s.relacl,acldefault('s',s.relowner))) a WHERE a.grantee<>o.oid OR a.grantor<>o.oid)\n  OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid AND has_sequence_privilege(u.oid,s.oid,'USAGE,SELECT,UPDATE')))\n AND NOT EXISTS(SELECT 1 FROM fn p,owner o WHERE p.proowner<>o.oid\n  OR NOT EXISTS(SELECT 1 FROM aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a WHERE a.grantee=0 AND a.grantor=o.oid AND a.privilege_type='EXECUTE' AND NOT a.is_grantable)\n  OR EXISTS(SELECT 1 FROM aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a WHERE a.grantor<>o.oid OR NOT(a.grantee=o.oid OR (a.grantee=0 AND a.privilege_type='EXECUTE' AND NOT a.is_grantable))))\n AND NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a,owner o WHERE d.defaclrole=o.oid AND d.defaclobjtype IN('r','S') AND d.defaclnamespace IN(0,(SELECT oid FROM pub)) AND (a.grantee<>o.oid OR a.grantor<>o.oid));\nCOMMIT;\n"
M010_CATALOG12='BEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\nWITH names(name,persistence) AS (VALUES (\'messenger_channel_mention_review_dispatch\',\'p\'),(\'messenger_channel_mention_review_intent\',\'p\'),(\'messenger_channel_mention_review_rate\',\'p\'),(\'messenger_draft_quiet_fence_context\',\'p\'),(\'messenger_draft_quiet_fence_expected\',\'p\'),(\'messenger_draft_quiet_fence_inbox\',\'p\'),(\'messenger_draft_quiet_fence_nonces\',\'p\'),(\'messenger_draft_quiet_fence_recipient\',\'p\'),(\'messenger_draft_quiet_receiver_leases\',\'p\'),(\'messenger_draft_quiet_writer_claims\',\'p\')),\n rel AS (SELECT c.*,e.persistence FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace JOIN names e ON e.name=c.relname WHERE n.nspname=\'public\'),\n idx AS (SELECT i.* FROM pg_index i JOIN rel r ON r.oid=i.indrelid),\n entries AS (\n SELECT jsonb_build_array(\'table\',relname,relkind,relpersistence,relrowsecurity,relforcerowsecurity,relispartition)::text line FROM rel\n UNION ALL SELECT jsonb_build_array(\'column\',r.relname,a.attnum,a.attname,format_type(a.atttypid,a.atttypmod),a.attnotnull,a.attidentity,a.attgenerated,coalesce(a.attcollation::regcollation::text,\'\'),coalesce(pg_get_expr(d.adbin,d.adrelid),\'\'))::text FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum WHERE a.attnum>0 AND NOT a.attisdropped\n UNION ALL SELECT jsonb_build_array(\'constraint\',r.relname,k.conname,k.convalidated,k.condeferrable,k.condeferred,k.connoinherit,pg_get_constraintdef(k.oid,false))::text FROM rel r JOIN pg_constraint k ON k.conrelid=r.oid\n UNION ALL SELECT jsonb_build_array(\'index\',r.relname,i.indisvalid,i.indisready,i.indislive,i.indisunique,i.indisprimary,i.indisexclusion,pg_get_indexdef(i.indexrelid))::text FROM rel r JOIN idx i ON i.indrelid=r.oid),\n exact AS (SELECT current_database()=\'messenger\' AND current_user=\'phara_messenger\' AND current_user=session_user\n AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND oid<>10 AND rolcanlogin AND NOT(rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls))\n AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member=current_user::regrole OR roleid=current_user::regrole)\n AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=\'phara_messenger_bootstrap\' AND rolcanlogin AND rolsuper AND rolname<>current_user)\n AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba=\'phara_messenger_bootstrap\'::regrole)\n AND (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations)=ARRAY(SELECT generate_series(1,12))\n AND EXISTS(SELECT 1 FROM public.messenger_platform_config WHERE singleton AND server_scope<>\'00000000-0000-0000-0000-000000000000\'::uuid)\n AND (SELECT count(*) FROM rel)=10\n AND NOT EXISTS(SELECT 1 FROM rel WHERE relkind<>\'r\' OR relpersistence::text<>persistence OR relowner<>current_user::regrole OR relrowsecurity OR relforcerowsecurity OR relispartition)\n AND NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=\'public\' AND (starts_with(c.relname,\'messenger_draft_quiet_\') OR starts_with(c.relname,\'messenger_channel_mention_review_\')) AND c.oid NOT IN(SELECT oid FROM rel) AND c.oid NOT IN(SELECT indexrelid FROM idx))\n AND NOT EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname=\'public\' AND (starts_with(p.proname,\'messenger_draft_quiet_\') OR starts_with(p.proname,\'messenger_channel_mention_review_\')))\n AND NOT EXISTS(SELECT 1 FROM pg_trigger t JOIN rel r ON r.oid=t.tgrelid WHERE NOT t.tgisinternal OR t.tgenabled<>\'O\')\n AND NOT EXISTS(SELECT 1 FROM pg_policy p JOIN rel r ON r.oid=p.polrelid)\n AND NOT EXISTS(SELECT 1 FROM pg_rewrite w JOIN rel r ON r.oid=w.ev_class)\n AND NOT EXISTS(SELECT 1 FROM pg_constraint k JOIN rel r ON r.oid=k.conrelid WHERE NOT k.convalidated)\n AND NOT EXISTS(SELECT 1 FROM idx WHERE NOT indisvalid OR NOT indisready OR NOT indislive)\n AND NOT EXISTS(SELECT 1 FROM rel r WHERE NOT EXISTS(SELECT 1 FROM pg_constraint k WHERE k.conrelid=r.oid AND k.contype=\'p\'))\n AND NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a WHERE d.defaclrole=current_user::regrole AND d.defaclobjtype=\'r\' AND d.defaclnamespace IN(0,(SELECT oid FROM pg_namespace WHERE nspname=\'public\')) AND (a.grantee<>d.defaclrole OR a.grantor<>d.defaclrole))\n AND NOT EXISTS(SELECT 1 FROM rel r CROSS JOIN LATERAL aclexplode(COALESCE(r.relacl,acldefault(\'r\',r.relowner))) a WHERE a.grantee<>r.relowner OR a.grantor<>r.relowner)\n AND NOT EXISTS(SELECT 1 FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid WHERE a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL)\n AND NOT EXISTS(SELECT 1 FROM rel r CROSS JOIN pg_roles candidate WHERE candidate.rolcanlogin AND NOT candidate.rolsuper AND candidate.oid<>r.relowner AND (pg_has_role(candidate.oid,r.relowner,\'MEMBER\') OR has_table_privilege(candidate.oid,r.oid,\'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER\') OR has_any_column_privilege(candidate.oid,r.oid,\'SELECT,INSERT,UPDATE,REFERENCES\'))) AS ok)\n SELECT CASE WHEN (SELECT ok FROM exact) THEN encode(sha256(convert_to(string_agg(line,chr(10) ORDER BY line COLLATE "C"),\'UTF8\')),\'hex\') ELSE \'refused\' END FROM entries;\nCOMMIT;\n'
M012_RETIRE=M010_RETIRE11.replace('generate_series(1,11)','generate_series(1,12)')+'''
UPDATE public.messenger_quiet_prospective_epochs SET retired_at=GREATEST(clock_timestamp(),COALESCE(committed_at,prepared_at)) WHERE retired_at IS NULL;
UPDATE public.messenger_quiet_prospective_policy_fences SET phase='unknown' WHERE phase='current';
UPDATE public.messenger_quiet_prospective_attempts SET unconfirmed_at=GREATEST(clock_timestamp(),admitted_at) WHERE acknowledged_at IS NULL AND unconfirmed_at IS NULL;
DO $$ BEGIN IF EXISTS(SELECT 1 FROM public.messenger_quiet_prospective_epochs WHERE retired_at IS NULL) OR EXISTS(SELECT 1 FROM public.messenger_quiet_prospective_policy_fences WHERE phase<>'unknown') OR EXISTS(SELECT 1 FROM public.messenger_quiet_prospective_attempts WHERE acknowledged_at IS NULL AND unconfirmed_at IS NULL) THEN RAISE EXCEPTION 'restored prospective delivery admission survived'; END IF; END $$;
'''
M012_EXPLICIT_ACL="""SELECT count(*)=4 AND bool_and(c.relowner=current_user::regrole AND c.relacl IS NOT NULL AND c.relacl=acldefault('r',c.relowner)) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname IN ('messenger_quiet_prospective_attempts','messenger_quiet_prospective_epochs','messenger_quiet_prospective_fence_events','messenger_quiet_prospective_policy_fences');"""
def verify_m012_catalog(scope,snapshot=None):
    require(storage_backend()=='local' and UUID.fullmatch(scope) and scope!='00000000-0000-0000-0000-000000000000','M012 scope/backend mismatch')
    require(m010_query("SELECT EXISTS(SELECT 1 FROM public.messenger_platform_config WHERE singleton AND server_scope='"+scope+"'::uuid);",snapshot)=='t','M012 current scope mismatch')
    require(m010_query(M012_CATALOG,snapshot)==M012_PIN and m010_query(M012_ACL,snapshot)=='t' and m010_query(M010_CATALOG12,snapshot)==M010_PIN,'M012 exact catalogue/ACL or M010 preservation mismatch')
def verify_m012_dump_inventory(path):
    verify_m011_dump_inventory(path)
    raw=subprocess.check_output(['pg_restore','--list',str(path)],text=True,encoding='utf-8',stderr=subprocess.DEVNULL)
    tables=re.findall(r'^\d+; \d+ \d+ TABLE public ([a-z0-9_]+) [^\r\n]+$',raw,re.M)
    data=re.findall(r'^\d+; \d+ \d+ TABLE DATA public ([a-z0-9_]+) [^\r\n]+$',raw,re.M)
    require(all(tables.count(t)==1 and data.count(t)==1 for t in M012_DURABLE),'M012 durable archive inventory mismatch')
def verify_m012_explicit_acl(snapshot=None):
    verify_m011_explicit_acl(snapshot)
    require(m010_query(M012_EXPLICIT_ACL,snapshot)=='t','M012 exact explicit owner ACL mismatch')
def restore_m012(scope):
    verify_m012_catalog(scope)
    sql=M012_RETIRE+M011_RESTORE_ACL+"\nREVOKE ALL ON "+','.join('public.'+t for t in M012_DURABLE)+" FROM PUBLIC;\n"
    subprocess.run(common.PSQL+['--dbname=messenger','--single-transaction','--file=-'],input=sql.encode('utf-8'),check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
    verify_m012_catalog(scope);verify_m012_explicit_acl()

M013_CATALOG="-- Exact Messenger13 ordinary catalogue: all M012 relations + one membership-scoped discussion table.\nBEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\nWITH rel AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=ANY(ARRAY['messenger_schema_migrations','messenger_platform_config','messenger_webhook_inbox','messenger_webhook_nonces','messenger_identity_projection','messenger_session_revocations','messenger_channels','messenger_channel_members','messenger_direct_pairs','messenger_navigation_preferences','messenger_categories','messenger_category_items','messenger_direct_preferences','messenger_channel_streams','messenger_messages','messenger_channel_event_log','messenger_stream_acknowledgements','messenger_receipt_checkpoints','messenger_receipt_ranges','messenger_message_reactions','messenger_message_refs','messenger_message_hides','messenger_channel_pins','messenger_message_action_audit','messenger_context_revisions','messenger_voice_moderation','messenger_voice_moderation_audit','messenger_voice_social_preferences','messenger_voice_ring_requests','messenger_message_attachments','messenger_channel_personal_preferences','messenger_channel_info_metadata','messenger_quiet_prospective_attempts','messenger_quiet_prospective_epochs','messenger_quiet_prospective_fence_events','messenger_quiet_prospective_policy_fences','messenger_discussion_follows'])),\n seq AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=ANY(ARRAY['messenger_channel_members_id_seq','messenger_receipt_ranges_id_seq','messenger_message_action_audit_id_seq','messenger_voice_moderation_audit_id_seq'])),\n fn AS (SELECT p.* FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND p.proname=ANY(ARRAY['messenger_channel_membership_wake','messenger_channel_archive_wake','messenger_invalidate_member_context','messenger_invalidate_channel_context','messenger_delete_message_attachments'])),\n idx AS (SELECT i.* FROM pg_index i JOIN rel r ON r.oid=i.indrelid),\n trg AS (SELECT t.* FROM pg_trigger t JOIN rel r ON r.oid=t.tgrelid WHERE NOT t.tgisinternal),\n exact AS (SELECT\n (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations)=ARRAY(SELECT generate_series(1,13))\n AND (SELECT count(*) FROM rel)=37 AND (SELECT count(*) FROM seq)=4 AND (SELECT count(*) FROM fn)=5\n AND (SELECT count(*) FROM trg)=7 AND NOT EXISTS(SELECT 1 FROM trg WHERE NOT tgname=ANY(ARRAY['messenger_channel_membership_wake','messenger_channel_archive_wake','messenger_invalidate_member_context','messenger_invalidate_hide_context','messenger_invalidate_archive_context','messenger_invalidate_delete_context','messenger_delete_message_attachments']))\n AND NOT EXISTS(SELECT 1 FROM rel WHERE relkind<>'r' OR relpersistence<>'p' OR relrowsecurity OR relforcerowsecurity OR relispartition)\n AND NOT EXISTS(SELECT 1 FROM seq WHERE relkind<>'S' OR relpersistence<>'p')\n AND NOT EXISTS(SELECT 1 FROM fn WHERE prokind<>'f' OR pronargs<>0 OR prorettype<>'trigger'::regtype OR prosecdef)\n AND NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'\n AND c.oid NOT IN(SELECT oid FROM rel) AND c.oid NOT IN(SELECT oid FROM seq) AND c.oid NOT IN(SELECT indexrelid FROM idx) AND NOT(c.relkind='r' AND c.relname IN ('messenger_channel_mention_review_dispatch','messenger_channel_mention_review_intent','messenger_channel_mention_review_rate','messenger_draft_quiet_fence_context','messenger_draft_quiet_fence_expected','messenger_draft_quiet_fence_inbox','messenger_draft_quiet_fence_nonces','messenger_draft_quiet_fence_recipient','messenger_draft_quiet_receiver_leases','messenger_draft_quiet_writer_claims')) AND NOT(c.relkind='i' AND EXISTS(SELECT 1 FROM pg_index i JOIN pg_class x ON x.oid=i.indrelid JOIN pg_namespace n2 ON n2.oid=x.relnamespace WHERE i.indexrelid=c.oid AND n2.nspname='public' AND x.relname IN ('messenger_channel_mention_review_dispatch','messenger_channel_mention_review_intent','messenger_channel_mention_review_rate','messenger_draft_quiet_fence_context','messenger_draft_quiet_fence_expected','messenger_draft_quiet_fence_inbox','messenger_draft_quiet_fence_nonces','messenger_draft_quiet_fence_recipient','messenger_draft_quiet_receiver_leases','messenger_draft_quiet_writer_claims'))))\n AND NOT EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND p.oid NOT IN(SELECT oid FROM fn))\n AS ok),\n entries AS (\n SELECT 'table|'||relname||'|'||relkind::text||'|'||relpersistence::text||'|'||relrowsecurity||'|'||relforcerowsecurity AS line FROM rel\n UNION ALL SELECT 'column|'||r.relname||'|'||a.attnum||'|'||a.attname||'|'||format_type(a.atttypid,a.atttypmod)||'|'||a.attnotnull||'|'||a.attidentity::text||'|'||a.attgenerated::text||'|'||coalesce(n.nspname||'.'||co.collname,'')||'|'||coalesce(pg_get_expr(d.adbin,d.adrelid),'')\n FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid LEFT JOIN pg_attrdef d ON d.adrelid=r.oid AND d.adnum=a.attnum LEFT JOIN pg_collation co ON co.oid=a.attcollation LEFT JOIN pg_namespace n ON n.oid=co.collnamespace WHERE a.attnum>0 AND NOT a.attisdropped\n UNION ALL SELECT 'constraint|'||r.relname||'|'||k.conname||'|'||k.convalidated||'|'||k.condeferrable||'|'||k.condeferred||'|'||k.connoinherit||'|'||pg_get_constraintdef(k.oid,false) FROM rel r JOIN pg_constraint k ON k.conrelid=r.oid\n UNION ALL SELECT 'index|'||r.relname||'|'||i.indisvalid||'|'||i.indisready||'|'||i.indislive||'|'||i.indisunique||'|'||i.indisprimary||'|'||i.indisexclusion||'|'||pg_get_indexdef(i.indexrelid) FROM rel r JOIN idx i ON i.indrelid=r.oid\n UNION ALL SELECT 'sequence|'||s.relname||'|'||format_type(q.seqtypid,NULL)||'|'||q.seqstart||'|'||q.seqincrement||'|'||q.seqmax||'|'||q.seqmin||'|'||q.seqcache||'|'||q.seqcycle||'|'||r.relname||'|'||a.attname||'|'||d.deptype::text\n FROM seq s JOIN pg_sequence q ON q.seqrelid=s.oid JOIN pg_depend d ON d.classid='pg_class'::regclass AND d.objid=s.oid AND d.refclassid='pg_class'::regclass AND d.deptype='i' JOIN rel r ON r.oid=d.refobjid JOIN pg_attribute a ON a.attrelid=r.oid AND a.attnum=d.refobjsubid\n UNION ALL SELECT 'function|'||p.proname||'|'||pg_get_functiondef(p.oid) FROM fn p\n UNION ALL SELECT 'trigger|'||r.relname||'|'||t.tgenabled::text||'|'||pg_get_triggerdef(t.oid,false) FROM trg t JOIN rel r ON r.oid=t.tgrelid\n )\nSELECT CASE WHEN (SELECT ok FROM exact) AND (SELECT count(*) FROM entries WHERE left(line,9)='sequence|')=4\n THEN encode(sha256(convert_to(string_agg(line,chr(10) ORDER BY line COLLATE \"C\") FILTER (WHERE split_part(line,'|',2)<>'messenger_discussion_follows'),'UTF8')),'hex') ELSE NULL END AS predecessor,\n CASE WHEN (SELECT ok FROM exact) AND (SELECT count(*) FROM entries WHERE left(line,9)='sequence|')=4\n THEN encode(sha256(convert_to(string_agg(line,chr(10) ORDER BY line COLLATE \"C\"),'UTF8')),'hex') ELSE NULL END AS successor FROM entries;\nCOMMIT;\n"
M013_ACL="-- Exact Messenger13 ordinary catalogue: all M012 relations + one membership-scoped discussion table.\nBEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\nWITH rel AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=ANY(ARRAY['messenger_schema_migrations','messenger_platform_config','messenger_webhook_inbox','messenger_webhook_nonces','messenger_identity_projection','messenger_session_revocations','messenger_channels','messenger_channel_members','messenger_direct_pairs','messenger_navigation_preferences','messenger_categories','messenger_category_items','messenger_direct_preferences','messenger_channel_streams','messenger_messages','messenger_channel_event_log','messenger_stream_acknowledgements','messenger_receipt_checkpoints','messenger_receipt_ranges','messenger_message_reactions','messenger_message_refs','messenger_message_hides','messenger_channel_pins','messenger_message_action_audit','messenger_context_revisions','messenger_voice_moderation','messenger_voice_moderation_audit','messenger_voice_social_preferences','messenger_voice_ring_requests','messenger_message_attachments','messenger_channel_personal_preferences','messenger_channel_info_metadata','messenger_quiet_prospective_attempts','messenger_quiet_prospective_epochs','messenger_quiet_prospective_fence_events','messenger_quiet_prospective_policy_fences','messenger_discussion_follows'])),\n seq AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=ANY(ARRAY['messenger_channel_members_id_seq','messenger_receipt_ranges_id_seq','messenger_message_action_audit_id_seq','messenger_voice_moderation_audit_id_seq'])),\n fn AS (SELECT p.* FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND p.proname=ANY(ARRAY['messenger_channel_membership_wake','messenger_channel_archive_wake','messenger_invalidate_member_context','messenger_invalidate_channel_context','messenger_delete_message_attachments'])),\n idx AS (SELECT i.* FROM pg_index i JOIN rel r ON r.oid=i.indrelid),\n trg AS (SELECT t.* FROM pg_trigger t JOIN rel r ON r.oid=t.tgrelid WHERE NOT t.tgisinternal),\n exact AS (SELECT\n (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations)=ARRAY(SELECT generate_series(1,13))\n AND (SELECT count(*) FROM rel)=37 AND (SELECT count(*) FROM seq)=4 AND (SELECT count(*) FROM fn)=5\n AND (SELECT count(*) FROM trg)=7 AND NOT EXISTS(SELECT 1 FROM trg WHERE NOT tgname=ANY(ARRAY['messenger_channel_membership_wake','messenger_channel_archive_wake','messenger_invalidate_member_context','messenger_invalidate_hide_context','messenger_invalidate_archive_context','messenger_invalidate_delete_context','messenger_delete_message_attachments']))\n AND NOT EXISTS(SELECT 1 FROM rel WHERE relkind<>'r' OR relpersistence<>'p' OR relrowsecurity OR relforcerowsecurity OR relispartition)\n AND NOT EXISTS(SELECT 1 FROM seq WHERE relkind<>'S' OR relpersistence<>'p')\n AND NOT EXISTS(SELECT 1 FROM fn WHERE prokind<>'f' OR pronargs<>0 OR prorettype<>'trigger'::regtype OR prosecdef)\n AND NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'\n AND c.oid NOT IN(SELECT oid FROM rel) AND c.oid NOT IN(SELECT oid FROM seq) AND c.oid NOT IN(SELECT indexrelid FROM idx) AND NOT(c.relkind='r' AND c.relname IN ('messenger_channel_mention_review_dispatch','messenger_channel_mention_review_intent','messenger_channel_mention_review_rate','messenger_draft_quiet_fence_context','messenger_draft_quiet_fence_expected','messenger_draft_quiet_fence_inbox','messenger_draft_quiet_fence_nonces','messenger_draft_quiet_fence_recipient','messenger_draft_quiet_receiver_leases','messenger_draft_quiet_writer_claims')) AND NOT(c.relkind='i' AND EXISTS(SELECT 1 FROM pg_index i JOIN pg_class x ON x.oid=i.indrelid JOIN pg_namespace n2 ON n2.oid=x.relnamespace WHERE i.indexrelid=c.oid AND n2.nspname='public' AND x.relname IN ('messenger_channel_mention_review_dispatch','messenger_channel_mention_review_intent','messenger_channel_mention_review_rate','messenger_draft_quiet_fence_context','messenger_draft_quiet_fence_expected','messenger_draft_quiet_fence_inbox','messenger_draft_quiet_fence_nonces','messenger_draft_quiet_fence_recipient','messenger_draft_quiet_receiver_leases','messenger_draft_quiet_writer_claims'))))\n AND NOT EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND p.oid NOT IN(SELECT oid FROM fn))\n AS ok),\n owner AS (SELECT oid FROM pg_roles WHERE rolname=current_user AND rolname='phara_messenger' AND NOT rolsuper AND NOT rolcreaterole AND NOT rolcreatedb AND NOT rolreplication AND NOT rolbypassrls),\n db AS (SELECT * FROM pg_database WHERE datname=current_database() AND datname='messenger'),\n pub AS (SELECT * FROM pg_namespace WHERE nspname='public')\nSELECT (SELECT ok FROM exact) AND current_user=session_user AND (SELECT count(*) FROM owner)=1\n AND (SELECT count(*) FROM db)=1 AND (SELECT count(*) FROM pub)=1\n AND EXISTS(SELECT 1 FROM db JOIN pg_roles u ON u.oid=datdba WHERE u.rolname='phara_messenger_bootstrap')\n AND NOT EXISTS(SELECT 1 FROM db CROSS JOIN LATERAL aclexplode(coalesce(datacl,acldefault('d',datdba))) a WHERE a.grantee=0)\n AND NOT EXISTS(SELECT 1 FROM pub CROSS JOIN LATERAL aclexplode(coalesce(nspacl,acldefault('n',nspowner))) a WHERE a.grantee=0 AND a.privilege_type='CREATE')\n AND has_database_privilege(current_user,current_database(),'CONNECT') AND has_schema_privilege(current_user,'public','USAGE,CREATE')\n AND NOT EXISTS(SELECT 1 FROM rel r,owner o WHERE r.relowner<>o.oid\n  OR EXISTS(SELECT 1 FROM aclexplode(coalesce(r.relacl,acldefault('r',r.relowner))) a WHERE a.grantee<>o.oid OR a.grantor<>o.oid)\n  OR EXISTS(SELECT 1 FROM pg_attribute c CROSS JOIN LATERAL aclexplode(c.attacl) a WHERE c.attrelid=r.oid AND c.attnum>0 AND NOT c.attisdropped AND (a.grantee<>o.oid OR a.grantor<>o.oid))\n  OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid AND (pg_has_role(u.oid,o.oid,'MEMBER') OR has_table_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER') OR has_any_column_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,REFERENCES'))))\n AND NOT EXISTS(SELECT 1 FROM seq s,owner o WHERE s.relowner<>o.oid\n  OR EXISTS(SELECT 1 FROM aclexplode(coalesce(s.relacl,acldefault('s',s.relowner))) a WHERE a.grantee<>o.oid OR a.grantor<>o.oid)\n  OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid AND has_sequence_privilege(u.oid,s.oid,'USAGE,SELECT,UPDATE')))\n AND NOT EXISTS(SELECT 1 FROM fn p,owner o WHERE p.proowner<>o.oid\n  OR NOT EXISTS(SELECT 1 FROM aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a WHERE a.grantee=0 AND a.grantor=o.oid AND a.privilege_type='EXECUTE' AND NOT a.is_grantable)\n  OR EXISTS(SELECT 1 FROM aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a WHERE a.grantor<>o.oid OR NOT(a.grantee=o.oid OR (a.grantee=0 AND a.privilege_type='EXECUTE' AND NOT a.is_grantable))))\n AND NOT EXISTS(SELECT 1 FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid WHERE r.relname='messenger_discussion_follows' AND a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL)\n AND NOT EXISTS(SELECT 1 FROM pg_policy p JOIN rel r ON r.oid=p.polrelid WHERE r.relname='messenger_discussion_follows')\n AND NOT EXISTS(SELECT 1 FROM pg_rewrite w JOIN rel r ON r.oid=w.ev_class WHERE r.relname='messenger_discussion_follows')\n AND NOT EXISTS(SELECT 1 FROM pg_trigger t JOIN rel r ON r.oid=t.tgrelid WHERE r.relname='messenger_discussion_follows' AND (NOT t.tgisinternal OR t.tgenabled<>'O'))\n AND NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a,owner o WHERE d.defaclrole=o.oid AND d.defaclobjtype IN('r','S') AND d.defaclnamespace IN(0,(SELECT oid FROM pub)) AND (a.grantee<>o.oid OR a.grantor<>o.oid));\nCOMMIT;\n"
# Measured M013 exact catalogue. Source SQL is embedded byte-for-byte, as with
# M011/M012: no mutable runtime files or new dependency in the backup container.
M013_DURABLE=("messenger_discussion_follows",)
M013_PIN="247bf7cf436f70b45f22f029f5a27ae59af1c4e3c0222213aefc6070ada714dd"
M010_CATALOG13=M010_CATALOG12.replace('generate_series(1,12)','generate_series(1,13)')
# The historical retirement SQL is identical, except the admitted ledger.
# No data mutation on discussion follows, memberships, messages, hides or receipts.
M013_RETIRE=M012_RETIRE.replace('generate_series(1,12)','generate_series(1,13)')
M013_EFFECTIVE_ACL_PREDICATE="""(SELECT count(*)=1 AND bool_and(c.relkind='r' AND c.relowner=current_user::regrole AND coalesce(c.relacl,acldefault('r',c.relowner))=acldefault('r',c.relowner) AND NOT EXISTS(SELECT 1 FROM aclexplode(coalesce(c.relacl,acldefault('r',c.relowner))) a WHERE a.grantee<>c.relowner OR a.grantor<>c.relowner) AND NOT EXISTS(SELECT 1 FROM pg_attribute a WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL)) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname='messenger_discussion_follows')"""
M013_EXPLICIT_ACL_PREDICATE=M013_EFFECTIVE_ACL_PREDICATE.replace("coalesce(c.relacl,acldefault('r',c.relowner))=acldefault('r',c.relowner)","c.relacl IS NOT NULL AND c.relacl=acldefault('r',c.relowner)")
M013_EXPLICIT_ACL="SELECT "+M013_EXPLICIT_ACL_PREDICATE+";"
M013_RESTORE_ACL="""LOCK TABLE public.messenger_discussion_follows IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN IF NOT """+M013_EFFECTIVE_ACL_PREDICATE+""" THEN RAISE EXCEPTION 'exact M013 owner ACL precondition refused'; END IF; END $$;
REVOKE ALL ON public.messenger_discussion_follows FROM PUBLIC;
DO $$ BEGIN IF NOT """+M013_EXPLICIT_ACL_PREDICATE+""" THEN RAISE EXCEPTION 'exact M013 explicit owner ACL restoration refused'; END IF; END $$;
"""

def verify_m013_catalog(scope,snapshot=None):
    require(storage_backend()=='local' and UUID.fullmatch(scope) and scope!='00000000-0000-0000-0000-000000000000','M013 scope/backend mismatch')
    require(m010_query("SELECT (SELECT count(*) FROM public.messenger_platform_config)=1 AND EXISTS(SELECT 1 FROM public.messenger_platform_config WHERE singleton AND server_scope='"+scope+"'::uuid);",snapshot)=='t','M013 current scope mismatch')
    require(m010_query(M013_CATALOG,snapshot)==M012_PIN+'|'+M013_PIN and m010_query(M013_ACL,snapshot)=='t' and m010_query(M010_CATALOG13,snapshot)==M010_PIN,'M013 exact catalogue/ACL or M012/M010 preservation mismatch')

def verify_m013_dump_inventory(path):
    verify_m012_dump_inventory(path)
    raw=subprocess.check_output(['pg_restore','--list',str(path)],text=True,encoding='utf-8',stderr=subprocess.DEVNULL)
    require(len(raw)<=4*1024*1024,'M013 archive inventory exceeds bound')
    tables=re.findall(r'^\d+; \d+ \d+ TABLE public ([a-z0-9_]+) [^\r\n]+$',raw,re.M)
    data=re.findall(r'^\d+; \d+ \d+ TABLE DATA public ([a-z0-9_]+) [^\r\n]+$',raw,re.M)
    require(all(tables.count(t)==1 and data.count(t)==1 for t in M013_DURABLE),'M013 durable archive inventory mismatch')

def verify_m013_explicit_acl(snapshot=None):
    verify_m012_explicit_acl(snapshot)
    require(m010_query(M013_EXPLICIT_ACL,snapshot)=='t','M013 exact explicit owner ACL mismatch')

def restore_m013(scope):
    # Effective exact catalogue precedes any repair. Within the same
    # transaction preserve the M012 recovery/retirement behavior and reinstate
    # only the explicit owner-default relation ACL on the new durable table.
    verify_m013_catalog(scope)
    sql=M013_RETIRE+M011_RESTORE_ACL+"\nREVOKE ALL ON "+','.join('public.'+t for t in M012_DURABLE)+" FROM PUBLIC;\n"+M013_RESTORE_ACL
    subprocess.run(common.PSQL+['--dbname=messenger','--single-transaction','--file=-'],input=sql.encode('utf-8'),check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
    verify_m013_catalog(scope);verify_m013_explicit_acl()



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
