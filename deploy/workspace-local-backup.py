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
        verify_voice_m069_capture(snapshot["schema"])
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
    verify_voice_m069_capture(record["schema"])
    print(point)


# pg_dump/pg_restore deliberately omit arbitrary ownership and ACLs. M066's
# exact PUBLIC EXECUTE revocation is a security invariant, not an arbitrary
# source grant. Reapply only known functions for reviewed schemas 66/67/68.
# The explicit restore project connects as phara (its Compose bootstrap role
# may be superuser; a non-superuser database owner is also valid). Never grant
# privileges, change ownership/default ACLs, trust a search_path, or infer
# unknown future schema policy from this invariant.
MAX_REVIEWED_RESTORE_SCHEMA=68
M066_BODY_SHA256='a8746f1caa9dd6212fe24aace2c1669b41aebdd650f1795c181c501028b5fcdd'
RESTORE_ACL_CONTEXT=r"""
SET LOCAL search_path=pg_catalog;
SELECT set_config('phara.restore_acl_expected_schema', :'workspace_schema', true);
DO $acl$
DECLARE
    expected integer := current_setting('phara.restore_acl_expected_schema')::integer;
    owner_oid oid;
BEGIN
    SELECT oid INTO owner_oid FROM pg_roles WHERE rolname='phara';
    IF current_database()<>'phara' OR current_user<>'phara' OR session_user<>'phara'
       OR owner_oid IS NULL OR NOT EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba=owner_oid)
       OR expected NOT BETWEEN 49 AND 68
       OR (SELECT max(version) FROM public.phara_schema_migrations) IS DISTINCT FROM expected THEN
        RAISE EXCEPTION 'workspace restore ACL context mismatch';
    END IF;
END $acl$;
"""
RESTORE_ACL_LEGACY=r"""
DO $acl$
BEGIN
    IF current_setting('phara.restore_acl_expected_schema')::integer NOT BETWEEN 49 AND 65
       OR EXISTS(SELECT 1 FROM pg_proc WHERE proname='phara_account_deactivation_revoke')
       OR EXISTS(SELECT 1 FROM pg_trigger WHERE tgname='phara_account_deactivation_revoke') THEN
        RAISE EXCEPTION 'unexpected M066 object in legacy workspace restore';
    END IF;
END $acl$;
"""
RESTORE_ACL_M066=r"""
DO $acl$
DECLARE
    fn pg_proc%ROWTYPE;
    owner_oid oid;
    account_oid oid;
    activated_attnum smallint;
BEGIN
    IF current_setting('phara.restore_acl_expected_schema')::integer NOT IN (66,67,68)
       OR (SELECT count(*) FROM pg_proc WHERE proname='phara_account_deactivation_revoke')<>1 THEN
        RAISE EXCEPTION 'workspace restore M066 function set mismatch';
    END IF;
    SELECT oid INTO STRICT owner_oid FROM pg_roles WHERE rolname='phara';
    SELECT p.* INTO fn FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace
        WHERE n.nspname='public' AND p.proname='phara_account_deactivation_revoke' AND p.pronargs=0;
    IF NOT FOUND OR fn.proowner<>owner_oid OR fn.prokind<>'f' OR fn.prorettype<>'pg_catalog.trigger'::regtype
       OR fn.proretset OR fn.prosecdef OR fn.proleakproof OR fn.proisstrict OR fn.provolatile<>'v' OR fn.proparallel<>'u'
       OR fn.proconfig IS NOT NULL OR fn.provariadic<>0 OR fn.proallargtypes IS NOT NULL OR fn.proargmodes IS NOT NULL
       OR fn.prolang<>(SELECT oid FROM pg_language WHERE lanname='plpgsql')
       OR encode(sha256(convert_to(fn.prosrc,'UTF8')),'hex')<>':M066_BODY_SHA256:' THEN
        RAISE EXCEPTION 'workspace restore M066 function metadata mismatch';
    END IF;
    SELECT c.oid INTO account_oid FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
        WHERE n.nspname='public' AND c.relname='phara_accounts' AND c.relkind='r' AND c.relowner=owner_oid;
    SELECT attnum INTO activated_attnum FROM pg_attribute WHERE attrelid=account_oid AND attname='activated_at' AND NOT attisdropped;
    IF account_oid IS NULL OR activated_attnum IS NULL
       OR (SELECT count(*) FROM pg_trigger WHERE tgname='phara_account_deactivation_revoke' OR tgfoid=fn.oid)<>1
       OR NOT EXISTS(SELECT 1 FROM pg_trigger WHERE tgname='phara_account_deactivation_revoke' AND tgfoid=fn.oid
          AND tgrelid=account_oid AND tgtype=17 AND tgattr::text=activated_attnum::text AND tgqual IS NOT NULL
          AND tgenabled='O' AND NOT tgisinternal AND tgnargs=0 AND tgconstraint=0 AND NOT tgdeferrable AND NOT tginitdeferred) THEN
        RAISE EXCEPTION 'workspace restore M066 trigger metadata mismatch';
    END IF;
    IF EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a
            WHERE a.grantor<>owner_oid OR a.grantee NOT IN (0,owner_oid) OR a.privilege_type<>'EXECUTE' OR (a.grantee=0 AND a.is_grantable))
       OR NOT EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a
            WHERE a.grantee=owner_oid AND a.privilege_type='EXECUTE') THEN
        RAISE EXCEPTION 'workspace restore M066 unexpected function ACL';
    END IF;
END $acl$;
REVOKE EXECUTE ON FUNCTION public.phara_account_deactivation_revoke() FROM PUBLIC;
DO $acl$
BEGIN
    IF (SELECT count(*) FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
         WHERE p.oid='public.phara_account_deactivation_revoke()'::regprocedure AND a.grantee=p.proowner
           AND a.grantor=p.proowner AND a.privilege_type='EXECUTE')<>1
       OR EXISTS(SELECT 1 FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
         WHERE p.oid='public.phara_account_deactivation_revoke()'::regprocedure AND (a.grantee<>p.proowner OR a.grantor<>p.proowner OR a.privilege_type<>'EXECUTE')) THEN
        RAISE EXCEPTION 'workspace restore M066 ACL postcondition mismatch';
    END IF;
END $acl$;
""".replace(':M066_BODY_SHA256:',M066_BODY_SHA256)


RESTORE_ACL_RANK68=r"""
-- REVIEW ONLY: append after the unchanged M066 guard in a *disposable* schema68 restore.
-- No dynamic untrusted permissions; exact object list. Future versions refused.
DO $rank_acl$
DECLARE
  owner_oid oid := 'phara'::regrole; expected record; fn pg_proc%ROWTYPE; relation pg_class%ROWTYPE; tr pg_trigger%ROWTYPE;
  rank_fn_oids oid[] := ARRAY[]::oid[]; trigger_columns text;
BEGIN
  IF current_setting('phara.restore_acl_expected_schema')::integer <> 68
     OR (SELECT max(version) FROM public.phara_schema_migrations)<>68 THEN
    RAISE EXCEPTION 'rank schema68 ACL context mismatch';
  END IF;
  FOR expected IN SELECT * FROM (VALUES
    ('phara_rank_rail_visible','public.phara_rank_rail_visible(text[])','text[]','sql','i',true,'2c23b6dc6aee5bb7b4abeeb36e86d7bcf62a8f63ea072ab4d4d4ffdf55ed2885'),
    ('phara_rank_rail_revision','public.phara_rank_rail_revision()','trigger','plpgsql','v',false,'a829e17a0d62ad14afafd47778fa41a23396d34f279cdc6db559f43267781096'),
    ('phara_rank_tree_sync','public.phara_rank_tree_sync()','trigger','plpgsql','v',false,'da643052c84d8187d0921658b11fbc50c3df98167d5b91ba1639325180bd5ac0'),
    ('phara_rank_kanban_status','public.phara_rank_kanban_status()','trigger','plpgsql','v',false,'1764a761f1f852c95cd8e75dd844a9ffe3b7e31f394a0271462c3003938ef2c7'),
    ('phara_rank_kanban_sync','public.phara_rank_kanban_sync()','trigger','plpgsql','v',false,'30f09b6ff8c2c5c40d8a1c6880249e3f14fc61819eb23af0ff3bfe9bb9b01b35')
   ) AS e(name,signature,result_type,language,volatility,is_strict,body_hash)
  LOOP
    SELECT p.* INTO fn FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace
      WHERE p.oid=to_regprocedure(expected.signature) AND n.nspname='public';
    IF NOT FOUND OR (SELECT count(*) FROM pg_proc WHERE proname=expected.name)<>1
      OR fn.proowner<>owner_oid OR fn.prokind<>'f' OR fn.prorettype<>to_regtype('pg_catalog.'||expected.result_type)
      OR fn.proretset OR fn.prosecdef OR fn.proleakproof OR fn.proisstrict<>expected.is_strict
      OR fn.provolatile::text<>expected.volatility OR fn.proparallel<>'u'
      OR fn.proconfig IS DISTINCT FROM ARRAY['search_path=pg_catalog, public']::text[]
      OR fn.provariadic<>0 OR fn.proallargtypes IS NOT NULL OR fn.proargmodes IS NOT NULL
      OR fn.prolang<>(SELECT oid FROM pg_language WHERE lanname=expected.language)
      OR encode(sha256(convert_to(fn.prosrc,'UTF8')),'hex')<>expected.body_hash THEN
      RAISE EXCEPTION 'rank schema68 function metadata mismatch';
    END IF;
    IF EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a
       WHERE a.grantor<>owner_oid OR a.grantee NOT IN(0,owner_oid) OR a.privilege_type<>'EXECUTE' OR (a.grantee=0 AND a.is_grantable))
       OR NOT EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a WHERE a.grantee=owner_oid AND a.privilege_type='EXECUTE') THEN
      RAISE EXCEPTION 'rank schema68 unexpected function ACL';
    END IF;
    rank_fn_oids:=array_append(rank_fn_oids,fn.oid);
  END LOOP;
  IF (SELECT count(*) FROM pg_proc WHERE left(proname,11)='phara_rank_')<>5 THEN RAISE EXCEPTION 'rank schema68 function set mismatch'; END IF;
  FOR expected IN SELECT * FROM (VALUES
    ('phara_rank_rail_revision','phara_navigation_preferences','public.phara_rank_rail_revision()',19,''),
    ('phara_rank_tree_folder','phara_folders','public.phara_rank_tree_sync()',21,'parent_id,parent_document_id'),
    ('phara_rank_tree_document','phara_documents','public.phara_rank_tree_sync()',21,'folder_id,parent_document_id'),
    ('phara_rank_kanban_status','phara_task_statuses','public.phara_rank_kanban_status()',5,''),
    ('phara_rank_kanban_task','phara_tasks','public.phara_rank_kanban_sync()',29,'status_id,archived')
   ) AS e(name,table_name,signature,trigger_type,columns)
  LOOP
    SELECT t.* INTO tr FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid JOIN pg_namespace n ON n.oid=c.relnamespace
       WHERE t.tgname=expected.name AND c.relname=expected.table_name AND c.relowner=owner_oid AND n.nspname='public';
    IF NOT FOUND OR (SELECT count(*) FROM pg_trigger WHERE tgname=expected.name)<>1
      OR tr.tgfoid<>to_regprocedure(expected.signature) OR tr.tgtype<>expected.trigger_type OR tr.tgenabled<>'O'
      OR tr.tgisinternal OR tr.tgnargs<>0 OR tr.tgconstraint<>0 OR tr.tgdeferrable OR tr.tginitdeferred OR tr.tgqual IS NOT NULL
      OR tr.tgoldtable IS NOT NULL OR tr.tgnewtable IS NOT NULL THEN RAISE EXCEPTION 'rank schema68 trigger metadata mismatch'; END IF;
    SELECT coalesce(string_agg(a.attname,',' ORDER BY x.ord),'') INTO trigger_columns FROM unnest(string_to_array(tr.tgattr::text,' ')::smallint[]) WITH ORDINALITY AS x(attnum,ord)
      JOIN pg_attribute a ON a.attrelid=tr.tgrelid AND a.attnum=x.attnum AND NOT a.attisdropped;
    IF trigger_columns<>expected.columns THEN RAISE EXCEPTION 'rank schema68 trigger columns mismatch'; END IF;
  END LOOP;
  IF (SELECT count(*) FROM pg_trigger WHERE tgfoid=ANY(rank_fn_oids) OR left(tgname,11)='phara_rank_')<>5 THEN RAISE EXCEPTION 'rank schema68 trigger set mismatch'; END IF;
  FOR expected IN SELECT unnest(ARRAY['phara_tree_rank','phara_kanban_rank','phara_kanban_rank_bucket','phara_navigation_preferences']) AS name LOOP
    SELECT c.* INTO relation FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=expected.name;
    IF NOT FOUND OR relation.relowner<>owner_oid OR relation.relkind<>'r' OR relation.relpersistence<>'p' OR relation.relrowsecurity OR relation.relforcerowsecurity
      OR EXISTS(SELECT 1 FROM aclexplode(coalesce(relation.relacl,acldefault('r',relation.relowner))) a WHERE a.grantee<>owner_oid OR a.grantor<>owner_oid)
      OR EXISTS(SELECT 1 FROM pg_attribute WHERE attrelid=relation.oid AND attnum>0 AND NOT attisdropped AND attacl IS NOT NULL) THEN
      RAISE EXCEPTION 'rank schema68 relation ACL mismatch'; END IF;
  END LOOP;
END $rank_acl$;
REVOKE EXECUTE ON FUNCTION public.phara_rank_rail_visible(text[]) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_rank_rail_revision() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_rank_tree_sync() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_rank_kanban_status() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_rank_kanban_sync() FROM PUBLIC;
DO $rank_acl$
BEGIN
  IF (SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
      WHERE n.nspname='public' AND left(p.proname,11)='phara_rank_' AND a.grantee=p.proowner AND a.grantor=p.proowner AND a.privilege_type='EXECUTE')<>5
      OR EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
      WHERE n.nspname='public' AND left(p.proname,11)='phara_rank_' AND (a.grantee<>p.proowner OR a.grantor<>p.proowner OR a.privilege_type<>'EXECUTE')) THEN
      RAISE EXCEPTION 'rank schema68 ACL postcondition mismatch'; END IF;
END $rank_acl$;
"""

VOICE_M069_RESTORE=r"""
SET LOCAL search_path=pg_catalog;
SELECT set_config('phara.restore_acl_expected_schema', :'workspace_schema', true);
DO $acl$
DECLARE
    expected integer := current_setting('phara.restore_acl_expected_schema')::integer;
    owner_oid oid;
BEGIN
    SELECT oid INTO owner_oid FROM pg_roles WHERE rolname='phara';
    IF current_database()<>'phara' OR current_user<>'phara' OR session_user<>'phara'
       OR owner_oid IS NULL OR NOT EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba=owner_oid)
       OR expected <> 69
       OR (SELECT max(version) FROM public.phara_schema_migrations) IS DISTINCT FROM expected THEN
        RAISE EXCEPTION 'workspace restore ACL context mismatch';
    END IF;
END $acl$;

DO $acl$
DECLARE
    fn pg_proc%ROWTYPE;
    owner_oid oid;
    account_oid oid;
    activated_attnum smallint;
BEGIN
    IF current_setting('phara.restore_acl_expected_schema')::integer <> 69
       OR (SELECT count(*) FROM pg_proc WHERE proname='phara_account_deactivation_revoke')<>1 THEN
        RAISE EXCEPTION 'workspace restore M066 function set mismatch';
    END IF;
    SELECT oid INTO STRICT owner_oid FROM pg_roles WHERE rolname='phara';
    SELECT p.* INTO fn FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace
        WHERE n.nspname='public' AND p.proname='phara_account_deactivation_revoke' AND p.pronargs=0;
    IF NOT FOUND OR fn.proowner<>owner_oid OR fn.prokind<>'f' OR fn.prorettype<>'pg_catalog.trigger'::regtype
       OR fn.proretset OR fn.prosecdef OR fn.proleakproof OR fn.proisstrict OR fn.provolatile<>'v' OR fn.proparallel<>'u'
       OR fn.proconfig IS NOT NULL OR fn.provariadic<>0 OR fn.proallargtypes IS NOT NULL OR fn.proargmodes IS NOT NULL
       OR fn.prolang<>(SELECT oid FROM pg_language WHERE lanname='plpgsql')
       OR encode(sha256(convert_to(fn.prosrc,'UTF8')),'hex')<>'a8746f1caa9dd6212fe24aace2c1669b41aebdd650f1795c181c501028b5fcdd' THEN
        RAISE EXCEPTION 'workspace restore M066 function metadata mismatch';
    END IF;
    SELECT c.oid INTO account_oid FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
        WHERE n.nspname='public' AND c.relname='phara_accounts' AND c.relkind='r' AND c.relowner=owner_oid;
    SELECT attnum INTO activated_attnum FROM pg_attribute WHERE attrelid=account_oid AND attname='activated_at' AND NOT attisdropped;
    IF account_oid IS NULL OR activated_attnum IS NULL
       OR (SELECT count(*) FROM pg_trigger WHERE tgname='phara_account_deactivation_revoke' OR tgfoid=fn.oid)<>1
       OR NOT EXISTS(SELECT 1 FROM pg_trigger WHERE tgname='phara_account_deactivation_revoke' AND tgfoid=fn.oid
          AND tgrelid=account_oid AND tgtype=17 AND tgattr::text=activated_attnum::text AND tgqual IS NOT NULL
          AND tgenabled='O' AND NOT tgisinternal AND tgnargs=0 AND tgconstraint=0 AND NOT tgdeferrable AND NOT tginitdeferred) THEN
        RAISE EXCEPTION 'workspace restore M066 trigger metadata mismatch';
    END IF;
    IF EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a
            WHERE a.grantor<>owner_oid OR a.grantee NOT IN (0,owner_oid) OR a.privilege_type<>'EXECUTE' OR (a.grantee=0 AND a.is_grantable))
       OR NOT EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a
            WHERE a.grantee=owner_oid AND a.privilege_type='EXECUTE') THEN
        RAISE EXCEPTION 'workspace restore M066 unexpected function ACL';
    END IF;
END $acl$;
REVOKE EXECUTE ON FUNCTION public.phara_account_deactivation_revoke() FROM PUBLIC;
DO $acl$
BEGIN
    IF (SELECT count(*) FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
         WHERE p.oid='public.phara_account_deactivation_revoke()'::regprocedure AND a.grantee=p.proowner
           AND a.grantor=p.proowner AND a.privilege_type='EXECUTE')<>1
       OR EXISTS(SELECT 1 FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
         WHERE p.oid='public.phara_account_deactivation_revoke()'::regprocedure AND (a.grantee<>p.proowner OR a.grantor<>p.proowner OR a.privilege_type<>'EXECUTE')) THEN
        RAISE EXCEPTION 'workspace restore M066 ACL postcondition mismatch';
    END IF;
END $acl$;

-- REVIEW ONLY: append after the unchanged M066 guard in a *disposable* schema68 restore.
-- No dynamic untrusted permissions; exact object list. Future versions refused.
DO $rank_acl$
DECLARE
  owner_oid oid := 'phara'::regrole; expected record; fn pg_proc%ROWTYPE; relation pg_class%ROWTYPE; tr pg_trigger%ROWTYPE;
  rank_fn_oids oid[] := ARRAY[]::oid[]; trigger_columns text;
BEGIN
  IF current_setting('phara.restore_acl_expected_schema')::integer <> 69
     OR (SELECT max(version) FROM public.phara_schema_migrations)<>69 THEN
    RAISE EXCEPTION 'rank schema68 ACL context mismatch';
  END IF;
  FOR expected IN SELECT * FROM (VALUES
    ('phara_rank_rail_visible','public.phara_rank_rail_visible(text[])','text[]','sql','i',true,'2c23b6dc6aee5bb7b4abeeb36e86d7bcf62a8f63ea072ab4d4d4ffdf55ed2885'),
    ('phara_rank_rail_revision','public.phara_rank_rail_revision()','trigger','plpgsql','v',false,'a829e17a0d62ad14afafd47778fa41a23396d34f279cdc6db559f43267781096'),
    ('phara_rank_tree_sync','public.phara_rank_tree_sync()','trigger','plpgsql','v',false,'da643052c84d8187d0921658b11fbc50c3df98167d5b91ba1639325180bd5ac0'),
    ('phara_rank_kanban_status','public.phara_rank_kanban_status()','trigger','plpgsql','v',false,'1764a761f1f852c95cd8e75dd844a9ffe3b7e31f394a0271462c3003938ef2c7'),
    ('phara_rank_kanban_sync','public.phara_rank_kanban_sync()','trigger','plpgsql','v',false,'30f09b6ff8c2c5c40d8a1c6880249e3f14fc61819eb23af0ff3bfe9bb9b01b35')
   ) AS e(name,signature,result_type,language,volatility,is_strict,body_hash)
  LOOP
    SELECT p.* INTO fn FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace
      WHERE p.oid=to_regprocedure(expected.signature) AND n.nspname='public';
    IF NOT FOUND OR (SELECT count(*) FROM pg_proc WHERE proname=expected.name)<>1
      OR fn.proowner<>owner_oid OR fn.prokind<>'f' OR fn.prorettype<>to_regtype('pg_catalog.'||expected.result_type)
      OR fn.proretset OR fn.prosecdef OR fn.proleakproof OR fn.proisstrict<>expected.is_strict
      OR fn.provolatile::text<>expected.volatility OR fn.proparallel<>'u'
      OR fn.proconfig IS DISTINCT FROM ARRAY['search_path=pg_catalog, public']::text[]
      OR fn.provariadic<>0 OR fn.proallargtypes IS NOT NULL OR fn.proargmodes IS NOT NULL
      OR fn.prolang<>(SELECT oid FROM pg_language WHERE lanname=expected.language)
      OR encode(sha256(convert_to(fn.prosrc,'UTF8')),'hex')<>expected.body_hash THEN
      RAISE EXCEPTION 'rank schema68 function metadata mismatch';
    END IF;
    IF EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a
       WHERE a.grantor<>owner_oid OR a.grantee NOT IN(0,owner_oid) OR a.privilege_type<>'EXECUTE' OR (a.grantee=0 AND a.is_grantable))
       OR NOT EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a WHERE a.grantee=owner_oid AND a.privilege_type='EXECUTE') THEN
      RAISE EXCEPTION 'rank schema68 unexpected function ACL';
    END IF;
    rank_fn_oids:=array_append(rank_fn_oids,fn.oid);
  END LOOP;
  IF (SELECT count(*) FROM pg_proc WHERE left(proname,11)='phara_rank_')<>5 THEN RAISE EXCEPTION 'rank schema68 function set mismatch'; END IF;
  FOR expected IN SELECT * FROM (VALUES
    ('phara_rank_rail_revision','phara_navigation_preferences','public.phara_rank_rail_revision()',19,''),
    ('phara_rank_tree_folder','phara_folders','public.phara_rank_tree_sync()',21,'parent_id,parent_document_id'),
    ('phara_rank_tree_document','phara_documents','public.phara_rank_tree_sync()',21,'folder_id,parent_document_id'),
    ('phara_rank_kanban_status','phara_task_statuses','public.phara_rank_kanban_status()',5,''),
    ('phara_rank_kanban_task','phara_tasks','public.phara_rank_kanban_sync()',29,'status_id,archived')
   ) AS e(name,table_name,signature,trigger_type,columns)
  LOOP
    SELECT t.* INTO tr FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid JOIN pg_namespace n ON n.oid=c.relnamespace
       WHERE t.tgname=expected.name AND c.relname=expected.table_name AND c.relowner=owner_oid AND n.nspname='public';
    IF NOT FOUND OR (SELECT count(*) FROM pg_trigger WHERE tgname=expected.name)<>1
      OR tr.tgfoid<>to_regprocedure(expected.signature) OR tr.tgtype<>expected.trigger_type OR tr.tgenabled<>'O'
      OR tr.tgisinternal OR tr.tgnargs<>0 OR tr.tgconstraint<>0 OR tr.tgdeferrable OR tr.tginitdeferred OR tr.tgqual IS NOT NULL
      OR tr.tgoldtable IS NOT NULL OR tr.tgnewtable IS NOT NULL THEN RAISE EXCEPTION 'rank schema68 trigger metadata mismatch'; END IF;
    SELECT coalesce(string_agg(a.attname,',' ORDER BY x.ord),'') INTO trigger_columns FROM unnest(string_to_array(tr.tgattr::text,' ')::smallint[]) WITH ORDINALITY AS x(attnum,ord)
      JOIN pg_attribute a ON a.attrelid=tr.tgrelid AND a.attnum=x.attnum AND NOT a.attisdropped;
    IF trigger_columns<>expected.columns THEN RAISE EXCEPTION 'rank schema68 trigger columns mismatch'; END IF;
  END LOOP;
  IF (SELECT count(*) FROM pg_trigger WHERE tgfoid=ANY(rank_fn_oids) OR left(tgname,11)='phara_rank_')<>5 THEN RAISE EXCEPTION 'rank schema68 trigger set mismatch'; END IF;
  FOR expected IN SELECT unnest(ARRAY['phara_tree_rank','phara_kanban_rank','phara_kanban_rank_bucket','phara_navigation_preferences']) AS name LOOP
    SELECT c.* INTO relation FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=expected.name;
    IF NOT FOUND OR relation.relowner<>owner_oid OR relation.relkind<>'r' OR relation.relpersistence<>'p' OR relation.relrowsecurity OR relation.relforcerowsecurity
      OR EXISTS(SELECT 1 FROM aclexplode(coalesce(relation.relacl,acldefault('r',relation.relowner))) a WHERE a.grantee<>owner_oid OR a.grantor<>owner_oid)
      OR EXISTS(SELECT 1 FROM pg_attribute WHERE attrelid=relation.oid AND attnum>0 AND NOT attisdropped AND attacl IS NOT NULL) THEN
      RAISE EXCEPTION 'rank schema68 relation ACL mismatch'; END IF;
  END LOOP;
END $rank_acl$;
REVOKE EXECUTE ON FUNCTION public.phara_rank_rail_visible(text[]) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_rank_rail_revision() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_rank_tree_sync() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_rank_kanban_status() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_rank_kanban_sync() FROM PUBLIC;
DO $rank_acl$
BEGIN
  IF (SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
      WHERE n.nspname='public' AND left(p.proname,11)='phara_rank_' AND a.grantee=p.proowner AND a.grantor=p.proowner AND a.privilege_type='EXECUTE')<>5
      OR EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
      WHERE n.nspname='public' AND left(p.proname,11)='phara_rank_' AND (a.grantee<>p.proowner OR a.grantor<>p.proowner OR a.privilege_type<>'EXECUTE')) THEN
      RAISE EXCEPTION 'rank schema68 ACL postcondition mismatch'; END IF;
END $rank_acl$;

SET LOCAL search_path=public,pg_catalog;
DO $voice_catalog$ DECLARE actual text; BEGIN SELECT z.hash INTO actual FROM (-- Exact local candidate canonical catalog fingerprint. Never reads row contents.
WITH rel AS (
 SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname='public' AND c.relname IN ('phara_draft_voice_canary_owner_actions','phara_draft_voice_supervised_device_diagnostics','phara_draft_voice_runtime_bindings')
), entries AS (
 SELECT 'table|'||relname||'|'||relkind::text||'|'||relpersistence::text||'|'||relrowsecurity||'|'||relforcerowsecurity||'|'||relispartition AS line FROM rel
 UNION ALL SELECT 'column|'||r.relname||'|'||a.attnum||'|'||a.attname||'|'||format_type(a.atttypid,a.atttypmod)||'|'||a.attnotnull||'|'||a.attidentity::text||'|'||a.attgenerated::text||'|'||coalesce(pg_get_expr(d.adbin,d.adrelid),'') FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid LEFT JOIN pg_attrdef d ON d.adrelid=r.oid AND d.adnum=a.attnum WHERE a.attnum>0 AND NOT a.attisdropped
 UNION ALL SELECT 'constraint|'||r.relname||'|'||k.conname||'|'||k.convalidated||'|'||k.condeferrable||'|'||k.condeferred||'|'||pg_get_constraintdef(k.oid,false) FROM rel r JOIN pg_constraint k ON k.conrelid=r.oid
 UNION ALL SELECT 'index|'||r.relname||'|'||i.indisvalid||'|'||i.indisready||'|'||i.indislive||'|'||pg_get_indexdef(i.indexrelid) FROM rel r JOIN pg_index i ON i.indrelid=r.oid
 UNION ALL SELECT 'trigger|'||r.relname||'|'||t.tgname||'|'||t.tgenabled::text||'|'||pg_get_triggerdef(t.oid,false) FROM rel r JOIN pg_trigger t ON t.tgrelid=r.oid WHERE NOT t.tgisinternal
 UNION ALL SELECT 'policy|'||r.relname||'|'||p.polname FROM rel r JOIN pg_policy p ON p.polrelid=r.oid
)
SELECT encode(sha256(convert_to(string_agg(line,chr(10) ORDER BY line COLLATE "C"),'UTF8')),'hex') FROM entries) z(hash); IF actual IS DISTINCT FROM '205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3' THEN RAISE EXCEPTION 'voice69 canonical catalog mismatch'; END IF; END $voice_catalog$;
-- Run only against exact synthetic disposable schema69 owner. No grants.
SET LOCAL search_path=pg_catalog;
DO $voice_acl$
DECLARE r record; owner_oid oid;
BEGIN
 SELECT oid INTO STRICT owner_oid FROM pg_roles WHERE rolname=current_user;
 IF current_database()<>'phara' OR current_user<>'phara' OR session_user<>'phara' OR (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations) IS DISTINCT FROM ARRAY(SELECT generate_series(1,69)) THEN RAISE EXCEPTION 'voice69 context mismatch'; END IF;
 IF (SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind='r' AND c.relname LIKE 'phara_draft_voice_%')<>3 THEN RAISE EXCEPTION 'voice table inventory mismatch'; END IF;
 IF EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a WHERE d.defaclrole=owner_oid AND d.defaclobjtype='r' AND d.defaclnamespace IN(0,(SELECT oid FROM pg_namespace WHERE nspname='public')) AND (a.grantee<>owner_oid OR a.grantor<>owner_oid)) THEN RAISE EXCEPTION 'voice default ACL mismatch'; END IF;
 FOR r IN SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname IN ('phara_draft_voice_canary_owner_actions','phara_draft_voice_supervised_device_diagnostics','phara_draft_voice_runtime_bindings') LOOP
 IF r.relkind<>'r' OR r.relpersistence<>'p' OR r.relowner<>owner_oid OR r.relrowsecurity OR r.relforcerowsecurity OR r.relispartition OR EXISTS(SELECT 1 FROM pg_inherits h WHERE h.inhrelid=r.oid OR h.inhparent=r.oid) OR EXISTS(SELECT 1 FROM aclexplode(coalesce(r.relacl,acldefault('r',r.relowner))) a WHERE a.grantee<>owner_oid OR a.grantor<>owner_oid) OR EXISTS(SELECT 1 FROM pg_attribute a WHERE a.attrelid=r.oid AND a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL) OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>owner_oid AND (pg_has_role(u.oid,owner_oid,'MEMBER') OR has_table_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER') OR has_any_column_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,REFERENCES'))) OR EXISTS(SELECT 1 FROM pg_trigger t WHERE t.tgrelid=r.oid AND (NOT t.tgisinternal OR t.tgenabled<>'O')) THEN RAISE EXCEPTION 'voice owner ACL/table mismatch'; END IF;
 END LOOP;
 IF (SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind='r' AND c.relname IN ('phara_draft_voice_canary_owner_actions','phara_draft_voice_supervised_device_diagnostics','phara_draft_voice_runtime_bindings'))<>3 THEN RAISE EXCEPTION 'voice expected table mismatch'; END IF;
END $voice_acl$;
-- Candidate synthetic restore transaction only; old voice authority is invalid.
-- Existing M065 trigger functions resolve their unqualified owner tables and
-- phara_platform_enqueue with the normal trusted public application schema.
SET LOCAL search_path=pg_catalog,public,pg_temp;
DO $voice_retire$
DECLARE before_active bigint; changed bigint;
BEGIN
 SELECT count(*) INTO before_active FROM public.phara_draft_voice_canary_owner_actions WHERE state IN ('prepared','approved','claimed');
 UPDATE public.phara_draft_voice_canary_owner_actions SET state='revoked' WHERE state IN ('prepared','approved','claimed');
 GET DIAGNOSTICS changed=ROW_COUNT;
 IF changed<>before_active OR EXISTS(SELECT 1 FROM public.phara_draft_voice_canary_owner_actions WHERE state IN ('prepared','approved','claimed')) THEN RAISE EXCEPTION 'voice older active permit retirement mismatch'; END IF;
 -- Deletion uses existing M065 session-revocation trigger. Recovered human
 -- sessions must not authorize old owner actions. Service identities unchanged.
 DELETE FROM public.phara_web_sessions s WHERE NOT EXISTS(SELECT 1 FROM public.phara_service_accounts a WHERE a.account_id=s.account_id);
 IF EXISTS(SELECT 1 FROM public.phara_web_sessions s WHERE NOT EXISTS(SELECT 1 FROM public.phara_service_accounts a WHERE a.account_id=s.account_id)) THEN RAISE EXCEPTION 'recovered human session remained'; END IF;
 -- Retain diagnostic, challenge, binding, nonce and previous terminal rows.
 -- No old runtime resumes merely because its encrypted evidence was restored.
END $voice_retire$;
"""

VOICE_M069_CATALOG_PIN="205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3"
VOICE_M069_CATALOG_QUERY=r"""
-- Exact local candidate canonical catalog fingerprint. Never reads row contents.
WITH rel AS (
 SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname='public' AND c.relname IN ('phara_draft_voice_canary_owner_actions','phara_draft_voice_supervised_device_diagnostics','phara_draft_voice_runtime_bindings')
), entries AS (
 SELECT 'table|'||relname||'|'||relkind::text||'|'||relpersistence::text||'|'||relrowsecurity||'|'||relforcerowsecurity||'|'||relispartition AS line FROM rel
 UNION ALL SELECT 'column|'||r.relname||'|'||a.attnum||'|'||a.attname||'|'||format_type(a.atttypid,a.atttypmod)||'|'||a.attnotnull||'|'||a.attidentity::text||'|'||a.attgenerated::text||'|'||coalesce(pg_get_expr(d.adbin,d.adrelid),'') FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid LEFT JOIN pg_attrdef d ON d.adrelid=r.oid AND d.adnum=a.attnum WHERE a.attnum>0 AND NOT a.attisdropped
 UNION ALL SELECT 'constraint|'||r.relname||'|'||k.conname||'|'||k.convalidated||'|'||k.condeferrable||'|'||k.condeferred||'|'||pg_get_constraintdef(k.oid,false) FROM rel r JOIN pg_constraint k ON k.conrelid=r.oid
 UNION ALL SELECT 'index|'||r.relname||'|'||i.indisvalid||'|'||i.indisready||'|'||i.indislive||'|'||pg_get_indexdef(i.indexrelid) FROM rel r JOIN pg_index i ON i.indrelid=r.oid
 UNION ALL SELECT 'trigger|'||r.relname||'|'||t.tgname||'|'||t.tgenabled::text||'|'||pg_get_triggerdef(t.oid,false) FROM rel r JOIN pg_trigger t ON t.tgrelid=r.oid WHERE NOT t.tgisinternal
 UNION ALL SELECT 'policy|'||r.relname||'|'||p.polname FROM rel r JOIN pg_policy p ON p.polrelid=r.oid
)
SELECT encode(sha256(convert_to(string_agg(line,chr(10) ORDER BY line COLLATE "C"),'UTF8')),'hex') FROM entries;
"""
VOICE_M069_OWNER_ACL_QUERY=r"""
-- Read-only canonical voice owner ACL admission. Exact tables, owner and
-- default/column/effective role ACL, no grants or catalog mutation.
WITH owner AS (SELECT oid FROM pg_roles WHERE rolname=current_user),
 rel AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname='public' AND c.relname IN ('phara_draft_voice_canary_owner_actions','phara_draft_voice_supervised_device_diagnostics','phara_draft_voice_runtime_bindings'))
SELECT current_schema()='public' AND current_user=session_user AND
 (SELECT count(*) FROM owner)=1 AND EXISTS(SELECT 1 FROM pg_database d,owner o WHERE d.datname=current_database() AND d.datdba=o.oid) AND
 (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)=ARRAY(SELECT generate_series(1,69)) AND
 (SELECT count(*) FROM rel)=3 AND
 (SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind='r' AND c.relname LIKE 'phara_draft_voice_%')=3 AND
 NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a,owner o WHERE d.defaclrole=o.oid AND d.defaclobjtype='r' AND d.defaclnamespace IN(0,(SELECT oid FROM pg_namespace WHERE nspname='public')) AND (a.grantee<>o.oid OR a.grantor<>o.oid)) AND
 NOT EXISTS(SELECT 1 FROM rel r,owner o WHERE r.relkind<>'r' OR r.relpersistence<>'p' OR r.relowner<>o.oid OR r.relrowsecurity OR r.relforcerowsecurity OR r.relispartition OR EXISTS(SELECT 1 FROM pg_inherits h WHERE h.inhrelid=r.oid OR h.inhparent=r.oid) OR EXISTS(SELECT 1 FROM aclexplode(coalesce(r.relacl,acldefault('r',r.relowner))) a WHERE a.grantee<>o.oid OR a.grantor<>o.oid) OR EXISTS(SELECT 1 FROM pg_attribute a WHERE a.attrelid=r.oid AND a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL) OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid AND (pg_has_role(u.oid,o.oid,'MEMBER') OR has_table_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER') OR has_any_column_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,REFERENCES'))) OR EXISTS(SELECT 1 FROM pg_trigger t WHERE t.tgrelid=r.oid AND (NOT t.tgisinternal OR t.tgenabled<>'O')));
"""

def verify_voice_m069_capture(schema):
    require_reviewed_restore_schema(schema)
    if schema==69:
        require(shared.query(VOICE_M069_CATALOG_QUERY)==VOICE_M069_CATALOG_PIN and shared.query(VOICE_M069_OWNER_ACL_QUERY)=="t",
                "workspace M069 capture catalog or owner ACL mismatch")

def require_reviewed_restore_schema(schema):
    require(type(schema) is int and (49<=schema<=MAX_REVIEWED_RESTORE_SCHEMA or schema==69),
            'workspace restore schema ACL policy is not reviewed')


def restore_known_acl(schema):
    require_reviewed_restore_schema(schema)
    if schema==69:
        sql=VOICE_M069_RESTORE
    else:
        sql=RESTORE_ACL_CONTEXT+(RESTORE_ACL_LEGACY if schema<66 else RESTORE_ACL_M066)
        if schema==68:
            sql+=RESTORE_ACL_RANK68
    # Separate single transaction against the still-isolated target; failure
    # aborts success/admission and never logs arbitrary catalog text.
    subprocess.run(common.PSQL+['--dbname=phara','--single-transaction','--set=workspace_schema='+str(schema),'--file=-'],
                   input=sql.encode('utf-8'),check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)

def restore(store,point,key):
    record=marker(store,point,key)
    require_reviewed_restore_schema(record['schema'])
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
        restore_known_acl(record['schema'])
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
