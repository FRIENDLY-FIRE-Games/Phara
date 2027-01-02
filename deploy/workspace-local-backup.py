#!/usr/bin/env python3
"""SYNTHETIC REVIEW ONLY: proposed paired Workspace M071 helper; never install in production."""
import argparse
from datetime import datetime, timezone, timedelta
import hashlib
import hmac
import json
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
        snapshot,images=m071_dump_snapshot(dump)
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


# Exact reviewed query source; only externally measured synthetic pins admitted.
M071_PRESENCE_CATALOG=r"""
-- Exact M070 Presence relation catalog measurement, final proposed ledger71.
-- No data/role/identity values returned, expected digest unmeasured.
BEGIN READ ONLY;
SET LOCAL search_path=pg_catalog;
WITH names(name,persistence) AS (VALUES
 ('phara_presence_review_epoch','p'),('phara_presence_review_catalog','p'),
 ('phara_presence_review_templates','p'),('phara_presence_review_choices','p'),
 ('phara_presence_review_activity','u'),('phara_presence_review_leases','u'),
 ('phara_presence_review_checkpoint','p'),('phara_presence_review_catalog_actions','p'),
 ('phara_presence_review_connection_handles','u'),('phara_presence_review_direct_requests','p'),
 ('phara_presence_review_direct_budget','p')),
 rel AS (
 SELECT c.*,e.persistence AS expected_persistence FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
 JOIN names e ON e.name=c.relname WHERE n.nspname='public'
 ),
 idx AS (SELECT i.* FROM pg_index i JOIN rel r ON r.oid=i.indrelid),
 entries AS (
 SELECT 'table|'||relname||'|'||relkind::text||'|'||relpersistence::text||'|'||relrowsecurity||'|'||relforcerowsecurity||'|'||relispartition AS line FROM rel
 UNION ALL SELECT 'column|'||r.relname||'|'||a.attnum||'|'||a.attname||'|'||format_type(a.atttypid,a.atttypmod)||'|'||a.attnotnull||'|'||a.attidentity::text||'|'||a.attgenerated::text||'|'||coalesce(n.nspname||'.'||co.collname,'')||'|'||coalesce(pg_get_expr(d.adbin,d.adrelid),'')
 FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid LEFT JOIN pg_attrdef d ON d.adrelid=r.oid AND d.adnum=a.attnum
 LEFT JOIN pg_collation co ON co.oid=a.attcollation LEFT JOIN pg_namespace n ON n.oid=co.collnamespace
 WHERE a.attnum>0 AND NOT a.attisdropped
 UNION ALL SELECT 'constraint|'||r.relname||'|'||k.conname||'|'||k.convalidated||'|'||k.condeferrable||'|'||k.condeferred||'|'||k.connoinherit||'|'||pg_get_constraintdef(k.oid,false)
 FROM rel r JOIN pg_constraint k ON k.conrelid=r.oid
 UNION ALL SELECT 'index|'||r.relname||'|'||i.indisvalid||'|'||i.indisready||'|'||i.indislive||'|'||i.indisunique||'|'||i.indisprimary||'|'||i.indisexclusion||'|'||pg_get_indexdef(i.indexrelid)
 FROM rel r JOIN idx i ON i.indrelid=r.oid
 ),
 exact AS (
 SELECT current_setting('search_path')='pg_catalog'
  AND (SELECT count(*) FROM rel)=11
  AND NOT EXISTS(SELECT 1 FROM rel WHERE relkind<>'r' OR relpersistence::text<>expected_persistence OR relrowsecurity OR relforcerowsecurity OR relispartition)
  AND NOT EXISTS(SELECT 1 FROM pg_class c WHERE left(c.relname,length('phara_presence_review_'))='phara_presence_review_'
     AND c.oid NOT IN(SELECT oid FROM rel) AND c.oid NOT IN(SELECT indexrelid FROM idx))
  AND NOT EXISTS(SELECT 1 FROM pg_proc p WHERE left(p.proname,length('phara_presence_review_'))='phara_presence_review_')
  AND NOT EXISTS(SELECT 1 FROM pg_trigger t JOIN rel r ON r.oid=t.tgrelid WHERE NOT t.tgisinternal)
  AND NOT EXISTS(SELECT 1 FROM pg_policy p JOIN rel r ON p.polrelid=r.oid)
  AS ok
 )
SELECT CASE WHEN (SELECT ok FROM exact)
 THEN encode(sha256(convert_to(string_agg(line,chr(10) ORDER BY line COLLATE "C"),'UTF8')),'hex')
 ELSE NULL END FROM entries;
COMMIT;
"""
M071_PRESENCE_ACL=r"""
-- Exact M070 Presence current owner ACL/shape, final synthetic ledger71.
-- Derived from actual startup guard, not a measured catalog pin.
BEGIN READ ONLY;
SET LOCAL search_path=pg_catalog;
WITH owner AS (
 SELECT oid FROM pg_roles WHERE rolname=current_user AND NOT rolsuper AND NOT rolcreaterole
   AND NOT rolcreatedb AND NOT rolreplication AND NOT rolbypassrls
 ),
 expected(name,persistence,columns) AS (VALUES
 ('phara_presence_review_epoch','p','singleton,incarnation,phase'),
 ('phara_presence_review_catalog','p','singleton,version'),
 ('phara_presence_review_templates','p','id,name,emoji,enabled,version'),
 ('phara_presence_review_choices','p','account_id,mode,label_id,version,availability_revision'),
 ('phara_presence_review_activity','u','account_id,incarnation,last_activity,last_confirmed'),
 ('phara_presence_review_leases','u','id,connection_id,account_id,incarnation,session_id,session_epoch,sequence,confirmed_at,expires_at'),
 ('phara_presence_review_checkpoint','p','account_id,incarnation,confirmed_at'),
 ('phara_presence_review_catalog_actions','p','challenge_hash,server_scope,incarnation,actor_id,session_hash,session_epoch,authority_revision,purpose,intent_hash,issued_at,expires_at,state'),
 ('phara_presence_review_connection_handles','u','handle_hash,lease_id'),
 ('phara_presence_review_direct_requests','p','incarnation,request_id,viewer_id,expires_at'),
 ('phara_presence_review_direct_budget','p','incarnation,viewer_id,window_start,count')),
 rel AS (
 SELECT c.*,e.persistence AS expected_persistence,e.columns AS expected_columns
 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace JOIN expected e ON e.name=c.relname
 WHERE n.nspname='public'
 )
SELECT current_setting('search_path')='pg_catalog' AND current_user=session_user
 AND (SELECT count(*) FROM owner)=1
 AND EXISTS(SELECT 1 FROM pg_database d,owner o WHERE d.datname=current_database() AND d.datdba=o.oid)
 AND (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)=ARRAY(SELECT generate_series(1,71))
 AND (SELECT count(*) FROM rel)=11
 AND NOT EXISTS(SELECT 1 FROM pg_class c WHERE left(c.relname,length('phara_presence_review_'))='phara_presence_review_'
    AND c.relkind='r' AND c.oid NOT IN(SELECT oid FROM rel))
 AND NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a,owner o
    WHERE d.defaclrole=o.oid AND d.defaclobjtype='r' AND d.defaclnamespace IN(0,(SELECT oid FROM pg_namespace WHERE nspname='public'))
      AND (a.grantee<>o.oid OR a.grantor<>o.oid))
 AND NOT EXISTS(SELECT 1 FROM rel r,owner o WHERE r.relkind<>'r' OR r.relpersistence::text<>r.expected_persistence OR r.relowner<>o.oid
   OR r.relrowsecurity OR r.relforcerowsecurity OR r.relispartition
   OR (SELECT string_agg(a.attname,',' ORDER BY a.attnum) FROM pg_attribute a WHERE a.attrelid=r.oid AND a.attnum>0 AND NOT a.attisdropped)<>r.expected_columns
   OR EXISTS(SELECT 1 FROM aclexplode(coalesce(r.relacl,acldefault('r',r.relowner))) a WHERE a.grantee<>o.oid OR a.grantor<>o.oid)
   OR EXISTS(SELECT 1 FROM pg_attribute c CROSS JOIN LATERAL aclexplode(c.attacl) a WHERE c.attrelid=r.oid AND c.attnum>0 AND NOT c.attisdropped AND (a.grantee<>o.oid OR a.grantor<>o.oid))
   OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid
       AND (pg_has_role(u.oid,o.oid,'MEMBER') OR has_table_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
        OR has_any_column_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,REFERENCES'))))
 AND NOT EXISTS(SELECT 1 FROM public.phara_presence_review_choices WHERE mode NOT IN('available','away'));
COMMIT;
"""
M071_RANK_ACL=r"""
BEGIN READ ONLY;
SET LOCAL search_path=pg_catalog;
SET LOCAL phara.restore_acl_expected_schema='71';
DO $acl$
DECLARE
    expected integer := current_setting('phara.restore_acl_expected_schema')::integer;
    owner_oid oid;
BEGIN
    SELECT oid INTO owner_oid FROM pg_roles WHERE rolname='phara';
    IF current_database()<>'phara' OR current_user<>'phara' OR session_user<>'phara'
       OR owner_oid IS NULL OR NOT EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba=owner_oid)
       OR expected <> 71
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
    IF current_setting('phara.restore_acl_expected_schema')::integer <> 71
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
-- Read-only production admission: exact proven rank ACL/metadata checks, no privilege changes.
DO $rank_acl$
DECLARE
  owner_oid oid := current_user::regrole; expected record; fn pg_proc%ROWTYPE; relation pg_class%ROWTYPE; tr pg_trigger%ROWTYPE;
  rank_fn_oids oid[] := ARRAY[]::oid[]; trigger_columns text;
BEGIN
  IF session_user<>current_user OR NOT EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba=owner_oid)
     OR (SELECT count(*) FROM public.phara_schema_migrations)<>71
     OR (SELECT max(version) FROM public.phara_schema_migrations)<>71
     OR EXISTS(SELECT 1 FROM generate_series(1,71) n WHERE NOT EXISTS(SELECT 1 FROM public.phara_schema_migrations m WHERE m.version=n)) THEN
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
  IF (SELECT count(*) FROM pg_attribute WHERE attrelid='public.phara_navigation_preferences'::regclass AND attname IN('tab_order','tabs_version') AND NOT attisdropped AND attnotnull AND ((attname='tab_order' AND atttypid='pg_catalog.text[]'::regtype) OR (attname='tabs_version' AND atttypid='pg_catalog.int8'::regtype)))<>2 THEN RAISE EXCEPTION 'rank schema68 rail column mismatch'; END IF;
  IF (SELECT count(*) FROM pg_attribute WHERE attrelid='public.phara_tree_rank'::regclass AND attnum>0 AND NOT attisdropped)<>10
    OR (SELECT count(*) FROM pg_attribute WHERE attrelid='public.phara_tree_rank'::regclass AND attname IN('node_kind','node_id','parent_kind','parent_id') AND attgenerated='s' AND NOT attisdropped)<>4
    OR (SELECT count(*) FROM pg_attribute WHERE attrelid='public.phara_kanban_rank'::regclass AND attnum>0 AND NOT attisdropped AND attnotnull AND atttypid='pg_catalog.int8'::regtype AND attname IN('space_id','status_id','task_id','rank'))<>4
    OR (SELECT count(*) FROM pg_attribute WHERE attrelid='public.phara_kanban_rank_bucket'::regclass AND attnum>0 AND NOT attisdropped AND attnotnull AND atttypid='pg_catalog.int8'::regtype AND attname IN('space_id','status_id','revision'))<>3 THEN RAISE EXCEPTION 'rank schema68 table column mismatch'; END IF;
END $rank_acl$;
DO $rank_acl$
BEGIN
  IF (SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
      WHERE n.nspname='public' AND left(p.proname,11)='phara_rank_' AND a.grantee=p.proowner AND a.grantor=p.proowner AND a.privilege_type='EXECUTE')<>5
      OR EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
      WHERE n.nspname='public' AND left(p.proname,11)='phara_rank_' AND (a.grantee<>p.proowner OR a.grantor<>p.proowner OR a.privilege_type<>'EXECUTE')) THEN
      RAISE EXCEPTION 'rank schema68 ACL postcondition mismatch'; END IF;
END $rank_acl$;
SELECT true;
COMMIT;
"""
M071_VOICE_ACL=r"""
-- Read-only canonical voice owner ACL admission. Exact tables, owner and
-- default/column/effective role ACL, no grants or catalog mutation.
WITH owner AS (SELECT oid FROM pg_roles WHERE rolname=current_user),
 rel AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname='public' AND c.relname IN ('phara_draft_voice_canary_owner_actions','phara_draft_voice_supervised_device_diagnostics','phara_draft_voice_runtime_bindings'))
SELECT current_schema()='public' AND current_user=session_user AND
 (SELECT count(*) FROM owner)=1 AND EXISTS(SELECT 1 FROM pg_database d,owner o WHERE d.datname=current_database() AND d.datdba=o.oid) AND
 (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)=ARRAY(SELECT generate_series(1,71)) AND
 (SELECT count(*) FROM rel)=3 AND
 (SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind='r' AND c.relname LIKE 'phara_draft_voice_%')=3 AND
 NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a,owner o WHERE d.defaclrole=o.oid AND d.defaclobjtype='r' AND d.defaclnamespace IN(0,(SELECT oid FROM pg_namespace WHERE nspname='public')) AND (a.grantee<>o.oid OR a.grantor<>o.oid)) AND
 NOT EXISTS(SELECT 1 FROM rel r,owner o WHERE r.relkind<>'r' OR r.relpersistence<>'p' OR r.relowner<>o.oid OR r.relrowsecurity OR r.relforcerowsecurity OR r.relispartition OR EXISTS(SELECT 1 FROM pg_inherits h WHERE h.inhrelid=r.oid OR h.inhparent=r.oid) OR EXISTS(SELECT 1 FROM aclexplode(coalesce(r.relacl,acldefault('r',r.relowner))) a WHERE a.grantee<>o.oid OR a.grantor<>o.oid) OR EXISTS(SELECT 1 FROM pg_attribute a WHERE a.attrelid=r.oid AND a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL) OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid AND (pg_has_role(u.oid,o.oid,'MEMBER') OR has_table_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER') OR has_any_column_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,REFERENCES'))) OR EXISTS(SELECT 1 FROM pg_trigger t WHERE t.tgrelid=r.oid AND (NOT t.tgisinternal OR t.tgenabled<>'O')));
"""
M071_BOARD_CATALOG=r"""
BEGIN READ ONLY;
SET LOCAL search_path=pg_catalog;
-- REVIEW ONLY. Exact Board R0 M071 catalog fingerprint; no row content.
-- Run in managed read-only transaction with SET LOCAL search_path=pg_catalog.
-- Expected hash MUST be obtained from exact real migrated isolated PG17.12;
-- no empty/guessed pin may permit activation.
WITH names(name) AS (VALUES
 ('phara_board_policy'),('phara_visual_boards'),('phara_board_objects'),
 ('phara_board_references'),('phara_board_operations'),('phara_board_operation_targets'),
 ('phara_board_labels'),('phara_board_lines'),('phara_board_policy_history'),
 ('phara_board_comment_state'),('phara_board_comment_threads'),('phara_board_comment_commands'),
 ('phara_board_comment_messages'),('phara_board_runtime_authority')),
 funcs(name) AS (VALUES
 ('phara_board_claim_sequence'),('phara_board_require_receipt_targets'),
 ('phara_board_presentation_guard'),('phara_board_policy_history_immutable'),
 ('phara_board_runtime_epoch_monotonic'),('phara_board_require_runtime_authority')),
 triggers(name,relation) AS (VALUES
 ('phara_board_claim_sequence','phara_board_operations'),
 ('phara_board_require_receipt_targets','phara_board_operations'),
 ('phara_board_presentation_object_guard','phara_board_objects'),
 ('phara_board_presentation_line_guard','phara_board_lines'),
 ('phara_board_presentation_label_guard','phara_board_labels'),
 ('phara_board_policy_history_immutable','phara_board_policy_history'),
 ('phara_board_runtime_epoch_monotonic','phara_board_runtime_authority'),
 ('phara_board_runtime_objects','phara_board_objects'),
 ('phara_board_runtime_labels','phara_board_labels'),
 ('phara_board_runtime_lines','phara_board_lines'),
 ('phara_board_runtime_refs','phara_board_references'),
 ('phara_board_runtime_receipts','phara_board_operations'),
 ('phara_board_runtime_targets','phara_board_operation_targets'),
 ('phara_board_runtime_revision','phara_visual_boards')),
 rel AS (
 SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname='public' AND c.relname IN (SELECT name FROM names)
 ),
 domain_type AS (
 SELECT t.* FROM pg_type t JOIN pg_namespace n ON n.oid=t.typnamespace
 WHERE n.nspname='public' AND t.typname='phara_board_uuid' AND t.typtype='d'
 ),
 fn AS (
 SELECT p.* FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace
 WHERE n.nspname='public' AND p.proname IN (SELECT name FROM funcs)
   AND p.pronargs=0 AND p.prokind='f' AND p.prorettype='pg_catalog.trigger'::regtype
 ),
 idx AS (SELECT i.* FROM pg_index i JOIN rel r ON r.oid=i.indrelid),
 tg AS (SELECT t.*,r.relname FROM pg_trigger t JOIN rel r ON r.oid=t.tgrelid WHERE NOT t.tgisinternal),
 entries AS (
 SELECT 'table|'||relname||'|'||relkind::text||'|'||relpersistence::text||'|'||relrowsecurity||'|'||relforcerowsecurity||'|'||relispartition AS line FROM rel
 UNION ALL SELECT 'domain|'||typname||'|'||format_type(typbasetype,typtypmod)||'|'||typnotnull||'|'||coalesce(typdefault,'') FROM domain_type
 UNION ALL SELECT 'domain_constraint|'||d.typname||'|'||k.conname||'|'||k.convalidated||'|'||pg_get_constraintdef(k.oid,false)
 FROM domain_type d JOIN pg_constraint k ON k.contypid=d.oid
 UNION ALL SELECT 'column|'||r.relname||'|'||a.attnum||'|'||a.attname||'|'||format_type(a.atttypid,a.atttypmod)||'|'||a.attnotnull||'|'||a.attidentity::text||'|'||a.attgenerated::text||'|'||coalesce(n.nspname||'.'||co.collname,'')||'|'||coalesce(pg_get_expr(d.adbin,d.adrelid),'')
 FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid LEFT JOIN pg_attrdef d ON d.adrelid=r.oid AND d.adnum=a.attnum
 LEFT JOIN pg_collation co ON co.oid=a.attcollation LEFT JOIN pg_namespace n ON n.oid=co.collnamespace
 WHERE a.attnum>0 AND NOT a.attisdropped
 UNION ALL SELECT 'constraint|'||r.relname||'|'||k.conname||'|'||k.convalidated||'|'||k.condeferrable||'|'||k.condeferred||'|'||k.connoinherit||'|'||pg_get_constraintdef(k.oid,false)
 FROM rel r JOIN pg_constraint k ON k.conrelid=r.oid
 UNION ALL SELECT 'index|'||r.relname||'|'||i.indisvalid||'|'||i.indisready||'|'||i.indislive||'|'||i.indisunique||'|'||i.indisprimary||'|'||i.indisexclusion||'|'||pg_get_indexdef(i.indexrelid)
 FROM rel r JOIN idx i ON i.indrelid=r.oid
 UNION ALL SELECT 'trigger|'||t.relname||'|'||t.tgname||'|'||t.tgenabled::text||'|'||pg_get_triggerdef(t.oid,false) FROM tg t
 UNION ALL SELECT 'function|'||proname||'|'||provolatile::text||'|'||prosecdef||'|'||proparallel::text||'|'||coalesce(array_to_string(proconfig,','),'')||'|'||pg_get_functiondef(oid) FROM fn
 UNION ALL SELECT 'policy|'||r.relname||'|'||p.polname FROM rel r JOIN pg_policy p ON p.polrelid=r.oid
 ),
 exact AS (
 SELECT current_setting('search_path')='pg_catalog'
  AND (SELECT count(*) FROM rel)=14 AND (SELECT count(*) FROM rel WHERE relkind='r' AND relpersistence='p')=14
  AND (SELECT count(*) FROM fn)=6 AND (SELECT count(*) FROM domain_type)=1
  AND (SELECT count(*) FROM pg_constraint k JOIN domain_type d ON k.contypid=d.oid)=1
  AND (SELECT count(*) FROM tg)=14 AND NOT EXISTS(SELECT 1 FROM tg t
     WHERE t.tgenabled<>'O' OR NOT EXISTS(SELECT 1 FROM triggers e WHERE e.name=t.tgname AND e.relation=t.relname))
  AND NOT EXISTS(SELECT 1 FROM triggers e WHERE NOT EXISTS(SELECT 1 FROM tg t WHERE t.tgname=e.name AND t.relname=e.relation))
  AND NOT EXISTS(SELECT 1 FROM pg_class c WHERE (left(c.relname,length('phara_board_'))='phara_board_' OR c.relname='phara_visual_boards' OR left(c.relname,length('phara_visual_boards_'))='phara_visual_boards_')
    AND c.oid NOT IN(SELECT oid FROM rel) AND c.oid NOT IN(SELECT indexrelid FROM idx))
  AND NOT EXISTS(SELECT 1 FROM pg_proc p WHERE left(p.proname,length('phara_board_'))='phara_board_' AND p.oid NOT IN(SELECT oid FROM fn))
  AND NOT EXISTS(SELECT 1 FROM pg_type t WHERE (left(t.typname,length('phara_board_'))='phara_board_' OR t.typname='phara_visual_boards')
    AND t.oid NOT IN(SELECT oid FROM domain_type) AND NOT(t.typtype='c' AND t.typrelid IN(SELECT oid FROM rel)))
  AND NOT EXISTS(SELECT 1 FROM pg_trigger t WHERE left(t.tgname,length('phara_board_'))='phara_board_' AND t.oid NOT IN(SELECT oid FROM tg))
  AND NOT EXISTS(SELECT 1 FROM pg_policy p JOIN rel r ON p.polrelid=r.oid)
  AS ok
 )
SELECT CASE WHEN (SELECT ok FROM exact)
 THEN encode(sha256(convert_to(string_agg(line,chr(10) ORDER BY line COLLATE "C"),'UTF8')),'hex')
 ELSE NULL END FROM entries;
COMMIT;
"""
M071_BOARD_ACL=r"""
BEGIN READ ONLY;
SET LOCAL search_path=pg_catalog;
-- REVIEW ONLY. Current owner, exact ledger70 before M071 append or 71 after.
-- Parameter $1 must be expected exact ledger (70 or 71); no generic newer admission.
-- Run with SET LOCAL search_path=pg_catalog; separate exact catalog pin mandatory.
WITH owner AS (
 SELECT oid FROM pg_roles WHERE rolname=current_user AND NOT rolsuper AND NOT rolcreaterole
   AND NOT rolcreatedb AND NOT rolreplication AND NOT rolbypassrls
 ),
 rel AS (
 SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname='public' AND c.relname IN (
 'phara_board_policy','phara_visual_boards','phara_board_objects','phara_board_references',
 'phara_board_operations','phara_board_operation_targets','phara_board_labels','phara_board_lines',
 'phara_board_policy_history','phara_board_comment_state','phara_board_comment_threads',
 'phara_board_comment_commands','phara_board_comment_messages','phara_board_runtime_authority')
 ),
 fn AS (
 SELECT p.* FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace
 WHERE n.nspname='public' AND p.proname IN ('phara_board_claim_sequence','phara_board_require_receipt_targets',
 'phara_board_presentation_guard','phara_board_policy_history_immutable',
 'phara_board_runtime_epoch_monotonic','phara_board_require_runtime_authority')
 ),
 domain_type AS (
 SELECT t.* FROM pg_type t JOIN pg_namespace n ON n.oid=t.typnamespace
 WHERE n.nspname='public' AND t.typname='phara_board_uuid' AND t.typtype='d'
 )
SELECT current_setting('search_path')='pg_catalog' AND current_user=session_user
 AND 71 IN(70,71)
 AND (SELECT count(*) FROM owner)=1
 AND EXISTS(SELECT 1 FROM pg_database d,owner o WHERE d.datname=current_database() AND d.datdba=o.oid)
 AND (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)
     =ARRAY(SELECT generate_series(1,71))
 AND (SELECT count(*) FROM rel)=14 AND (SELECT count(*) FROM fn)=6 AND (SELECT count(*) FROM domain_type)=1
 AND NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a,owner o
       WHERE d.defaclrole=o.oid AND d.defaclobjtype='r'
         AND d.defaclnamespace IN(0,(SELECT oid FROM pg_namespace WHERE nspname='public'))
         AND (a.grantee<>o.oid OR a.grantor<>o.oid))
 AND NOT EXISTS(SELECT 1 FROM rel r,owner o WHERE r.relkind<>'r' OR r.relpersistence<>'p' OR r.relowner<>o.oid
   OR r.relrowsecurity OR r.relforcerowsecurity OR r.relispartition
   OR EXISTS(SELECT 1 FROM pg_inherits h WHERE h.inhrelid=r.oid OR h.inhparent=r.oid)
   OR EXISTS(SELECT 1 FROM aclexplode(coalesce(r.relacl,acldefault('r',r.relowner))) a WHERE a.grantee<>o.oid OR a.grantor<>o.oid)
   OR EXISTS(SELECT 1 FROM pg_attribute c CROSS JOIN LATERAL aclexplode(c.attacl) a
       WHERE c.attrelid=r.oid AND c.attnum>0 AND NOT c.attisdropped AND (a.grantee<>o.oid OR a.grantor<>o.oid))
   OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid
       AND (pg_has_role(u.oid,o.oid,'MEMBER') OR has_table_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
        OR has_any_column_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,REFERENCES'))))
 AND NOT EXISTS(SELECT 1 FROM fn f,owner o WHERE f.proowner<>o.oid OR f.pronargs<>0 OR f.prokind<>'f'
   OR f.prorettype<>'pg_catalog.trigger'::regtype OR f.prosecdef OR f.prolang<>(SELECT oid FROM pg_language WHERE lanname='plpgsql')
   OR cardinality(f.proconfig) IS DISTINCT FROM 1 OR replace(f.proconfig[1],' ','') IS DISTINCT FROM 'search_path=public,pg_catalog'
   OR EXISTS(SELECT 1 FROM aclexplode(coalesce(f.proacl,acldefault('f',f.proowner))) a
       WHERE a.grantee<>o.oid OR a.grantor<>o.oid OR a.privilege_type<>'EXECUTE')
   OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid
       AND (pg_has_role(u.oid,o.oid,'MEMBER') OR has_function_privilege(u.oid,f.oid,'EXECUTE'))))
 -- The exact reviewed domain retains PostgreSQL default PUBLIC USAGE;
 -- usage of the type is not access to Board data. No foreign named grants.
 AND NOT EXISTS(SELECT 1 FROM domain_type t,owner o WHERE t.typowner<>o.oid
   OR EXISTS(SELECT 1 FROM aclexplode(coalesce(t.typacl,acldefault('T',t.typowner))) a
       WHERE a.grantor<>o.oid OR a.grantee NOT IN(0,o.oid) OR a.privilege_type<>'USAGE'
         OR (a.grantee=0 AND a.is_grantable)));
COMMIT;
"""
M071_BOARD_RESTORE=r"""
-- REVIEW ONLY. Exact six Board trigger function ACL corrections and one historical private table declaration after
-- pg_dump --no-privileges in labelled disposable M071 recovery only.
-- Caller first validates exact Board catalog pin and prior Presence/Voice/rank/
-- M066 recovery checks, then runs this single transaction and the owner ACL
-- query at expected71. Not a managed restore hook or production approval.
SET LOCAL search_path=pg_catalog;
DO $board_m071_restore$
DECLARE
    expected constant text[] := ARRAY[
      'phara_board_claim_sequence','phara_board_require_receipt_targets',
      'phara_board_presentation_guard','phara_board_policy_history_immutable',
      'phara_board_runtime_epoch_monotonic','phara_board_require_runtime_authority'];
    owner_oid oid;
    ref_oid oid;
BEGIN
    SELECT oid INTO owner_oid FROM pg_roles WHERE rolname=current_user AND NOT rolsuper
      AND NOT rolcreaterole AND NOT rolcreatedb AND NOT rolreplication AND NOT rolbypassrls;
    IF current_setting('phara.board_m071_restore_review',true) IS DISTINCT FROM 'isolated-m071-recovery-only'
       OR current_user<>session_user OR owner_oid IS NULL
       OR NOT EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba=owner_oid)
       OR (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)
           IS DISTINCT FROM ARRAY(SELECT generate_series(1,71)) THEN
        RAISE EXCEPTION 'Board M071 ACL review requires exact isolated recovery context';
    END IF;
    IF (SELECT count(*) FROM pg_proc WHERE left(proname,length('phara_board_'))='phara_board_')<>cardinality(expected)
       OR (SELECT count(DISTINCT p.proname) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace
           WHERE n.nspname='public' AND p.proname=ANY(expected) AND p.pronargs=0)<>cardinality(expected)
       OR EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace JOIN pg_language l ON l.oid=p.prolang
           WHERE left(proname,length('phara_board_'))='phara_board_' AND
             (n.nspname<>'public' OR NOT(p.proname=ANY(expected)) OR p.pronargs<>0 OR p.prokind<>'f'
              OR p.prorettype<>'pg_catalog.trigger'::regtype OR p.proowner<>owner_oid OR p.prosecdef OR l.lanname<>'plpgsql'
              OR cardinality(p.proconfig) IS DISTINCT FROM 1 OR replace(p.proconfig[1],' ','') IS DISTINCT FROM 'search_path=public,pg_catalog')) THEN
        RAISE EXCEPTION 'Board M071 exact trigger function metadata mismatch';
    END IF;
    IF EXISTS(SELECT 1 FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
        WHERE p.proname=ANY(expected) AND (a.grantor<>owner_oid OR a.grantee NOT IN(0,owner_oid)
             OR a.privilege_type<>'EXECUTE' OR (a.grantee=0 AND a.is_grantable))) THEN
        RAISE EXCEPTION 'Board M071 unexpected trigger function ACL';
    END IF;
    SELECT c.oid INTO ref_oid FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
       WHERE n.nspname='public' AND c.relname='phara_board_references' AND c.relkind='r' AND c.relowner=owner_oid;
    IF ref_oid IS NULL OR EXISTS(SELECT 1 FROM pg_class c WHERE c.oid=ref_oid
       AND coalesce(c.relacl,acldefault('r',c.relowner)) IS DISTINCT FROM acldefault('r',c.relowner))
       OR EXISTS(SELECT 1 FROM pg_class c CROSS JOIN LATERAL aclexplode(coalesce(c.relacl,acldefault('r',c.relowner))) a
       WHERE c.oid=ref_oid AND (a.grantee<>owner_oid OR a.grantor<>owner_oid))
       OR EXISTS(SELECT 1 FROM pg_attribute c CROSS JOIN LATERAL aclexplode(c.attacl) a
           WHERE c.attrelid=ref_oid AND c.attnum>0 AND NOT c.attisdropped AND (a.grantee<>owner_oid OR a.grantor<>owner_oid)) THEN
        RAISE EXCEPTION 'Board M071 private reference table ACL mismatch';
    END IF;
END $board_m071_restore$;

-- M071 originally materialized this exact owner-only table ACL. Reapply
-- the same historical revoke after verifying the restored equivalent default.
REVOKE ALL ON TABLE public.phara_board_references FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_board_claim_sequence() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_board_require_receipt_targets() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_board_presentation_guard() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_board_policy_history_immutable() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_board_runtime_epoch_monotonic() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_board_require_runtime_authority() FROM PUBLIC;

DO $board_m071_verify$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
       WHERE n.nspname='public' AND c.relname='phara_board_references' AND c.relkind='r'
         AND c.relowner=current_user::regrole AND c.relacl IS NOT NULL
         AND c.relacl=acldefault('r',c.relowner)) THEN
   RAISE EXCEPTION 'Board M071 private reference raw ACL postcondition mismatch';
 END IF;
 IF EXISTS(SELECT 1 FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
           WHERE left(p.proname,length('phara_board_'))='phara_board_' AND a.grantee=0) THEN
   RAISE EXCEPTION 'Board M071 PUBLIC trigger execution remains';
 END IF;
END $board_m071_verify$;
-- Full owner ACL query at expected71 and exact catalog parity after this is mandatory.
"""

# Exact grouped M070+M071 only. A partial M070 or unknown later ledger is
# never accepted. Measured canonical recovery contract.
M071_VOLATILE=('phara_presence_review_activity','phara_presence_review_leases','phara_presence_review_connection_handles')
M071_DURABLE=(
 'phara_presence_review_epoch','phara_presence_review_catalog','phara_presence_review_templates',
 'phara_presence_review_choices','phara_presence_review_checkpoint','phara_presence_review_catalog_actions',
 'phara_presence_review_direct_requests','phara_presence_review_direct_budget',
 'phara_board_policy','phara_visual_boards','phara_board_objects','phara_board_references',
 'phara_board_operations','phara_board_operation_targets','phara_board_labels','phara_board_lines',
 'phara_board_policy_history','phara_board_comment_state','phara_board_comment_threads',
 'phara_board_comment_commands','phara_board_comment_messages','phara_board_runtime_authority',
 'phara_draft_voice_canary_owner_actions','phara_draft_voice_supervised_device_diagnostics','phara_draft_voice_runtime_bindings')
M071_RETIRE=r"""
SET LOCAL search_path=pg_catalog;
DO $presence_retire$
DECLARE old_epoch uuid; fresh_epoch uuid; changed bigint; before_actions bigint;
BEGIN
 IF current_database()<>'phara' OR current_user<>'phara' OR session_user<>'phara'
 OR (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations) IS DISTINCT FROM ARRAY(SELECT generate_series(1,71)) THEN
  RAISE EXCEPTION 'presence review restore context mismatch';
 END IF;
 IF EXISTS(SELECT 1 FROM public.phara_presence_review_activity) OR EXISTS(SELECT 1 FROM public.phara_presence_review_leases)
 OR EXISTS(SELECT 1 FROM public.phara_presence_review_connection_handles) THEN
  RAISE EXCEPTION 'presence volatile rows were present in archive';
 END IF;
 SELECT incarnation INTO STRICT old_epoch FROM public.phara_presence_review_epoch WHERE singleton FOR UPDATE;
 fresh_epoch:=gen_random_uuid();
 IF fresh_epoch=old_epoch THEN RAISE EXCEPTION 'presence epoch replay'; END IF;
 UPDATE public.phara_presence_review_epoch SET incarnation=fresh_epoch,phase='retired' WHERE singleton AND incarnation=old_epoch;
 GET DIAGNOSTICS changed=ROW_COUNT;
 IF changed<>1 THEN RAISE EXCEPTION 'presence epoch retirement failed'; END IF;
 SELECT count(*) INTO before_actions FROM public.phara_presence_review_catalog_actions WHERE state='prepared';
 UPDATE public.phara_presence_review_catalog_actions SET state='invalidated' WHERE state='prepared';
 GET DIAGNOSTICS changed=ROW_COUNT;
 IF changed<>before_actions OR EXISTS(SELECT 1 FROM public.phara_presence_review_catalog_actions WHERE state='prepared') THEN
  RAISE EXCEPTION 'presence prepared action retirement mismatch';
 END IF;
 -- Durable catalogue/labels/choices, old checkpoints and replay evidence
 -- remain unchanged; Board runtime authority and all14 Board tables untouched.
END $presence_retire$;
"""


def m071_pins():
    # Independently measured from exact isolated paired recovery run 52766515963.
    # No operator input, runtime self-measurement or fixture-only pin fallback.
    return {'schema':71,'voice':VOICE_M069_CATALOG_PIN,
            'presence':'86adf2faa62555a77d7671dc7d62b05257359ac11ce77529dd49b7be2ec24675',
            'board':'41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01'}


def m071_query(sql, snapshot=None, public=False):
    # Use same exported snapshot as pg_dump when creating. Query source is
    # embedded fixed reviewed SQL, never operator-supplied SQL. A snapshot ID
    # originates from PostgreSQL but is nevertheless bounded before interpolation.
    sql='\n'.join(line for line in sql.splitlines() if line.strip() not in ('BEGIN READ ONLY;','COMMIT;','SET LOCAL search_path=pg_catalog;'))
    command='BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;\n'
    if snapshot is not None:
        require(isinstance(snapshot,str) and re.fullmatch(r'[0-9A-Fa-f]{8}-[0-9A-Fa-f]{8}-[0-9]{1,10}',snapshot),'invalid exported snapshot')
        command+="SET TRANSACTION SNAPSHOT '"+snapshot+"';\n"
    command+='SET LOCAL search_path='+('public,pg_catalog' if public else 'pg_catalog')+';\n'+sql+'\nCOMMIT;'
    return subprocess.check_output(common.PSQL+['-c',command],text=True,encoding='utf-8',stderr=subprocess.DEVNULL).strip()


def verify_m071_catalog(snapshot=None, acl=True):
    pins=m071_pins()
    require(m071_query("SELECT current_database()='phara' AND current_user='phara' AND session_user='phara' AND (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)=ARRAY(SELECT generate_series(1,71)) AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND NOT rolsuper AND NOT rolcreaterole AND NOT rolcreatedb AND NOT rolreplication AND NOT rolbypassrls)",snapshot)=='t','M071 exact schema/owner context mismatch')
    require(m071_query(VOICE_M069_CATALOG_QUERY,snapshot,public=True)==pins['voice'] and
            m071_query(M071_PRESENCE_CATALOG,snapshot)==pins['presence'] and
            m071_query(M071_BOARD_CATALOG,snapshot)==pins['board'],'M071 canonical catalog mismatch')
    if acl:
        require(m071_query(M071_RANK_ACL,snapshot)=='t' and
                m071_query(M071_VOICE_ACL,snapshot,public=True)=='t' and m071_query(M071_PRESENCE_ACL,snapshot)=='t' and
                m071_query(M071_BOARD_ACL,snapshot)=='t','M071 exact owner ACL mismatch')


def verify_m071_dump_inventory(path):
    # PostgreSQL custom archive TOC is catalog metadata, never emitted in logs.
    raw=subprocess.check_output(['pg_restore','--list',str(path)],text=True,encoding='utf-8',stderr=subprocess.DEVNULL)
    require(len(raw)<=4*1024*1024,'M071 archive inventory exceeds bound')
    tables=re.findall(r'^\d+; \d+ \d+ TABLE public ([a-z0-9_]+) [^\r\n]+$',raw,re.M)
    data=re.findall(r'^\d+; \d+ \d+ TABLE DATA public ([a-z0-9_]+) [^\r\n]+$',raw,re.M)
    require(all(tables.count(t)==1 and data.count(t)==0 for t in M071_VOLATILE) and
            all(tables.count(t)==1 and data.count(t)==1 for t in M071_DURABLE),
            'M071 exact durable/volatile archive inventory mismatch')


def m071_dump_snapshot(destination):
    # Preserve old helper's exported snapshot and attachment inventory. Only
    # target71 uses explicit fixed table-data exclusions; prior schemas use the
    # original dump path byte-for-byte, never this wrapper.
    schema=shared.query('SELECT max(version) FROM phara_schema_migrations')
    if schema not in ('71','72','73','74','75'):
        require(schema.isdecimal() and 49<=int(schema)<=69,'M071 partial or future schema refused')
        snapshot,images=common.dump_snapshot(destination)
        require(type(snapshot.get('schema')) is int and 49<=snapshot['schema']<=69 and str(snapshot['schema'])==schema,'workspace schema changed during capture')
        return snapshot,images
    m071_pins()
    with common.process(common.PSQL,stdin=subprocess.PIPE,stdout=subprocess.PIPE,text=True,encoding='utf-8') as child:
        child.stdin.write(common.SNAPSHOT);child.stdin.flush()
        first=child.stdout.readline();require(first,'could not export PostgreSQL snapshot')
        snapshot=json.loads(first);require(snapshot.get('schema')==int(schema),'workspace target changed inside snapshot')
        snapshot_id=snapshot.get('snapshot');(verify_m075_catalog if schema=='75' else verify_m074_catalog if schema=='74' else verify_m073_catalog if schema=='73' else verify_m072_catalog if schema=='72' else verify_m071_catalog)(snapshot_id)
        images=[]
        for line in child.stdout:
            if line.strip()=='PHARA_SNAPSHOT_END':break
            image=json.loads(line)
            require(common.IMAGE_ID.fullmatch(image['id']) and type(image['size']) is int and image['size']>=0,'invalid attachment metadata')
            images.append(image)
        else:raise common.BackupError('PostgreSQL attachment inventory is incomplete')
        subprocess.run(['pg_dump','--no-password','--format=custom','--no-owner','--no-privileges',
                        '--snapshot='+snapshot.pop('snapshot'),*('--exclude-table-data=public.'+t for t in (M072_VOLATILE if schema in ('72','73','74','75') else M071_VOLATILE)),
                        '--file='+str(destination)],check=True)
        (verify_m075_dump_inventory if schema=='75' else verify_m074_dump_inventory if schema=='74' else verify_m073_dump_inventory if schema=='73' else verify_m072_dump_inventory if schema=='72' else verify_m071_dump_inventory)(destination)
        child.stdin.write('ROLLBACK;\n\\q\n');child.stdin.close();common.checked(child,'PostgreSQL snapshot')
    return snapshot,images


def restore_m071_acl():
    # Verify exact independently measured shape before any ACL/retirement write.
    # M069 body is retained except its three exact ledger predicates. It still
    # verifies original M066 body/rank/voice catalog and terminal-revoke rules.
    verify_m071_catalog(acl=False)
    sql=VOICE_M069_RESTORE
    for old,new,count in (('expected <> 69','expected <> 71',1),('::integer <> 69','::integer <> 71',2),
                          ('migrations)<>69','migrations)<>71',1),('generate_series(1,69)','generate_series(1,71)',1)):
        require(sql.count(old)==count,'M069 exact restore predecessor changed')
        sql=sql.replace(old,new)
    sql+="\nSELECT set_config('phara.board_m071_restore_review','isolated-m071-recovery-only',true);\n"+M071_BOARD_RESTORE+M071_RETIRE
    subprocess.run(common.PSQL+['--dbname=phara','--single-transaction','--set=workspace_schema=71','--file=-'],
                   input=sql.encode('utf-8'),check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
    verify_m071_catalog()

def verify_voice_m069_capture(schema):
    require_reviewed_restore_schema(schema)
    if schema==75:
        verify_m075_catalog()
    elif schema==74:
        verify_m074_catalog()
    elif schema==73:
        verify_m073_catalog()
    elif schema==72:
        verify_m072_catalog()
    elif schema==71:
        verify_m071_catalog()
    elif schema==69:
        require(shared.query(VOICE_M069_CATALOG_QUERY)==VOICE_M069_CATALOG_PIN and shared.query(VOICE_M069_OWNER_ACL_QUERY)=="t",
                "workspace M069 capture catalog or owner ACL mismatch")

def require_reviewed_restore_schema(schema):
    if type(schema) is int and schema in (72,73,74,75):
        return
    if type(schema) is int and schema==71:
        m071_pins();return
    require(type(schema) is int and (49<=schema<=MAX_REVIEWED_RESTORE_SCHEMA or schema==69),
            'workspace restore schema ACL policy is not reviewed')


def restore_known_acl(schema):
    require_reviewed_restore_schema(schema)
    if schema==75:
        restore_m075_acl();return
    if schema==74:
        restore_m074_acl();return
    if schema==73:
        restore_m073_acl();return
    if schema==72:
        restore_m072_acl();return
    if schema==71:
        restore_m071_acl();return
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
        if record['schema']==75:verify_m075_dump_inventory(stage/common.DATABASE)
        elif record['schema']==74:verify_m074_dump_inventory(stage/common.DATABASE)
        elif record['schema']==73:verify_m073_dump_inventory(stage/common.DATABASE)
        elif record['schema']==72:verify_m072_dump_inventory(stage/common.DATABASE)
        elif record['schema']==71:verify_m071_dump_inventory(stage/common.DATABASE)
        else:subprocess.run(['pg_restore','--list',str(stage/common.DATABASE)],check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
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



M072_PIN="31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02"
M072_VOLATILE=('phara_presence_review_activity', 'phara_presence_review_app_socket_bindings', 'phara_presence_review_connection_handles', 'phara_presence_review_leases')
M072_DURABLE=('phara_draft_notification_quiet_policy', 'phara_draft_notification_quiet_preferences', 'phara_draft_quiet_durable_permits', 'phara_draft_quiet_fence_context', 'phara_draft_quiet_fence_outbox', 'phara_draft_quiet_fence_receipt_nonces', 'phara_draft_quiet_fence_recipient', 'phara_draft_quiet_step_up_actions', 'phara_presence_review_app_presentations', 'phara_presence_review_catalog', 'phara_presence_review_catalog_actions', 'phara_presence_review_channel_audience_nonces', 'phara_presence_review_checkpoint', 'phara_presence_review_choices', 'phara_presence_review_direct_budget', 'phara_presence_review_direct_requests', 'phara_presence_review_effective_global', 'phara_presence_review_effective_permits', 'phara_presence_review_effective_recipient', 'phara_presence_review_epoch', 'phara_presence_review_fences', 'phara_presence_review_notification_permits', 'phara_presence_review_notification_policy', 'phara_presence_review_notification_policy_actions', 'phara_presence_review_notification_pref_fences', 'phara_presence_review_notification_preferences', 'phara_presence_review_templates')
M072_CATALOG='BEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\nWITH names(name,persistence) AS (VALUES (\'phara_draft_notification_quiet_policy\',\'p\'),(\'phara_draft_notification_quiet_preferences\',\'p\'),(\'phara_draft_quiet_durable_permits\',\'p\'),(\'phara_draft_quiet_fence_context\',\'p\'),(\'phara_draft_quiet_fence_outbox\',\'p\'),(\'phara_draft_quiet_fence_receipt_nonces\',\'p\'),(\'phara_draft_quiet_fence_recipient\',\'p\'),(\'phara_draft_quiet_step_up_actions\',\'p\'),(\'phara_presence_review_app_presentations\',\'p\'),(\'phara_presence_review_catalog\',\'p\'),(\'phara_presence_review_catalog_actions\',\'p\'),(\'phara_presence_review_channel_audience_nonces\',\'p\'),(\'phara_presence_review_checkpoint\',\'p\'),(\'phara_presence_review_choices\',\'p\'),(\'phara_presence_review_direct_budget\',\'p\'),(\'phara_presence_review_direct_requests\',\'p\'),(\'phara_presence_review_effective_global\',\'p\'),(\'phara_presence_review_effective_permits\',\'p\'),(\'phara_presence_review_effective_recipient\',\'p\'),(\'phara_presence_review_epoch\',\'p\'),(\'phara_presence_review_fences\',\'p\'),(\'phara_presence_review_notification_permits\',\'p\'),(\'phara_presence_review_notification_policy\',\'p\'),(\'phara_presence_review_notification_policy_actions\',\'p\'),(\'phara_presence_review_notification_pref_fences\',\'p\'),(\'phara_presence_review_notification_preferences\',\'p\'),(\'phara_presence_review_templates\',\'p\'),(\'phara_presence_review_activity\',\'u\'),(\'phara_presence_review_app_socket_bindings\',\'u\'),(\'phara_presence_review_connection_handles\',\'u\'),(\'phara_presence_review_leases\',\'u\')),\n rel AS (SELECT c.*,e.persistence FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace JOIN names e ON e.name=c.relname WHERE n.nspname=\'public\'),\n idx AS (SELECT i.* FROM pg_index i JOIN rel r ON r.oid=i.indrelid),\n entries AS (\n SELECT jsonb_build_array(\'table\',relname,relkind,relpersistence,relrowsecurity,relforcerowsecurity,relispartition)::text line FROM rel\n UNION ALL SELECT jsonb_build_array(\'column\',r.relname,a.attnum,a.attname,format_type(a.atttypid,a.atttypmod),a.attnotnull,a.attidentity,a.attgenerated,coalesce(a.attcollation::regcollation::text,\'\'),coalesce(pg_get_expr(d.adbin,d.adrelid),\'\'))::text FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum WHERE a.attnum>0 AND NOT a.attisdropped\n UNION ALL SELECT jsonb_build_array(\'constraint\',r.relname,k.conname,k.convalidated,k.condeferrable,k.condeferred,k.connoinherit,pg_get_constraintdef(k.oid,false))::text FROM rel r JOIN pg_constraint k ON k.conrelid=r.oid\n UNION ALL SELECT jsonb_build_array(\'index\',r.relname,i.indisvalid,i.indisready,i.indislive,i.indisunique,i.indisprimary,i.indisexclusion,pg_get_indexdef(i.indexrelid))::text FROM rel r JOIN idx i ON i.indrelid=r.oid),\n exact AS (SELECT current_database()=\'phara\' AND current_user=\'phara\' AND current_user=session_user\n AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND oid<>10 AND rolcanlogin AND NOT(rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls))\n AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member=current_user::regrole OR roleid=current_user::regrole)\n AND EXISTS(SELECT 1 FROM pg_roles WHERE oid=10 AND rolcanlogin AND rolsuper AND rolname<>current_user)\n AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba=\'phara\'::regrole)\n AND (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)=ARRAY(SELECT generate_series(1,72))\n AND EXISTS(SELECT 1 FROM public.phara_platform_config WHERE singleton AND server_scope<>\'00000000-0000-0000-0000-000000000000\'::uuid)\n AND (SELECT count(*) FROM rel)=31\n AND NOT EXISTS(SELECT 1 FROM rel WHERE relkind<>\'r\' OR relpersistence::text<>persistence OR relowner<>current_user::regrole OR relrowsecurity OR relforcerowsecurity OR relispartition)\n AND NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=\'public\' AND (starts_with(c.relname,\'phara_presence_review_\') OR starts_with(c.relname,\'phara_draft_quiet_\') OR starts_with(c.relname,\'phara_draft_notification_quiet_\')) AND c.oid NOT IN(SELECT oid FROM rel) AND c.oid NOT IN(SELECT indexrelid FROM idx))\n AND NOT EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname=\'public\' AND (starts_with(p.proname,\'phara_presence_review_\') OR starts_with(p.proname,\'phara_draft_quiet_\') OR starts_with(p.proname,\'phara_draft_notification_quiet_\')))\n AND NOT EXISTS(SELECT 1 FROM pg_trigger t JOIN rel r ON r.oid=t.tgrelid WHERE NOT t.tgisinternal OR t.tgenabled<>\'O\')\n AND NOT EXISTS(SELECT 1 FROM pg_policy p JOIN rel r ON r.oid=p.polrelid)\n AND NOT EXISTS(SELECT 1 FROM pg_rewrite w JOIN rel r ON r.oid=w.ev_class)\n AND NOT EXISTS(SELECT 1 FROM pg_constraint k JOIN rel r ON r.oid=k.conrelid WHERE NOT k.convalidated)\n AND NOT EXISTS(SELECT 1 FROM idx WHERE NOT indisvalid OR NOT indisready OR NOT indislive)\n AND NOT EXISTS(SELECT 1 FROM rel r WHERE NOT EXISTS(SELECT 1 FROM pg_constraint k WHERE k.conrelid=r.oid AND k.contype=\'p\'))\n AND NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a WHERE d.defaclrole=current_user::regrole AND d.defaclobjtype=\'r\' AND d.defaclnamespace IN(0,(SELECT oid FROM pg_namespace WHERE nspname=\'public\')) AND (a.grantee<>d.defaclrole OR a.grantor<>d.defaclrole))\n AND NOT EXISTS(SELECT 1 FROM rel r CROSS JOIN LATERAL aclexplode(COALESCE(r.relacl,acldefault(\'r\',r.relowner))) a WHERE a.grantee<>r.relowner OR a.grantor<>r.relowner)\n AND NOT EXISTS(SELECT 1 FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid WHERE a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL)\n AND NOT EXISTS(SELECT 1 FROM rel r CROSS JOIN pg_roles candidate WHERE candidate.rolcanlogin AND NOT candidate.rolsuper AND candidate.oid<>r.relowner AND (pg_has_role(candidate.oid,r.relowner,\'MEMBER\') OR has_table_privilege(candidate.oid,r.oid,\'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER\') OR has_any_column_privilege(candidate.oid,r.oid,\'SELECT,INSERT,UPDATE,REFERENCES\'))) AS ok)\n SELECT CASE WHEN (SELECT ok FROM exact) THEN encode(sha256(convert_to(string_agg(line,chr(10) ORDER BY line COLLATE "C"),\'UTF8\')),\'hex\') ELSE \'refused\' END FROM entries;\nCOMMIT;\n'
M072_VOICE_ACL="-- Read-only canonical voice owner ACL admission. Exact tables, owner and\n-- default/column/effective role ACL, no grants or catalog mutation.\nWITH owner AS (SELECT oid FROM pg_roles WHERE rolname=current_user),\n rel AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace\n WHERE n.nspname='public' AND c.relname IN ('phara_draft_voice_canary_owner_actions','phara_draft_voice_supervised_device_diagnostics','phara_draft_voice_runtime_bindings'))\nSELECT current_schema()='public' AND current_user=session_user AND\n (SELECT count(*) FROM owner)=1 AND EXISTS(SELECT 1 FROM pg_database d,owner o WHERE d.datname=current_database() AND d.datdba=o.oid) AND\n (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)=ARRAY(SELECT generate_series(1,72)) AND\n (SELECT count(*) FROM rel)=3 AND\n (SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind='r' AND c.relname LIKE 'phara_draft_voice_%')=3 AND\n NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a,owner o WHERE d.defaclrole=o.oid AND d.defaclobjtype='r' AND d.defaclnamespace IN(0,(SELECT oid FROM pg_namespace WHERE nspname='public')) AND (a.grantee<>o.oid OR a.grantor<>o.oid)) AND\n NOT EXISTS(SELECT 1 FROM rel r,owner o WHERE r.relkind<>'r' OR r.relpersistence<>'p' OR r.relowner<>o.oid OR r.relrowsecurity OR r.relforcerowsecurity OR r.relispartition OR EXISTS(SELECT 1 FROM pg_inherits h WHERE h.inhrelid=r.oid OR h.inhparent=r.oid) OR EXISTS(SELECT 1 FROM aclexplode(coalesce(r.relacl,acldefault('r',r.relowner))) a WHERE a.grantee<>o.oid OR a.grantor<>o.oid) OR EXISTS(SELECT 1 FROM pg_attribute a WHERE a.attrelid=r.oid AND a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL) OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid AND (pg_has_role(u.oid,o.oid,'MEMBER') OR has_table_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER') OR has_any_column_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,REFERENCES'))) OR EXISTS(SELECT 1 FROM pg_trigger t WHERE t.tgrelid=r.oid AND (NOT t.tgisinternal OR t.tgenabled<>'O')));\n"
M072_RANK_ACL="BEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\nSET LOCAL phara.restore_acl_expected_schema='72';\nDO $acl$\nDECLARE\n    expected integer := current_setting('phara.restore_acl_expected_schema')::integer;\n    owner_oid oid;\nBEGIN\n    SELECT oid INTO owner_oid FROM pg_roles WHERE rolname='phara';\n    IF current_database()<>'phara' OR current_user<>'phara' OR session_user<>'phara'\n       OR owner_oid IS NULL OR NOT EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba=owner_oid)\n       OR expected <> 72\n       OR (SELECT max(version) FROM public.phara_schema_migrations) IS DISTINCT FROM expected THEN\n        RAISE EXCEPTION 'workspace restore ACL context mismatch';\n    END IF;\nEND $acl$;\nDO $acl$\nDECLARE\n    fn pg_proc%ROWTYPE;\n    owner_oid oid;\n    account_oid oid;\n    activated_attnum smallint;\nBEGIN\n    IF current_setting('phara.restore_acl_expected_schema')::integer <> 72\n       OR (SELECT count(*) FROM pg_proc WHERE proname='phara_account_deactivation_revoke')<>1 THEN\n        RAISE EXCEPTION 'workspace restore M066 function set mismatch';\n    END IF;\n    SELECT oid INTO STRICT owner_oid FROM pg_roles WHERE rolname='phara';\n    SELECT p.* INTO fn FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace\n        WHERE n.nspname='public' AND p.proname='phara_account_deactivation_revoke' AND p.pronargs=0;\n    IF NOT FOUND OR fn.proowner<>owner_oid OR fn.prokind<>'f' OR fn.prorettype<>'pg_catalog.trigger'::regtype\n       OR fn.proretset OR fn.prosecdef OR fn.proleakproof OR fn.proisstrict OR fn.provolatile<>'v' OR fn.proparallel<>'u'\n       OR fn.proconfig IS NOT NULL OR fn.provariadic<>0 OR fn.proallargtypes IS NOT NULL OR fn.proargmodes IS NOT NULL\n       OR fn.prolang<>(SELECT oid FROM pg_language WHERE lanname='plpgsql')\n       OR encode(sha256(convert_to(fn.prosrc,'UTF8')),'hex')<>'a8746f1caa9dd6212fe24aace2c1669b41aebdd650f1795c181c501028b5fcdd' THEN\n        RAISE EXCEPTION 'workspace restore M066 function metadata mismatch';\n    END IF;\n    SELECT c.oid INTO account_oid FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace\n        WHERE n.nspname='public' AND c.relname='phara_accounts' AND c.relkind='r' AND c.relowner=owner_oid;\n    SELECT attnum INTO activated_attnum FROM pg_attribute WHERE attrelid=account_oid AND attname='activated_at' AND NOT attisdropped;\n    IF account_oid IS NULL OR activated_attnum IS NULL\n       OR (SELECT count(*) FROM pg_trigger WHERE tgname='phara_account_deactivation_revoke' OR tgfoid=fn.oid)<>1\n       OR NOT EXISTS(SELECT 1 FROM pg_trigger WHERE tgname='phara_account_deactivation_revoke' AND tgfoid=fn.oid\n          AND tgrelid=account_oid AND tgtype=17 AND tgattr::text=activated_attnum::text AND tgqual IS NOT NULL\n          AND tgenabled='O' AND NOT tgisinternal AND tgnargs=0 AND tgconstraint=0 AND NOT tgdeferrable AND NOT tginitdeferred) THEN\n        RAISE EXCEPTION 'workspace restore M066 trigger metadata mismatch';\n    END IF;\n    IF EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a\n            WHERE a.grantor<>owner_oid OR a.grantee NOT IN (0,owner_oid) OR a.privilege_type<>'EXECUTE' OR (a.grantee=0 AND a.is_grantable))\n       OR NOT EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a\n            WHERE a.grantee=owner_oid AND a.privilege_type='EXECUTE') THEN\n        RAISE EXCEPTION 'workspace restore M066 unexpected function ACL';\n    END IF;\nEND $acl$;\nDO $acl$\nBEGIN\n    IF (SELECT count(*) FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a\n         WHERE p.oid='public.phara_account_deactivation_revoke()'::regprocedure AND a.grantee=p.proowner\n           AND a.grantor=p.proowner AND a.privilege_type='EXECUTE')<>1\n       OR EXISTS(SELECT 1 FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a\n         WHERE p.oid='public.phara_account_deactivation_revoke()'::regprocedure AND (a.grantee<>p.proowner OR a.grantor<>p.proowner OR a.privilege_type<>'EXECUTE')) THEN\n        RAISE EXCEPTION 'workspace restore M066 ACL postcondition mismatch';\n    END IF;\nEND $acl$;\n-- Read-only production admission: exact proven rank ACL/metadata checks, no privilege changes.\nDO $rank_acl$\nDECLARE\n  owner_oid oid := current_user::regrole; expected record; fn pg_proc%ROWTYPE; relation pg_class%ROWTYPE; tr pg_trigger%ROWTYPE;\n  rank_fn_oids oid[] := ARRAY[]::oid[]; trigger_columns text;\nBEGIN\n  IF session_user<>current_user OR NOT EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba=owner_oid)\n     OR (SELECT count(*) FROM public.phara_schema_migrations)<>72\n     OR (SELECT max(version) FROM public.phara_schema_migrations)<>72\n     OR EXISTS(SELECT 1 FROM generate_series(1,72) n WHERE NOT EXISTS(SELECT 1 FROM public.phara_schema_migrations m WHERE m.version=n)) THEN\n    RAISE EXCEPTION 'rank schema68 ACL context mismatch';\n  END IF;\n  FOR expected IN SELECT * FROM (VALUES\n    ('phara_rank_rail_visible','public.phara_rank_rail_visible(text[])','text[]','sql','i',true,'2c23b6dc6aee5bb7b4abeeb36e86d7bcf62a8f63ea072ab4d4d4ffdf55ed2885'),\n    ('phara_rank_rail_revision','public.phara_rank_rail_revision()','trigger','plpgsql','v',false,'a829e17a0d62ad14afafd47778fa41a23396d34f279cdc6db559f43267781096'),\n    ('phara_rank_tree_sync','public.phara_rank_tree_sync()','trigger','plpgsql','v',false,'da643052c84d8187d0921658b11fbc50c3df98167d5b91ba1639325180bd5ac0'),\n    ('phara_rank_kanban_status','public.phara_rank_kanban_status()','trigger','plpgsql','v',false,'1764a761f1f852c95cd8e75dd844a9ffe3b7e31f394a0271462c3003938ef2c7'),\n    ('phara_rank_kanban_sync','public.phara_rank_kanban_sync()','trigger','plpgsql','v',false,'30f09b6ff8c2c5c40d8a1c6880249e3f14fc61819eb23af0ff3bfe9bb9b01b35')\n   ) AS e(name,signature,result_type,language,volatility,is_strict,body_hash)\n  LOOP\n    SELECT p.* INTO fn FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace\n      WHERE p.oid=to_regprocedure(expected.signature) AND n.nspname='public';\n    IF NOT FOUND OR (SELECT count(*) FROM pg_proc WHERE proname=expected.name)<>1\n      OR fn.proowner<>owner_oid OR fn.prokind<>'f' OR fn.prorettype<>to_regtype('pg_catalog.'||expected.result_type)\n      OR fn.proretset OR fn.prosecdef OR fn.proleakproof OR fn.proisstrict<>expected.is_strict\n      OR fn.provolatile::text<>expected.volatility OR fn.proparallel<>'u'\n      OR fn.proconfig IS DISTINCT FROM ARRAY['search_path=pg_catalog, public']::text[]\n      OR fn.provariadic<>0 OR fn.proallargtypes IS NOT NULL OR fn.proargmodes IS NOT NULL\n      OR fn.prolang<>(SELECT oid FROM pg_language WHERE lanname=expected.language)\n      OR encode(sha256(convert_to(fn.prosrc,'UTF8')),'hex')<>expected.body_hash THEN\n      RAISE EXCEPTION 'rank schema68 function metadata mismatch';\n    END IF;\n    IF EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a\n       WHERE a.grantor<>owner_oid OR a.grantee NOT IN(0,owner_oid) OR a.privilege_type<>'EXECUTE' OR (a.grantee=0 AND a.is_grantable))\n       OR NOT EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a WHERE a.grantee=owner_oid AND a.privilege_type='EXECUTE') THEN\n      RAISE EXCEPTION 'rank schema68 unexpected function ACL';\n    END IF;\n    rank_fn_oids:=array_append(rank_fn_oids,fn.oid);\n  END LOOP;\n  IF (SELECT count(*) FROM pg_proc WHERE left(proname,11)='phara_rank_')<>5 THEN RAISE EXCEPTION 'rank schema68 function set mismatch'; END IF;\n  FOR expected IN SELECT * FROM (VALUES\n    ('phara_rank_rail_revision','phara_navigation_preferences','public.phara_rank_rail_revision()',19,''),\n    ('phara_rank_tree_folder','phara_folders','public.phara_rank_tree_sync()',21,'parent_id,parent_document_id'),\n    ('phara_rank_tree_document','phara_documents','public.phara_rank_tree_sync()',21,'folder_id,parent_document_id'),\n    ('phara_rank_kanban_status','phara_task_statuses','public.phara_rank_kanban_status()',5,''),\n    ('phara_rank_kanban_task','phara_tasks','public.phara_rank_kanban_sync()',29,'status_id,archived')\n   ) AS e(name,table_name,signature,trigger_type,columns)\n  LOOP\n    SELECT t.* INTO tr FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid JOIN pg_namespace n ON n.oid=c.relnamespace\n       WHERE t.tgname=expected.name AND c.relname=expected.table_name AND c.relowner=owner_oid AND n.nspname='public';\n    IF NOT FOUND OR (SELECT count(*) FROM pg_trigger WHERE tgname=expected.name)<>1\n      OR tr.tgfoid<>to_regprocedure(expected.signature) OR tr.tgtype<>expected.trigger_type OR tr.tgenabled<>'O'\n      OR tr.tgisinternal OR tr.tgnargs<>0 OR tr.tgconstraint<>0 OR tr.tgdeferrable OR tr.tginitdeferred OR tr.tgqual IS NOT NULL\n      OR tr.tgoldtable IS NOT NULL OR tr.tgnewtable IS NOT NULL THEN RAISE EXCEPTION 'rank schema68 trigger metadata mismatch'; END IF;\n    SELECT coalesce(string_agg(a.attname,',' ORDER BY x.ord),'') INTO trigger_columns FROM unnest(string_to_array(tr.tgattr::text,' ')::smallint[]) WITH ORDINALITY AS x(attnum,ord)\n      JOIN pg_attribute a ON a.attrelid=tr.tgrelid AND a.attnum=x.attnum AND NOT a.attisdropped;\n    IF trigger_columns<>expected.columns THEN RAISE EXCEPTION 'rank schema68 trigger columns mismatch'; END IF;\n  END LOOP;\n  IF (SELECT count(*) FROM pg_trigger WHERE tgfoid=ANY(rank_fn_oids) OR left(tgname,11)='phara_rank_')<>5 THEN RAISE EXCEPTION 'rank schema68 trigger set mismatch'; END IF;\n  FOR expected IN SELECT unnest(ARRAY['phara_tree_rank','phara_kanban_rank','phara_kanban_rank_bucket','phara_navigation_preferences']) AS name LOOP\n    SELECT c.* INTO relation FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=expected.name;\n    IF NOT FOUND OR relation.relowner<>owner_oid OR relation.relkind<>'r' OR relation.relpersistence<>'p' OR relation.relrowsecurity OR relation.relforcerowsecurity\n      OR EXISTS(SELECT 1 FROM aclexplode(coalesce(relation.relacl,acldefault('r',relation.relowner))) a WHERE a.grantee<>owner_oid OR a.grantor<>owner_oid)\n      OR EXISTS(SELECT 1 FROM pg_attribute WHERE attrelid=relation.oid AND attnum>0 AND NOT attisdropped AND attacl IS NOT NULL) THEN\n      RAISE EXCEPTION 'rank schema68 relation ACL mismatch'; END IF;\n  END LOOP;\n  IF (SELECT count(*) FROM pg_attribute WHERE attrelid='public.phara_navigation_preferences'::regclass AND attname IN('tab_order','tabs_version') AND NOT attisdropped AND attnotnull AND ((attname='tab_order' AND atttypid='pg_catalog.text[]'::regtype) OR (attname='tabs_version' AND atttypid='pg_catalog.int8'::regtype)))<>2 THEN RAISE EXCEPTION 'rank schema68 rail column mismatch'; END IF;\n  IF (SELECT count(*) FROM pg_attribute WHERE attrelid='public.phara_tree_rank'::regclass AND attnum>0 AND NOT attisdropped)<>10\n    OR (SELECT count(*) FROM pg_attribute WHERE attrelid='public.phara_tree_rank'::regclass AND attname IN('node_kind','node_id','parent_kind','parent_id') AND attgenerated='s' AND NOT attisdropped)<>4\n    OR (SELECT count(*) FROM pg_attribute WHERE attrelid='public.phara_kanban_rank'::regclass AND attnum>0 AND NOT attisdropped AND attnotnull AND atttypid='pg_catalog.int8'::regtype AND attname IN('space_id','status_id','task_id','rank'))<>4\n    OR (SELECT count(*) FROM pg_attribute WHERE attrelid='public.phara_kanban_rank_bucket'::regclass AND attnum>0 AND NOT attisdropped AND attnotnull AND atttypid='pg_catalog.int8'::regtype AND attname IN('space_id','status_id','revision'))<>3 THEN RAISE EXCEPTION 'rank schema68 table column mismatch'; END IF;\nEND $rank_acl$;\nDO $rank_acl$\nBEGIN\n  IF (SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a\n      WHERE n.nspname='public' AND left(p.proname,11)='phara_rank_' AND a.grantee=p.proowner AND a.grantor=p.proowner AND a.privilege_type='EXECUTE')<>5\n      OR EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a\n      WHERE n.nspname='public' AND left(p.proname,11)='phara_rank_' AND (a.grantee<>p.proowner OR a.grantor<>p.proowner OR a.privilege_type<>'EXECUTE')) THEN\n      RAISE EXCEPTION 'rank schema68 ACL postcondition mismatch'; END IF;\nEND $rank_acl$;\nSELECT true;\nCOMMIT;\n"
M072_BOARD_ACL="BEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\n-- REVIEW ONLY. Current owner, exact ledger70 before M071 append or 72 after.\n-- Parameter $1 must be expected exact ledger (70 or 72); no generic newer admission.\n-- Run with SET LOCAL search_path=pg_catalog; separate exact catalog pin mandatory.\nWITH owner AS (\n SELECT oid FROM pg_roles WHERE rolname=current_user AND NOT rolsuper AND NOT rolcreaterole\n   AND NOT rolcreatedb AND NOT rolreplication AND NOT rolbypassrls\n ),\n rel AS (\n SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace\n WHERE n.nspname='public' AND c.relname IN (\n 'phara_board_policy','phara_visual_boards','phara_board_objects','phara_board_references',\n 'phara_board_operations','phara_board_operation_targets','phara_board_labels','phara_board_lines',\n 'phara_board_policy_history','phara_board_comment_state','phara_board_comment_threads',\n 'phara_board_comment_commands','phara_board_comment_messages','phara_board_runtime_authority')\n ),\n fn AS (\n SELECT p.* FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace\n WHERE n.nspname='public' AND p.proname IN ('phara_board_claim_sequence','phara_board_require_receipt_targets',\n 'phara_board_presentation_guard','phara_board_policy_history_immutable',\n 'phara_board_runtime_epoch_monotonic','phara_board_require_runtime_authority')\n ),\n domain_type AS (\n SELECT t.* FROM pg_type t JOIN pg_namespace n ON n.oid=t.typnamespace\n WHERE n.nspname='public' AND t.typname='phara_board_uuid' AND t.typtype='d'\n )\nSELECT current_setting('search_path')='pg_catalog' AND current_user=session_user\n AND 72 IN(72)\n AND (SELECT count(*) FROM owner)=1\n AND EXISTS(SELECT 1 FROM pg_database d,owner o WHERE d.datname=current_database() AND d.datdba=o.oid)\n AND (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)\n     =ARRAY(SELECT generate_series(1,72))\n AND (SELECT count(*) FROM rel)=14 AND (SELECT count(*) FROM fn)=6 AND (SELECT count(*) FROM domain_type)=1\n AND NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a,owner o\n       WHERE d.defaclrole=o.oid AND d.defaclobjtype='r'\n         AND d.defaclnamespace IN(0,(SELECT oid FROM pg_namespace WHERE nspname='public'))\n         AND (a.grantee<>o.oid OR a.grantor<>o.oid))\n AND NOT EXISTS(SELECT 1 FROM rel r,owner o WHERE r.relkind<>'r' OR r.relpersistence<>'p' OR r.relowner<>o.oid\n   OR r.relrowsecurity OR r.relforcerowsecurity OR r.relispartition\n   OR EXISTS(SELECT 1 FROM pg_inherits h WHERE h.inhrelid=r.oid OR h.inhparent=r.oid)\n   OR EXISTS(SELECT 1 FROM aclexplode(coalesce(r.relacl,acldefault('r',r.relowner))) a WHERE a.grantee<>o.oid OR a.grantor<>o.oid)\n   OR EXISTS(SELECT 1 FROM pg_attribute c CROSS JOIN LATERAL aclexplode(c.attacl) a\n       WHERE c.attrelid=r.oid AND c.attnum>0 AND NOT c.attisdropped AND (a.grantee<>o.oid OR a.grantor<>o.oid))\n   OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid\n       AND (pg_has_role(u.oid,o.oid,'MEMBER') OR has_table_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')\n        OR has_any_column_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,REFERENCES'))))\n AND NOT EXISTS(SELECT 1 FROM fn f,owner o WHERE f.proowner<>o.oid OR f.pronargs<>0 OR f.prokind<>'f'\n   OR f.prorettype<>'pg_catalog.trigger'::regtype OR f.prosecdef OR f.prolang<>(SELECT oid FROM pg_language WHERE lanname='plpgsql')\n   OR cardinality(f.proconfig) IS DISTINCT FROM 1 OR replace(f.proconfig[1],' ','') IS DISTINCT FROM 'search_path=public,pg_catalog'\n   OR EXISTS(SELECT 1 FROM aclexplode(coalesce(f.proacl,acldefault('f',f.proowner))) a\n       WHERE a.grantee<>o.oid OR a.grantor<>o.oid OR a.privilege_type<>'EXECUTE')\n   OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid\n       AND (pg_has_role(u.oid,o.oid,'MEMBER') OR has_function_privilege(u.oid,f.oid,'EXECUTE'))))\n -- The exact reviewed domain retains PostgreSQL default PUBLIC USAGE;\n -- usage of the type is not access to Board data. No foreign named grants.\n AND NOT EXISTS(SELECT 1 FROM domain_type t,owner o WHERE t.typowner<>o.oid\n   OR EXISTS(SELECT 1 FROM aclexplode(coalesce(t.typacl,acldefault('T',t.typowner))) a\n       WHERE a.grantor<>o.oid OR a.grantee NOT IN(0,o.oid) OR a.privilege_type<>'USAGE'\n         OR (a.grantee=0 AND a.is_grantable)));\nCOMMIT;\n"
M072_RETIRE="SET LOCAL search_path=pg_catalog;\n-- Fixed synthetic scope. The same fresh synthetic incarnation is supplied to\n-- both independently restored targets by the paired fixture, not learned from an event.\nDO $$\nDECLARE old_epoch uuid; fresh_epoch uuid:=gen_random_uuid(); current_scope uuid; n bigint;\nBEGIN\n SELECT server_scope INTO STRICT current_scope FROM public.phara_platform_config WHERE singleton;\n IF current_scope='00000000-0000-0000-0000-000000000000' THEN RAISE EXCEPTION 'restored owner scope unavailable'; END IF;\n IF current_database()<>'phara' OR current_user<>'phara' OR session_user<>'phara'\n OR (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations) IS DISTINCT FROM ARRAY(SELECT generate_series(1,72))\n OR NOT EXISTS(SELECT 1 FROM public.phara_platform_config WHERE singleton AND server_scope=current_scope) THEN RAISE EXCEPTION 'exact recovery target mismatch'; END IF;\n IF EXISTS(SELECT 1 FROM public.phara_presence_review_activity) OR EXISTS(SELECT 1 FROM public.phara_presence_review_leases) OR EXISTS(SELECT 1 FROM public.phara_presence_review_connection_handles) OR EXISTS(SELECT 1 FROM public.phara_presence_review_app_socket_bindings) THEN RAISE EXCEPTION 'volatile data included'; END IF;\n SELECT incarnation INTO STRICT old_epoch FROM public.phara_presence_review_epoch WHERE singleton FOR UPDATE;\n IF old_epoch=fresh_epoch OR EXISTS(SELECT 1 FROM public.phara_presence_review_effective_global WHERE incarnation=fresh_epoch) OR EXISTS(SELECT 1 FROM public.phara_presence_review_effective_recipient WHERE incarnation=fresh_epoch) OR EXISTS(SELECT 1 FROM public.phara_presence_review_notification_permits WHERE incarnation=fresh_epoch) OR EXISTS(SELECT 1 FROM public.phara_draft_quiet_fence_outbox WHERE incarnation=fresh_epoch) THEN RAISE EXCEPTION 'recovery incarnation replay'; END IF;\n IF EXISTS(SELECT 1 FROM public.phara_draft_quiet_fence_context WHERE incarnation<>old_epoch OR server_scope<>current_scope) THEN RAISE EXCEPTION 'old context mismatch'; END IF;\n UPDATE public.phara_draft_quiet_fence_context SET incarnation=fresh_epoch,phase='unknown' WHERE singleton;\n UPDATE public.phara_presence_review_epoch SET incarnation=fresh_epoch,phase='retired' WHERE singleton AND incarnation=old_epoch;\n GET DIAGNOSTICS n=ROW_COUNT; IF n<>1 THEN RAISE EXCEPTION 'epoch retirement failed'; END IF;\n UPDATE public.phara_presence_review_catalog_actions SET state='invalidated' WHERE state='prepared';\n UPDATE public.phara_presence_review_notification_policy_actions SET state='invalidated' WHERE state='prepared';\n UPDATE public.phara_draft_quiet_step_up_actions SET state='invalidated' WHERE state='prepared';\n UPDATE public.phara_presence_review_notification_permits SET state='obsolete' WHERE state='reserved';\n UPDATE public.phara_presence_review_app_presentations SET state='obsolete' WHERE state='admitted';\n UPDATE public.phara_draft_quiet_durable_permits SET state='denied',terminal_at=clock_timestamp() WHERE state='reserved';\n UPDATE public.phara_draft_quiet_fence_outbox SET lease_id=NULL,lease_until=NULL,dead_at=CASE WHEN inbox_received_at IS NULL THEN COALESCE(dead_at,clock_timestamp()) ELSE NULL END,drain_state=CASE WHEN drain_state='pending' THEN 'unconfirmed' ELSE drain_state END,drain_terminal_at=CASE WHEN drain_state='pending' THEN clock_timestamp() ELSE drain_terminal_at END WHERE lease_id IS NOT NULL OR drain_state='pending';\n IF EXISTS(SELECT 1 FROM public.phara_presence_review_notification_permits WHERE state='reserved') OR EXISTS(SELECT 1 FROM public.phara_presence_review_app_presentations WHERE state='admitted') OR EXISTS(SELECT 1 FROM public.phara_draft_quiet_durable_permits WHERE state='reserved') OR EXISTS(SELECT 1 FROM public.phara_draft_quiet_fence_outbox WHERE drain_state='pending' OR lease_id IS NOT NULL) THEN RAISE EXCEPTION 'old owner admission survived'; END IF;\nEND $$;\n"

def verify_m072_catalog(snapshot=None,acl=True):
    require(m071_query(M072_CATALOG,snapshot)==M072_PIN,'M072 exact owner catalogue or private ACL mismatch')
    pins=m071_pins()
    require(m071_query(VOICE_M069_CATALOG_QUERY,snapshot,public=True)==pins['voice'] and m071_query(M071_BOARD_CATALOG,snapshot)==pins['board'],'M072 historical catalogue mismatch')
    if acl:require(m071_query(M072_RANK_ACL,snapshot)=='t' and m071_query(M072_VOICE_ACL,snapshot,public=True)=='t' and m071_query(M072_BOARD_ACL,snapshot)=='t','M072 historical owner ACL mismatch')

def verify_m072_dump_inventory(path):
    raw=subprocess.check_output(['pg_restore','--list',str(path)],text=True,encoding='utf-8',stderr=subprocess.DEVNULL)
    require(len(raw)<=4*1024*1024,'M072 archive inventory exceeds bound')
    tables=re.findall(r'^\d+; \d+ \d+ TABLE public ([a-z0-9_]+) [^\r\n]+$',raw,re.M);data=re.findall(r'^\d+; \d+ \d+ TABLE DATA public ([a-z0-9_]+) [^\r\n]+$',raw,re.M)
    durable=set(M071_DURABLE)|set(M072_DURABLE)
    require(all(tables.count(t)==1 and data.count(t)==0 for t in M072_VOLATILE) and all(tables.count(t)==1 and data.count(t)==1 for t in durable),'M072 durable/volatile archive inventory mismatch')

def restore_m072_acl():
    verify_m072_catalog(acl=False);sql=VOICE_M069_RESTORE
    for old,new,count in (('expected <> 69','expected <> 72',1),('::integer <> 69','::integer <> 72',2),('migrations)<>69','migrations)<>72',1),('generate_series(1,69)','generate_series(1,72)',1)):
        require(sql.count(old)==count,'M069 exact restore predecessor changed');sql=sql.replace(old,new)
    board=M071_BOARD_RESTORE;require(board.count('generate_series(1,71)')==1,'M071 exact restore predecessor changed');board=board.replace('generate_series(1,71)','generate_series(1,72)')
    sql+="\nSELECT set_config('phara.board_m071_restore_review','isolated-m071-recovery-only',true);\n"+board+M072_RETIRE
    subprocess.run(common.PSQL+['--dbname=phara','--single-transaction','--set=workspace_schema=72','--file=-'],input=sql.encode('utf-8'),check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
    verify_m072_catalog()


# M073 adds four durable prospective records; never restore an active
# delivery epoch. Existing historical/owner ACL checks remain exact.
M073_PIN="be31089e4528cadb32e32f4ade38bbe1215e8b8ad0bd01afa23720c26d36aa78"
M073_DURABLE=("phara_quiet_prospective_epochs","phara_quiet_prospective_fence_events","phara_quiet_prospective_permit_epochs","phara_quiet_prospective_policy_fences")
M073_CATALOG='BEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\nWITH names(name,persistence) AS (VALUES (\'phara_draft_notification_quiet_policy\',\'p\'),(\'phara_draft_notification_quiet_preferences\',\'p\'),(\'phara_draft_quiet_durable_permits\',\'p\'),(\'phara_draft_quiet_fence_context\',\'p\'),(\'phara_draft_quiet_fence_outbox\',\'p\'),(\'phara_draft_quiet_fence_receipt_nonces\',\'p\'),(\'phara_draft_quiet_fence_recipient\',\'p\'),(\'phara_draft_quiet_step_up_actions\',\'p\'),(\'phara_presence_review_app_presentations\',\'p\'),(\'phara_presence_review_catalog\',\'p\'),(\'phara_presence_review_catalog_actions\',\'p\'),(\'phara_presence_review_channel_audience_nonces\',\'p\'),(\'phara_presence_review_checkpoint\',\'p\'),(\'phara_presence_review_choices\',\'p\'),(\'phara_presence_review_direct_budget\',\'p\'),(\'phara_presence_review_direct_requests\',\'p\'),(\'phara_presence_review_effective_global\',\'p\'),(\'phara_presence_review_effective_permits\',\'p\'),(\'phara_presence_review_effective_recipient\',\'p\'),(\'phara_presence_review_epoch\',\'p\'),(\'phara_presence_review_fences\',\'p\'),(\'phara_presence_review_notification_permits\',\'p\'),(\'phara_presence_review_notification_policy\',\'p\'),(\'phara_presence_review_notification_policy_actions\',\'p\'),(\'phara_presence_review_notification_pref_fences\',\'p\'),(\'phara_presence_review_notification_preferences\',\'p\'),(\'phara_presence_review_templates\',\'p\'),(\'phara_presence_review_activity\',\'u\'),(\'phara_presence_review_app_socket_bindings\',\'u\'),(\'phara_presence_review_connection_handles\',\'u\'),(\'phara_presence_review_leases\',\'u\'),(\'phara_quiet_prospective_epochs\',\'p\'),(\'phara_quiet_prospective_fence_events\',\'p\'),(\'phara_quiet_prospective_permit_epochs\',\'p\'),(\'phara_quiet_prospective_policy_fences\',\'p\')),\n rel AS (SELECT c.*,e.persistence FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace JOIN names e ON e.name=c.relname WHERE n.nspname=\'public\'),\n idx AS (SELECT i.* FROM pg_index i JOIN rel r ON r.oid=i.indrelid),\n entries AS (\n SELECT jsonb_build_array(\'table\',relname,relkind,relpersistence,relrowsecurity,relforcerowsecurity,relispartition)::text line FROM rel\n UNION ALL SELECT jsonb_build_array(\'column\',r.relname,a.attnum,a.attname,format_type(a.atttypid,a.atttypmod),a.attnotnull,a.attidentity,a.attgenerated,coalesce(a.attcollation::regcollation::text,\'\'),coalesce(pg_get_expr(d.adbin,d.adrelid),\'\'))::text FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum WHERE a.attnum>0 AND NOT a.attisdropped\n UNION ALL SELECT jsonb_build_array(\'constraint\',r.relname,k.conname,k.convalidated,k.condeferrable,k.condeferred,k.connoinherit,pg_get_constraintdef(k.oid,false))::text FROM rel r JOIN pg_constraint k ON k.conrelid=r.oid\n UNION ALL SELECT jsonb_build_array(\'index\',r.relname,i.indisvalid,i.indisready,i.indislive,i.indisunique,i.indisprimary,i.indisexclusion,pg_get_indexdef(i.indexrelid))::text FROM rel r JOIN idx i ON i.indrelid=r.oid),\n exact AS (SELECT current_database()=\'phara\' AND current_user=\'phara\' AND current_user=session_user\n AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND oid<>10 AND rolcanlogin AND NOT(rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls))\n AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member=current_user::regrole OR roleid=current_user::regrole)\n AND EXISTS(SELECT 1 FROM pg_roles WHERE oid=10 AND rolcanlogin AND rolsuper AND rolname<>current_user)\n AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba=\'phara\'::regrole)\n AND (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)=ARRAY(SELECT generate_series(1,73))\n AND EXISTS(SELECT 1 FROM public.phara_platform_config WHERE singleton AND server_scope<>\'00000000-0000-0000-0000-000000000000\'::uuid)\n AND (SELECT count(*) FROM rel)=35\n AND NOT EXISTS(SELECT 1 FROM rel WHERE relkind<>\'r\' OR relpersistence::text<>persistence OR relowner<>current_user::regrole OR relrowsecurity OR relforcerowsecurity OR relispartition)\n AND NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=\'public\' AND (starts_with(c.relname,\'phara_presence_review_\') OR starts_with(c.relname,\'phara_draft_quiet_\') OR starts_with(c.relname,\'phara_draft_notification_quiet_\') OR starts_with(c.relname,\'phara_quiet_prospective_\')) AND c.oid NOT IN(SELECT oid FROM rel) AND c.oid NOT IN(SELECT indexrelid FROM idx))\n AND NOT EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname=\'public\' AND (starts_with(p.proname,\'phara_presence_review_\') OR starts_with(p.proname,\'phara_draft_quiet_\') OR starts_with(p.proname,\'phara_draft_notification_quiet_\') OR starts_with(p.proname,\'phara_quiet_prospective_\')))\n AND NOT EXISTS(SELECT 1 FROM pg_trigger t JOIN rel r ON r.oid=t.tgrelid WHERE NOT t.tgisinternal OR t.tgenabled<>\'O\')\n AND NOT EXISTS(SELECT 1 FROM pg_policy p JOIN rel r ON r.oid=p.polrelid)\n AND NOT EXISTS(SELECT 1 FROM pg_rewrite w JOIN rel r ON r.oid=w.ev_class)\n AND NOT EXISTS(SELECT 1 FROM pg_constraint k JOIN rel r ON r.oid=k.conrelid WHERE NOT k.convalidated)\n AND NOT EXISTS(SELECT 1 FROM idx WHERE NOT indisvalid OR NOT indisready OR NOT indislive)\n AND NOT EXISTS(SELECT 1 FROM rel r WHERE NOT EXISTS(SELECT 1 FROM pg_constraint k WHERE k.conrelid=r.oid AND k.contype=\'p\'))\n AND NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a WHERE d.defaclrole=current_user::regrole AND d.defaclobjtype=\'r\' AND d.defaclnamespace IN(0,(SELECT oid FROM pg_namespace WHERE nspname=\'public\')) AND (a.grantee<>d.defaclrole OR a.grantor<>d.defaclrole))\n AND NOT EXISTS(SELECT 1 FROM rel r CROSS JOIN LATERAL aclexplode(COALESCE(r.relacl,acldefault(\'r\',r.relowner))) a WHERE a.grantee<>r.relowner OR a.grantor<>r.relowner)\n AND NOT EXISTS(SELECT 1 FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid WHERE a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL)\n AND NOT EXISTS(SELECT 1 FROM rel r CROSS JOIN pg_roles candidate WHERE candidate.rolcanlogin AND NOT candidate.rolsuper AND candidate.oid<>r.relowner AND (pg_has_role(candidate.oid,r.relowner,\'MEMBER\') OR has_table_privilege(candidate.oid,r.oid,\'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER\') OR has_any_column_privilege(candidate.oid,r.oid,\'SELECT,INSERT,UPDATE,REFERENCES\'))) AS ok)\n SELECT CASE WHEN (SELECT ok FROM exact) THEN encode(sha256(convert_to(string_agg(line,chr(10) ORDER BY line COLLATE "C"),\'UTF8\')),\'hex\') ELSE \'refused\' END FROM entries;\nCOMMIT;\n'
M073_RANK_ACL="BEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\nSET LOCAL phara.restore_acl_expected_schema='73';\nDO $acl$\nDECLARE\n    expected integer := current_setting('phara.restore_acl_expected_schema')::integer;\n    owner_oid oid;\nBEGIN\n    SELECT oid INTO owner_oid FROM pg_roles WHERE rolname='phara';\n    IF current_database()<>'phara' OR current_user<>'phara' OR session_user<>'phara'\n       OR owner_oid IS NULL OR NOT EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba=owner_oid)\n       OR expected <> 73\n       OR (SELECT max(version) FROM public.phara_schema_migrations) IS DISTINCT FROM expected THEN\n        RAISE EXCEPTION 'workspace restore ACL context mismatch';\n    END IF;\nEND $acl$;\nDO $acl$\nDECLARE\n    fn pg_proc%ROWTYPE;\n    owner_oid oid;\n    account_oid oid;\n    activated_attnum smallint;\nBEGIN\n    IF current_setting('phara.restore_acl_expected_schema')::integer <> 73\n       OR (SELECT count(*) FROM pg_proc WHERE proname='phara_account_deactivation_revoke')<>1 THEN\n        RAISE EXCEPTION 'workspace restore M066 function set mismatch';\n    END IF;\n    SELECT oid INTO STRICT owner_oid FROM pg_roles WHERE rolname='phara';\n    SELECT p.* INTO fn FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace\n        WHERE n.nspname='public' AND p.proname='phara_account_deactivation_revoke' AND p.pronargs=0;\n    IF NOT FOUND OR fn.proowner<>owner_oid OR fn.prokind<>'f' OR fn.prorettype<>'pg_catalog.trigger'::regtype\n       OR fn.proretset OR fn.prosecdef OR fn.proleakproof OR fn.proisstrict OR fn.provolatile<>'v' OR fn.proparallel<>'u'\n       OR fn.proconfig IS NOT NULL OR fn.provariadic<>0 OR fn.proallargtypes IS NOT NULL OR fn.proargmodes IS NOT NULL\n       OR fn.prolang<>(SELECT oid FROM pg_language WHERE lanname='plpgsql')\n       OR encode(sha256(convert_to(fn.prosrc,'UTF8')),'hex')<>'a8746f1caa9dd6212fe24aace2c1669b41aebdd650f1795c181c501028b5fcdd' THEN\n        RAISE EXCEPTION 'workspace restore M066 function metadata mismatch';\n    END IF;\n    SELECT c.oid INTO account_oid FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace\n        WHERE n.nspname='public' AND c.relname='phara_accounts' AND c.relkind='r' AND c.relowner=owner_oid;\n    SELECT attnum INTO activated_attnum FROM pg_attribute WHERE attrelid=account_oid AND attname='activated_at' AND NOT attisdropped;\n    IF account_oid IS NULL OR activated_attnum IS NULL\n       OR (SELECT count(*) FROM pg_trigger WHERE tgname='phara_account_deactivation_revoke' OR tgfoid=fn.oid)<>1\n       OR NOT EXISTS(SELECT 1 FROM pg_trigger WHERE tgname='phara_account_deactivation_revoke' AND tgfoid=fn.oid\n          AND tgrelid=account_oid AND tgtype=17 AND tgattr::text=activated_attnum::text AND tgqual IS NOT NULL\n          AND tgenabled='O' AND NOT tgisinternal AND tgnargs=0 AND tgconstraint=0 AND NOT tgdeferrable AND NOT tginitdeferred) THEN\n        RAISE EXCEPTION 'workspace restore M066 trigger metadata mismatch';\n    END IF;\n    IF EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a\n            WHERE a.grantor<>owner_oid OR a.grantee NOT IN (0,owner_oid) OR a.privilege_type<>'EXECUTE' OR (a.grantee=0 AND a.is_grantable))\n       OR NOT EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a\n            WHERE a.grantee=owner_oid AND a.privilege_type='EXECUTE') THEN\n        RAISE EXCEPTION 'workspace restore M066 unexpected function ACL';\n    END IF;\nEND $acl$;\nDO $acl$\nBEGIN\n    IF (SELECT count(*) FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a\n         WHERE p.oid='public.phara_account_deactivation_revoke()'::regprocedure AND a.grantee=p.proowner\n           AND a.grantor=p.proowner AND a.privilege_type='EXECUTE')<>1\n       OR EXISTS(SELECT 1 FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a\n         WHERE p.oid='public.phara_account_deactivation_revoke()'::regprocedure AND (a.grantee<>p.proowner OR a.grantor<>p.proowner OR a.privilege_type<>'EXECUTE')) THEN\n        RAISE EXCEPTION 'workspace restore M066 ACL postcondition mismatch';\n    END IF;\nEND $acl$;\n-- Read-only production admission: exact proven rank ACL/metadata checks, no privilege changes.\nDO $rank_acl$\nDECLARE\n  owner_oid oid := current_user::regrole; expected record; fn pg_proc%ROWTYPE; relation pg_class%ROWTYPE; tr pg_trigger%ROWTYPE;\n  rank_fn_oids oid[] := ARRAY[]::oid[]; trigger_columns text;\nBEGIN\n  IF session_user<>current_user OR NOT EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba=owner_oid)\n     OR (SELECT count(*) FROM public.phara_schema_migrations)<>73\n     OR (SELECT max(version) FROM public.phara_schema_migrations)<>73\n     OR EXISTS(SELECT 1 FROM generate_series(1,73) n WHERE NOT EXISTS(SELECT 1 FROM public.phara_schema_migrations m WHERE m.version=n)) THEN\n    RAISE EXCEPTION 'rank schema68 ACL context mismatch';\n  END IF;\n  FOR expected IN SELECT * FROM (VALUES\n    ('phara_rank_rail_visible','public.phara_rank_rail_visible(text[])','text[]','sql','i',true,'2c23b6dc6aee5bb7b4abeeb36e86d7bcf62a8f63ea072ab4d4d4ffdf55ed2885'),\n    ('phara_rank_rail_revision','public.phara_rank_rail_revision()','trigger','plpgsql','v',false,'a829e17a0d62ad14afafd47778fa41a23396d34f279cdc6db559f43267781096'),\n    ('phara_rank_tree_sync','public.phara_rank_tree_sync()','trigger','plpgsql','v',false,'da643052c84d8187d0921658b11fbc50c3df98167d5b91ba1639325180bd5ac0'),\n    ('phara_rank_kanban_status','public.phara_rank_kanban_status()','trigger','plpgsql','v',false,'1764a761f1f852c95cd8e75dd844a9ffe3b7e31f394a0271462c3003938ef2c7'),\n    ('phara_rank_kanban_sync','public.phara_rank_kanban_sync()','trigger','plpgsql','v',false,'30f09b6ff8c2c5c40d8a1c6880249e3f14fc61819eb23af0ff3bfe9bb9b01b35')\n   ) AS e(name,signature,result_type,language,volatility,is_strict,body_hash)\n  LOOP\n    SELECT p.* INTO fn FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace\n      WHERE p.oid=to_regprocedure(expected.signature) AND n.nspname='public';\n    IF NOT FOUND OR (SELECT count(*) FROM pg_proc WHERE proname=expected.name)<>1\n      OR fn.proowner<>owner_oid OR fn.prokind<>'f' OR fn.prorettype<>to_regtype('pg_catalog.'||expected.result_type)\n      OR fn.proretset OR fn.prosecdef OR fn.proleakproof OR fn.proisstrict<>expected.is_strict\n      OR fn.provolatile::text<>expected.volatility OR fn.proparallel<>'u'\n      OR fn.proconfig IS DISTINCT FROM ARRAY['search_path=pg_catalog, public']::text[]\n      OR fn.provariadic<>0 OR fn.proallargtypes IS NOT NULL OR fn.proargmodes IS NOT NULL\n      OR fn.prolang<>(SELECT oid FROM pg_language WHERE lanname=expected.language)\n      OR encode(sha256(convert_to(fn.prosrc,'UTF8')),'hex')<>expected.body_hash THEN\n      RAISE EXCEPTION 'rank schema68 function metadata mismatch';\n    END IF;\n    IF EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a\n       WHERE a.grantor<>owner_oid OR a.grantee NOT IN(0,owner_oid) OR a.privilege_type<>'EXECUTE' OR (a.grantee=0 AND a.is_grantable))\n       OR NOT EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a WHERE a.grantee=owner_oid AND a.privilege_type='EXECUTE') THEN\n      RAISE EXCEPTION 'rank schema68 unexpected function ACL';\n    END IF;\n    rank_fn_oids:=array_append(rank_fn_oids,fn.oid);\n  END LOOP;\n  IF (SELECT count(*) FROM pg_proc WHERE left(proname,11)='phara_rank_')<>5 THEN RAISE EXCEPTION 'rank schema68 function set mismatch'; END IF;\n  FOR expected IN SELECT * FROM (VALUES\n    ('phara_rank_rail_revision','phara_navigation_preferences','public.phara_rank_rail_revision()',19,''),\n    ('phara_rank_tree_folder','phara_folders','public.phara_rank_tree_sync()',21,'parent_id,parent_document_id'),\n    ('phara_rank_tree_document','phara_documents','public.phara_rank_tree_sync()',21,'folder_id,parent_document_id'),\n    ('phara_rank_kanban_status','phara_task_statuses','public.phara_rank_kanban_status()',5,''),\n    ('phara_rank_kanban_task','phara_tasks','public.phara_rank_kanban_sync()',29,'status_id,archived')\n   ) AS e(name,table_name,signature,trigger_type,columns)\n  LOOP\n    SELECT t.* INTO tr FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid JOIN pg_namespace n ON n.oid=c.relnamespace\n       WHERE t.tgname=expected.name AND c.relname=expected.table_name AND c.relowner=owner_oid AND n.nspname='public';\n    IF NOT FOUND OR (SELECT count(*) FROM pg_trigger WHERE tgname=expected.name)<>1\n      OR tr.tgfoid<>to_regprocedure(expected.signature) OR tr.tgtype<>expected.trigger_type OR tr.tgenabled<>'O'\n      OR tr.tgisinternal OR tr.tgnargs<>0 OR tr.tgconstraint<>0 OR tr.tgdeferrable OR tr.tginitdeferred OR tr.tgqual IS NOT NULL\n      OR tr.tgoldtable IS NOT NULL OR tr.tgnewtable IS NOT NULL THEN RAISE EXCEPTION 'rank schema68 trigger metadata mismatch'; END IF;\n    SELECT coalesce(string_agg(a.attname,',' ORDER BY x.ord),'') INTO trigger_columns FROM unnest(string_to_array(tr.tgattr::text,' ')::smallint[]) WITH ORDINALITY AS x(attnum,ord)\n      JOIN pg_attribute a ON a.attrelid=tr.tgrelid AND a.attnum=x.attnum AND NOT a.attisdropped;\n    IF trigger_columns<>expected.columns THEN RAISE EXCEPTION 'rank schema68 trigger columns mismatch'; END IF;\n  END LOOP;\n  IF (SELECT count(*) FROM pg_trigger WHERE tgfoid=ANY(rank_fn_oids) OR left(tgname,11)='phara_rank_')<>5 THEN RAISE EXCEPTION 'rank schema68 trigger set mismatch'; END IF;\n  FOR expected IN SELECT unnest(ARRAY['phara_tree_rank','phara_kanban_rank','phara_kanban_rank_bucket','phara_navigation_preferences']) AS name LOOP\n    SELECT c.* INTO relation FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=expected.name;\n    IF NOT FOUND OR relation.relowner<>owner_oid OR relation.relkind<>'r' OR relation.relpersistence<>'p' OR relation.relrowsecurity OR relation.relforcerowsecurity\n      OR EXISTS(SELECT 1 FROM aclexplode(coalesce(relation.relacl,acldefault('r',relation.relowner))) a WHERE a.grantee<>owner_oid OR a.grantor<>owner_oid)\n      OR EXISTS(SELECT 1 FROM pg_attribute WHERE attrelid=relation.oid AND attnum>0 AND NOT attisdropped AND attacl IS NOT NULL) THEN\n      RAISE EXCEPTION 'rank schema68 relation ACL mismatch'; END IF;\n  END LOOP;\n  IF (SELECT count(*) FROM pg_attribute WHERE attrelid='public.phara_navigation_preferences'::regclass AND attname IN('tab_order','tabs_version') AND NOT attisdropped AND attnotnull AND ((attname='tab_order' AND atttypid='pg_catalog.text[]'::regtype) OR (attname='tabs_version' AND atttypid='pg_catalog.int8'::regtype)))<>2 THEN RAISE EXCEPTION 'rank schema68 rail column mismatch'; END IF;\n  IF (SELECT count(*) FROM pg_attribute WHERE attrelid='public.phara_tree_rank'::regclass AND attnum>0 AND NOT attisdropped)<>10\n    OR (SELECT count(*) FROM pg_attribute WHERE attrelid='public.phara_tree_rank'::regclass AND attname IN('node_kind','node_id','parent_kind','parent_id') AND attgenerated='s' AND NOT attisdropped)<>4\n    OR (SELECT count(*) FROM pg_attribute WHERE attrelid='public.phara_kanban_rank'::regclass AND attnum>0 AND NOT attisdropped AND attnotnull AND atttypid='pg_catalog.int8'::regtype AND attname IN('space_id','status_id','task_id','rank'))<>4\n    OR (SELECT count(*) FROM pg_attribute WHERE attrelid='public.phara_kanban_rank_bucket'::regclass AND attnum>0 AND NOT attisdropped AND attnotnull AND atttypid='pg_catalog.int8'::regtype AND attname IN('space_id','status_id','revision'))<>3 THEN RAISE EXCEPTION 'rank schema68 table column mismatch'; END IF;\nEND $rank_acl$;\nDO $rank_acl$\nBEGIN\n  IF (SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a\n      WHERE n.nspname='public' AND left(p.proname,11)='phara_rank_' AND a.grantee=p.proowner AND a.grantor=p.proowner AND a.privilege_type='EXECUTE')<>5\n      OR EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a\n      WHERE n.nspname='public' AND left(p.proname,11)='phara_rank_' AND (a.grantee<>p.proowner OR a.grantor<>p.proowner OR a.privilege_type<>'EXECUTE')) THEN\n      RAISE EXCEPTION 'rank schema68 ACL postcondition mismatch'; END IF;\nEND $rank_acl$;\nSELECT true;\nCOMMIT;\n"
M073_VOICE_ACL="-- Read-only canonical voice owner ACL admission. Exact tables, owner and\n-- default/column/effective role ACL, no grants or catalog mutation.\nWITH owner AS (SELECT oid FROM pg_roles WHERE rolname=current_user),\n rel AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace\n WHERE n.nspname='public' AND c.relname IN ('phara_draft_voice_canary_owner_actions','phara_draft_voice_supervised_device_diagnostics','phara_draft_voice_runtime_bindings'))\nSELECT current_schema()='public' AND current_user=session_user AND\n (SELECT count(*) FROM owner)=1 AND EXISTS(SELECT 1 FROM pg_database d,owner o WHERE d.datname=current_database() AND d.datdba=o.oid) AND\n (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)=ARRAY(SELECT generate_series(1,73)) AND\n (SELECT count(*) FROM rel)=3 AND\n (SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind='r' AND c.relname LIKE 'phara_draft_voice_%')=3 AND\n NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a,owner o WHERE d.defaclrole=o.oid AND d.defaclobjtype='r' AND d.defaclnamespace IN(0,(SELECT oid FROM pg_namespace WHERE nspname='public')) AND (a.grantee<>o.oid OR a.grantor<>o.oid)) AND\n NOT EXISTS(SELECT 1 FROM rel r,owner o WHERE r.relkind<>'r' OR r.relpersistence<>'p' OR r.relowner<>o.oid OR r.relrowsecurity OR r.relforcerowsecurity OR r.relispartition OR EXISTS(SELECT 1 FROM pg_inherits h WHERE h.inhrelid=r.oid OR h.inhparent=r.oid) OR EXISTS(SELECT 1 FROM aclexplode(coalesce(r.relacl,acldefault('r',r.relowner))) a WHERE a.grantee<>o.oid OR a.grantor<>o.oid) OR EXISTS(SELECT 1 FROM pg_attribute a WHERE a.attrelid=r.oid AND a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL) OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid AND (pg_has_role(u.oid,o.oid,'MEMBER') OR has_table_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER') OR has_any_column_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,REFERENCES'))) OR EXISTS(SELECT 1 FROM pg_trigger t WHERE t.tgrelid=r.oid AND (NOT t.tgisinternal OR t.tgenabled<>'O')));\n"
M073_BOARD_ACL="BEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\n-- REVIEW ONLY. Current owner, exact ledger70 before M071 append or 73 after.\n-- Parameter $1 must be expected exact ledger (70 or 73); no generic newer admission.\n-- Run with SET LOCAL search_path=pg_catalog; separate exact catalog pin mandatory.\nWITH owner AS (\n SELECT oid FROM pg_roles WHERE rolname=current_user AND NOT rolsuper AND NOT rolcreaterole\n   AND NOT rolcreatedb AND NOT rolreplication AND NOT rolbypassrls\n ),\n rel AS (\n SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace\n WHERE n.nspname='public' AND c.relname IN (\n 'phara_board_policy','phara_visual_boards','phara_board_objects','phara_board_references',\n 'phara_board_operations','phara_board_operation_targets','phara_board_labels','phara_board_lines',\n 'phara_board_policy_history','phara_board_comment_state','phara_board_comment_threads',\n 'phara_board_comment_commands','phara_board_comment_messages','phara_board_runtime_authority')\n ),\n fn AS (\n SELECT p.* FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace\n WHERE n.nspname='public' AND p.proname IN ('phara_board_claim_sequence','phara_board_require_receipt_targets',\n 'phara_board_presentation_guard','phara_board_policy_history_immutable',\n 'phara_board_runtime_epoch_monotonic','phara_board_require_runtime_authority')\n ),\n domain_type AS (\n SELECT t.* FROM pg_type t JOIN pg_namespace n ON n.oid=t.typnamespace\n WHERE n.nspname='public' AND t.typname='phara_board_uuid' AND t.typtype='d'\n )\nSELECT current_setting('search_path')='pg_catalog' AND current_user=session_user\n AND 73 IN(73)\n AND (SELECT count(*) FROM owner)=1\n AND EXISTS(SELECT 1 FROM pg_database d,owner o WHERE d.datname=current_database() AND d.datdba=o.oid)\n AND (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)\n     =ARRAY(SELECT generate_series(1,73))\n AND (SELECT count(*) FROM rel)=14 AND (SELECT count(*) FROM fn)=6 AND (SELECT count(*) FROM domain_type)=1\n AND NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a,owner o\n       WHERE d.defaclrole=o.oid AND d.defaclobjtype='r'\n         AND d.defaclnamespace IN(0,(SELECT oid FROM pg_namespace WHERE nspname='public'))\n         AND (a.grantee<>o.oid OR a.grantor<>o.oid))\n AND NOT EXISTS(SELECT 1 FROM rel r,owner o WHERE r.relkind<>'r' OR r.relpersistence<>'p' OR r.relowner<>o.oid\n   OR r.relrowsecurity OR r.relforcerowsecurity OR r.relispartition\n   OR EXISTS(SELECT 1 FROM pg_inherits h WHERE h.inhrelid=r.oid OR h.inhparent=r.oid)\n   OR EXISTS(SELECT 1 FROM aclexplode(coalesce(r.relacl,acldefault('r',r.relowner))) a WHERE a.grantee<>o.oid OR a.grantor<>o.oid)\n   OR EXISTS(SELECT 1 FROM pg_attribute c CROSS JOIN LATERAL aclexplode(c.attacl) a\n       WHERE c.attrelid=r.oid AND c.attnum>0 AND NOT c.attisdropped AND (a.grantee<>o.oid OR a.grantor<>o.oid))\n   OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid\n       AND (pg_has_role(u.oid,o.oid,'MEMBER') OR has_table_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')\n        OR has_any_column_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,REFERENCES'))))\n AND NOT EXISTS(SELECT 1 FROM fn f,owner o WHERE f.proowner<>o.oid OR f.pronargs<>0 OR f.prokind<>'f'\n   OR f.prorettype<>'pg_catalog.trigger'::regtype OR f.prosecdef OR f.prolang<>(SELECT oid FROM pg_language WHERE lanname='plpgsql')\n   OR cardinality(f.proconfig) IS DISTINCT FROM 1 OR replace(f.proconfig[1],' ','') IS DISTINCT FROM 'search_path=public,pg_catalog'\n   OR EXISTS(SELECT 1 FROM aclexplode(coalesce(f.proacl,acldefault('f',f.proowner))) a\n       WHERE a.grantee<>o.oid OR a.grantor<>o.oid OR a.privilege_type<>'EXECUTE')\n   OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid\n       AND (pg_has_role(u.oid,o.oid,'MEMBER') OR has_function_privilege(u.oid,f.oid,'EXECUTE'))))\n -- The exact reviewed domain retains PostgreSQL default PUBLIC USAGE;\n -- usage of the type is not access to Board data. No foreign named grants.\n AND NOT EXISTS(SELECT 1 FROM domain_type t,owner o WHERE t.typowner<>o.oid\n   OR EXISTS(SELECT 1 FROM aclexplode(coalesce(t.typacl,acldefault('T',t.typowner))) a\n       WHERE a.grantor<>o.oid OR a.grantee NOT IN(0,o.oid) OR a.privilege_type<>'USAGE'\n         OR (a.grantee=0 AND a.is_grantable)));\nCOMMIT;\n"
M073_RETIRE=M072_RETIRE.replace('generate_series(1,72)','generate_series(1,73)')+'''
UPDATE public.phara_quiet_prospective_epochs SET retired_at=GREATEST(clock_timestamp(),COALESCE(committed_at,approved_at)) WHERE retired_at IS NULL;
DO $$ BEGIN IF EXISTS(SELECT 1 FROM public.phara_quiet_prospective_epochs WHERE retired_at IS NULL) THEN RAISE EXCEPTION 'restored prospective owner epoch survived'; END IF; END $$;
'''
M073_OWNER_EXPLICIT="""SELECT count(*)=4 AND bool_and(c.relowner=current_user::regrole AND c.relacl IS NOT NULL AND c.relacl=acldefault('r',c.relowner)) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname IN ('phara_quiet_prospective_epochs','phara_quiet_prospective_fence_events','phara_quiet_prospective_permit_epochs','phara_quiet_prospective_policy_fences');"""
def verify_m073_catalog(snapshot=None,acl=True):
    require(m071_query(M073_CATALOG,snapshot)==M073_PIN,'M073 exact owner catalogue or private ACL mismatch')
    pins=m071_pins()
    require(m071_query(VOICE_M069_CATALOG_QUERY,snapshot,public=True)==pins['voice'] and m071_query(M071_BOARD_CATALOG,snapshot)==pins['board'],'M073 historical catalogue mismatch')
    if acl:
        require(m071_query(M073_RANK_ACL,snapshot)=='t' and m071_query(M073_VOICE_ACL,snapshot,public=True)=='t' and m071_query(M073_BOARD_ACL,snapshot)=='t' and m071_query(M073_OWNER_EXPLICIT,snapshot)=='t','M073 historical or explicit owner ACL mismatch')
def verify_m073_dump_inventory(path):
    verify_m072_dump_inventory(path)
    raw=subprocess.check_output(['pg_restore','--list',str(path)],text=True,encoding='utf-8',stderr=subprocess.DEVNULL)
    tables=re.findall(r'^\d+; \d+ \d+ TABLE public ([a-z0-9_]+) [^\r\n]+$',raw,re.M)
    data=re.findall(r'^\d+; \d+ \d+ TABLE DATA public ([a-z0-9_]+) [^\r\n]+$',raw,re.M)
    require(all(tables.count(t)==1 and data.count(t)==1 for t in M073_DURABLE),'M073 durable archive inventory mismatch')
def restore_m073_acl():
    verify_m073_catalog(acl=False);sql=VOICE_M069_RESTORE
    for old,new,count in (('expected <> 69','expected <> 73',1),('::integer <> 69','::integer <> 73',2),('migrations)<>69','migrations)<>73',1),('generate_series(1,69)','generate_series(1,73)',1)):
        require(sql.count(old)==count,'M069 exact restore predecessor changed');sql=sql.replace(old,new)
    board=M071_BOARD_RESTORE;require(board.count('generate_series(1,71)')==1,'M071 exact restore predecessor changed');board=board.replace('generate_series(1,71)','generate_series(1,73)')
    sql+="\nSELECT set_config('phara.board_m071_restore_review','isolated-m071-recovery-only',true);\n"+board+M073_RETIRE
    sql+="\nREVOKE ALL ON "+','.join('public.'+t for t in M073_DURABLE)+" FROM PUBLIC;\n"
    subprocess.run(common.PSQL+['--dbname=phara','--single-transaction','--set=workspace_schema=73','--file=-'],input=sql.encode('utf-8'),check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
    verify_m073_catalog()

# Exact M074 additions: the older M073 capture/restore path remains immutable.
M074_CATALOG="BEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\nWITH names(name,persistence) AS (VALUES ('phara_draft_notification_quiet_policy','p'),('phara_draft_notification_quiet_preferences','p'),('phara_draft_quiet_durable_permits','p'),('phara_draft_quiet_fence_context','p'),('phara_draft_quiet_fence_outbox','p'),('phara_draft_quiet_fence_receipt_nonces','p'),('phara_draft_quiet_fence_recipient','p'),('phara_draft_quiet_step_up_actions','p'),('phara_presence_review_app_presentations','p'),('phara_presence_review_catalog','p'),('phara_presence_review_catalog_actions','p'),('phara_presence_review_channel_audience_nonces','p'),('phara_presence_review_checkpoint','p'),('phara_presence_review_choices','p'),('phara_presence_review_direct_budget','p'),('phara_presence_review_direct_requests','p'),('phara_presence_review_effective_global','p'),('phara_presence_review_effective_permits','p'),('phara_presence_review_effective_recipient','p'),('phara_presence_review_epoch','p'),('phara_presence_review_fences','p'),('phara_presence_review_notification_permits','p'),('phara_presence_review_notification_policy','p'),('phara_presence_review_notification_policy_actions','p'),('phara_presence_review_notification_pref_fences','p'),('phara_presence_review_notification_preferences','p'),('phara_presence_review_templates','p'),('phara_presence_review_activity','u'),('phara_presence_review_app_socket_bindings','u'),('phara_presence_review_connection_handles','u'),('phara_presence_review_leases','u'),('phara_quiet_prospective_epochs','p'),('phara_quiet_prospective_fence_events','p'),('phara_quiet_prospective_permit_epochs','p'),('phara_quiet_prospective_policy_fences','p')),\n rel AS (SELECT c.*,e.persistence FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace JOIN names e ON e.name=c.relname WHERE n.nspname='public'),\n idx AS (SELECT i.* FROM pg_index i JOIN rel r ON r.oid=i.indrelid),\n entries AS (\n SELECT jsonb_build_array('table',relname,relkind,relpersistence,relrowsecurity,relforcerowsecurity,relispartition)::text line FROM rel\n UNION ALL SELECT jsonb_build_array('column',r.relname,a.attnum,a.attname,format_type(a.atttypid,a.atttypmod),a.attnotnull,a.attidentity,a.attgenerated,coalesce(a.attcollation::regcollation::text,''),coalesce(pg_get_expr(d.adbin,d.adrelid),''))::text FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum WHERE a.attnum>0 AND NOT a.attisdropped\n UNION ALL SELECT jsonb_build_array('constraint',r.relname,k.conname,k.convalidated,k.condeferrable,k.condeferred,k.connoinherit,pg_get_constraintdef(k.oid,false))::text FROM rel r JOIN pg_constraint k ON k.conrelid=r.oid\n UNION ALL SELECT jsonb_build_array('index',r.relname,i.indisvalid,i.indisready,i.indislive,i.indisunique,i.indisprimary,i.indisexclusion,pg_get_indexdef(i.indexrelid))::text FROM rel r JOIN idx i ON i.indrelid=r.oid),\n exact AS (SELECT current_database()='phara' AND current_user='phara' AND current_user=session_user\n AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND oid<>10 AND rolcanlogin AND NOT(rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls))\n AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member=current_user::regrole OR roleid=current_user::regrole)\n AND EXISTS(SELECT 1 FROM pg_roles WHERE oid=10 AND rolcanlogin AND rolsuper AND rolname<>current_user)\n AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba='phara'::regrole)\n AND (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)=ARRAY(SELECT generate_series(1,74))\n AND EXISTS(SELECT 1 FROM public.phara_platform_config WHERE singleton AND server_scope<>'00000000-0000-0000-0000-000000000000'::uuid)\n AND (SELECT count(*) FROM rel)=35\n AND NOT EXISTS(SELECT 1 FROM rel WHERE relkind<>'r' OR relpersistence::text<>persistence OR relowner<>current_user::regrole OR relrowsecurity OR relforcerowsecurity OR relispartition)\n AND NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND (starts_with(c.relname,'phara_presence_review_') OR starts_with(c.relname,'phara_draft_quiet_') OR starts_with(c.relname,'phara_draft_notification_quiet_') OR starts_with(c.relname,'phara_quiet_prospective_')) AND c.oid NOT IN(SELECT oid FROM rel) AND c.oid NOT IN(SELECT indexrelid FROM idx))\n AND NOT EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND (starts_with(p.proname,'phara_presence_review_') OR starts_with(p.proname,'phara_draft_quiet_') OR starts_with(p.proname,'phara_draft_notification_quiet_') OR starts_with(p.proname,'phara_quiet_prospective_')))\n AND NOT EXISTS(SELECT 1 FROM pg_trigger t JOIN rel r ON r.oid=t.tgrelid WHERE NOT t.tgisinternal OR t.tgenabled<>'O')\n AND NOT EXISTS(SELECT 1 FROM pg_policy p JOIN rel r ON r.oid=p.polrelid)\n AND NOT EXISTS(SELECT 1 FROM pg_rewrite w JOIN rel r ON r.oid=w.ev_class)\n AND NOT EXISTS(SELECT 1 FROM pg_constraint k JOIN rel r ON r.oid=k.conrelid WHERE NOT k.convalidated)\n AND NOT EXISTS(SELECT 1 FROM idx WHERE NOT indisvalid OR NOT indisready OR NOT indislive)\n AND NOT EXISTS(SELECT 1 FROM rel r WHERE NOT EXISTS(SELECT 1 FROM pg_constraint k WHERE k.conrelid=r.oid AND k.contype='p'))\n AND NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a WHERE d.defaclrole=current_user::regrole AND d.defaclobjtype='r' AND d.defaclnamespace IN(0,(SELECT oid FROM pg_namespace WHERE nspname='public')) AND (a.grantee<>d.defaclrole OR a.grantor<>d.defaclrole))\n AND NOT EXISTS(SELECT 1 FROM rel r CROSS JOIN LATERAL aclexplode(COALESCE(r.relacl,acldefault('r',r.relowner))) a WHERE a.grantee<>r.relowner OR a.grantor<>r.relowner)\n AND NOT EXISTS(SELECT 1 FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid WHERE a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL)\n AND NOT EXISTS(SELECT 1 FROM rel r CROSS JOIN pg_roles candidate WHERE candidate.rolcanlogin AND NOT candidate.rolsuper AND candidate.oid<>r.relowner AND (pg_has_role(candidate.oid,r.relowner,'MEMBER') OR has_table_privilege(candidate.oid,r.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER') OR has_any_column_privilege(candidate.oid,r.oid,'SELECT,INSERT,UPDATE,REFERENCES'))) AS ok)\n SELECT CASE WHEN (SELECT ok FROM exact) THEN encode(sha256(convert_to(string_agg(line,chr(10) ORDER BY line COLLATE \"C\"),'UTF8')),'hex') ELSE 'refused' END FROM entries;\nCOMMIT;\n"
M074_RANK_ACL="BEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\nSET LOCAL phara.restore_acl_expected_schema='74';\nDO $acl$\nDECLARE\n    expected integer := current_setting('phara.restore_acl_expected_schema')::integer;\n    owner_oid oid;\nBEGIN\n    SELECT oid INTO owner_oid FROM pg_roles WHERE rolname='phara';\n    IF current_database()<>'phara' OR current_user<>'phara' OR session_user<>'phara'\n       OR owner_oid IS NULL OR NOT EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba=owner_oid)\n       OR expected <> 74\n       OR (SELECT max(version) FROM public.phara_schema_migrations) IS DISTINCT FROM expected THEN\n        RAISE EXCEPTION 'workspace restore ACL context mismatch';\n    END IF;\nEND $acl$;\nDO $acl$\nDECLARE\n    fn pg_proc%ROWTYPE;\n    owner_oid oid;\n    account_oid oid;\n    activated_attnum smallint;\nBEGIN\n    IF current_setting('phara.restore_acl_expected_schema')::integer <> 74\n       OR (SELECT count(*) FROM pg_proc WHERE proname='phara_account_deactivation_revoke')<>1 THEN\n        RAISE EXCEPTION 'workspace restore M066 function set mismatch';\n    END IF;\n    SELECT oid INTO STRICT owner_oid FROM pg_roles WHERE rolname='phara';\n    SELECT p.* INTO fn FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace\n        WHERE n.nspname='public' AND p.proname='phara_account_deactivation_revoke' AND p.pronargs=0;\n    IF NOT FOUND OR fn.proowner<>owner_oid OR fn.prokind<>'f' OR fn.prorettype<>'pg_catalog.trigger'::regtype\n       OR fn.proretset OR fn.prosecdef OR fn.proleakproof OR fn.proisstrict OR fn.provolatile<>'v' OR fn.proparallel<>'u'\n       OR fn.proconfig IS NOT NULL OR fn.provariadic<>0 OR fn.proallargtypes IS NOT NULL OR fn.proargmodes IS NOT NULL\n       OR fn.prolang<>(SELECT oid FROM pg_language WHERE lanname='plpgsql')\n       OR encode(sha256(convert_to(fn.prosrc,'UTF8')),'hex')<>'a8746f1caa9dd6212fe24aace2c1669b41aebdd650f1795c181c501028b5fcdd' THEN\n        RAISE EXCEPTION 'workspace restore M066 function metadata mismatch';\n    END IF;\n    SELECT c.oid INTO account_oid FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace\n        WHERE n.nspname='public' AND c.relname='phara_accounts' AND c.relkind='r' AND c.relowner=owner_oid;\n    SELECT attnum INTO activated_attnum FROM pg_attribute WHERE attrelid=account_oid AND attname='activated_at' AND NOT attisdropped;\n    IF account_oid IS NULL OR activated_attnum IS NULL\n       OR (SELECT count(*) FROM pg_trigger WHERE tgname='phara_account_deactivation_revoke' OR tgfoid=fn.oid)<>1\n       OR NOT EXISTS(SELECT 1 FROM pg_trigger WHERE tgname='phara_account_deactivation_revoke' AND tgfoid=fn.oid\n          AND tgrelid=account_oid AND tgtype=17 AND tgattr::text=activated_attnum::text AND tgqual IS NOT NULL\n          AND tgenabled='O' AND NOT tgisinternal AND tgnargs=0 AND tgconstraint=0 AND NOT tgdeferrable AND NOT tginitdeferred) THEN\n        RAISE EXCEPTION 'workspace restore M066 trigger metadata mismatch';\n    END IF;\n    IF EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a\n            WHERE a.grantor<>owner_oid OR a.grantee NOT IN (0,owner_oid) OR a.privilege_type<>'EXECUTE' OR (a.grantee=0 AND a.is_grantable))\n       OR NOT EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a\n            WHERE a.grantee=owner_oid AND a.privilege_type='EXECUTE') THEN\n        RAISE EXCEPTION 'workspace restore M066 unexpected function ACL';\n    END IF;\nEND $acl$;\nDO $acl$\nBEGIN\n    IF (SELECT count(*) FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a\n         WHERE p.oid='public.phara_account_deactivation_revoke()'::regprocedure AND a.grantee=p.proowner\n           AND a.grantor=p.proowner AND a.privilege_type='EXECUTE')<>1\n       OR EXISTS(SELECT 1 FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a\n         WHERE p.oid='public.phara_account_deactivation_revoke()'::regprocedure AND (a.grantee<>p.proowner OR a.grantor<>p.proowner OR a.privilege_type<>'EXECUTE')) THEN\n        RAISE EXCEPTION 'workspace restore M066 ACL postcondition mismatch';\n    END IF;\nEND $acl$;\n-- Read-only production admission: exact proven rank ACL/metadata checks, no privilege changes.\nDO $rank_acl$\nDECLARE\n  owner_oid oid := current_user::regrole; expected record; fn pg_proc%ROWTYPE; relation pg_class%ROWTYPE; tr pg_trigger%ROWTYPE;\n  rank_fn_oids oid[] := ARRAY[]::oid[]; trigger_columns text;\nBEGIN\n  IF session_user<>current_user OR NOT EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba=owner_oid)\n     OR (SELECT count(*) FROM public.phara_schema_migrations)<>74\n     OR (SELECT max(version) FROM public.phara_schema_migrations)<>74\n     OR EXISTS(SELECT 1 FROM generate_series(1,74) n WHERE NOT EXISTS(SELECT 1 FROM public.phara_schema_migrations m WHERE m.version=n)) THEN\n    RAISE EXCEPTION 'rank schema68 ACL context mismatch';\n  END IF;\n  FOR expected IN SELECT * FROM (VALUES\n    ('phara_rank_rail_visible','public.phara_rank_rail_visible(text[])','text[]','sql','i',true,'2c23b6dc6aee5bb7b4abeeb36e86d7bcf62a8f63ea072ab4d4d4ffdf55ed2885'),\n    ('phara_rank_rail_revision','public.phara_rank_rail_revision()','trigger','plpgsql','v',false,'a829e17a0d62ad14afafd47778fa41a23396d34f279cdc6db559f43267781096'),\n    ('phara_rank_tree_sync','public.phara_rank_tree_sync()','trigger','plpgsql','v',false,'da643052c84d8187d0921658b11fbc50c3df98167d5b91ba1639325180bd5ac0'),\n    ('phara_rank_kanban_status','public.phara_rank_kanban_status()','trigger','plpgsql','v',false,'1764a761f1f852c95cd8e75dd844a9ffe3b7e31f394a0271462c3003938ef2c7'),\n    ('phara_rank_kanban_sync','public.phara_rank_kanban_sync()','trigger','plpgsql','v',false,'30f09b6ff8c2c5c40d8a1c6880249e3f14fc61819eb23af0ff3bfe9bb9b01b35')\n   ) AS e(name,signature,result_type,language,volatility,is_strict,body_hash)\n  LOOP\n    SELECT p.* INTO fn FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace\n      WHERE p.oid=to_regprocedure(expected.signature) AND n.nspname='public';\n    IF NOT FOUND OR (SELECT count(*) FROM pg_proc WHERE proname=expected.name)<>1\n      OR fn.proowner<>owner_oid OR fn.prokind<>'f' OR fn.prorettype<>to_regtype('pg_catalog.'||expected.result_type)\n      OR fn.proretset OR fn.prosecdef OR fn.proleakproof OR fn.proisstrict<>expected.is_strict\n      OR fn.provolatile::text<>expected.volatility OR fn.proparallel<>'u'\n      OR fn.proconfig IS DISTINCT FROM ARRAY['search_path=pg_catalog, public']::text[]\n      OR fn.provariadic<>0 OR fn.proallargtypes IS NOT NULL OR fn.proargmodes IS NOT NULL\n      OR fn.prolang<>(SELECT oid FROM pg_language WHERE lanname=expected.language)\n      OR encode(sha256(convert_to(fn.prosrc,'UTF8')),'hex')<>expected.body_hash THEN\n      RAISE EXCEPTION 'rank schema68 function metadata mismatch';\n    END IF;\n    IF EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a\n       WHERE a.grantor<>owner_oid OR a.grantee NOT IN(0,owner_oid) OR a.privilege_type<>'EXECUTE' OR (a.grantee=0 AND a.is_grantable))\n       OR NOT EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a WHERE a.grantee=owner_oid AND a.privilege_type='EXECUTE') THEN\n      RAISE EXCEPTION 'rank schema68 unexpected function ACL';\n    END IF;\n    rank_fn_oids:=array_append(rank_fn_oids,fn.oid);\n  END LOOP;\n  IF (SELECT count(*) FROM pg_proc WHERE left(proname,11)='phara_rank_')<>5 THEN RAISE EXCEPTION 'rank schema68 function set mismatch'; END IF;\n  FOR expected IN SELECT * FROM (VALUES\n    ('phara_rank_rail_revision','phara_navigation_preferences','public.phara_rank_rail_revision()',19,''),\n    ('phara_rank_tree_folder','phara_folders','public.phara_rank_tree_sync()',21,'parent_id,parent_document_id'),\n    ('phara_rank_tree_document','phara_documents','public.phara_rank_tree_sync()',21,'folder_id,parent_document_id'),\n    ('phara_rank_kanban_status','phara_task_statuses','public.phara_rank_kanban_status()',5,''),\n    ('phara_rank_kanban_task','phara_tasks','public.phara_rank_kanban_sync()',29,'status_id,archived')\n   ) AS e(name,table_name,signature,trigger_type,columns)\n  LOOP\n    SELECT t.* INTO tr FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid JOIN pg_namespace n ON n.oid=c.relnamespace\n       WHERE t.tgname=expected.name AND c.relname=expected.table_name AND c.relowner=owner_oid AND n.nspname='public';\n    IF NOT FOUND OR (SELECT count(*) FROM pg_trigger WHERE tgname=expected.name)<>1\n      OR tr.tgfoid<>to_regprocedure(expected.signature) OR tr.tgtype<>expected.trigger_type OR tr.tgenabled<>'O'\n      OR tr.tgisinternal OR tr.tgnargs<>0 OR tr.tgconstraint<>0 OR tr.tgdeferrable OR tr.tginitdeferred OR tr.tgqual IS NOT NULL\n      OR tr.tgoldtable IS NOT NULL OR tr.tgnewtable IS NOT NULL THEN RAISE EXCEPTION 'rank schema68 trigger metadata mismatch'; END IF;\n    SELECT coalesce(string_agg(a.attname,',' ORDER BY x.ord),'') INTO trigger_columns FROM unnest(string_to_array(tr.tgattr::text,' ')::smallint[]) WITH ORDINALITY AS x(attnum,ord)\n      JOIN pg_attribute a ON a.attrelid=tr.tgrelid AND a.attnum=x.attnum AND NOT a.attisdropped;\n    IF trigger_columns<>expected.columns THEN RAISE EXCEPTION 'rank schema68 trigger columns mismatch'; END IF;\n  END LOOP;\n  IF (SELECT count(*) FROM pg_trigger WHERE tgfoid=ANY(rank_fn_oids) OR left(tgname,11)='phara_rank_')<>5 THEN RAISE EXCEPTION 'rank schema68 trigger set mismatch'; END IF;\n  FOR expected IN SELECT unnest(ARRAY['phara_tree_rank','phara_kanban_rank','phara_kanban_rank_bucket','phara_navigation_preferences']) AS name LOOP\n    SELECT c.* INTO relation FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=expected.name;\n    IF NOT FOUND OR relation.relowner<>owner_oid OR relation.relkind<>'r' OR relation.relpersistence<>'p' OR relation.relrowsecurity OR relation.relforcerowsecurity\n      OR EXISTS(SELECT 1 FROM aclexplode(coalesce(relation.relacl,acldefault('r',relation.relowner))) a WHERE a.grantee<>owner_oid OR a.grantor<>owner_oid)\n      OR EXISTS(SELECT 1 FROM pg_attribute WHERE attrelid=relation.oid AND attnum>0 AND NOT attisdropped AND attacl IS NOT NULL) THEN\n      RAISE EXCEPTION 'rank schema68 relation ACL mismatch'; END IF;\n  END LOOP;\n  IF (SELECT count(*) FROM pg_attribute WHERE attrelid='public.phara_navigation_preferences'::regclass AND attname IN('tab_order','tabs_version') AND NOT attisdropped AND attnotnull AND ((attname='tab_order' AND atttypid='pg_catalog.text[]'::regtype) OR (attname='tabs_version' AND atttypid='pg_catalog.int8'::regtype)))<>2 THEN RAISE EXCEPTION 'rank schema68 rail column mismatch'; END IF;\n  IF (SELECT count(*) FROM pg_attribute WHERE attrelid='public.phara_tree_rank'::regclass AND attnum>0 AND NOT attisdropped)<>10\n    OR (SELECT count(*) FROM pg_attribute WHERE attrelid='public.phara_tree_rank'::regclass AND attname IN('node_kind','node_id','parent_kind','parent_id') AND attgenerated='s' AND NOT attisdropped)<>4\n    OR (SELECT count(*) FROM pg_attribute WHERE attrelid='public.phara_kanban_rank'::regclass AND attnum>0 AND NOT attisdropped AND attnotnull AND atttypid='pg_catalog.int8'::regtype AND attname IN('space_id','status_id','task_id','rank'))<>4\n    OR (SELECT count(*) FROM pg_attribute WHERE attrelid='public.phara_kanban_rank_bucket'::regclass AND attnum>0 AND NOT attisdropped AND attnotnull AND atttypid='pg_catalog.int8'::regtype AND attname IN('space_id','status_id','revision'))<>3 THEN RAISE EXCEPTION 'rank schema68 table column mismatch'; END IF;\nEND $rank_acl$;\nDO $rank_acl$\nBEGIN\n  IF (SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a\n      WHERE n.nspname='public' AND left(p.proname,11)='phara_rank_' AND a.grantee=p.proowner AND a.grantor=p.proowner AND a.privilege_type='EXECUTE')<>5\n      OR EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a\n      WHERE n.nspname='public' AND left(p.proname,11)='phara_rank_' AND (a.grantee<>p.proowner OR a.grantor<>p.proowner OR a.privilege_type<>'EXECUTE')) THEN\n      RAISE EXCEPTION 'rank schema68 ACL postcondition mismatch'; END IF;\nEND $rank_acl$;\nSELECT true;\nCOMMIT;\n"
M074_VOICE_ACL="-- Read-only canonical voice owner ACL admission. Exact tables, owner and\n-- default/column/effective role ACL, no grants or catalog mutation.\nWITH owner AS (SELECT oid FROM pg_roles WHERE rolname=current_user),\n rel AS (SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace\n WHERE n.nspname='public' AND c.relname IN ('phara_draft_voice_canary_owner_actions','phara_draft_voice_supervised_device_diagnostics','phara_draft_voice_runtime_bindings'))\nSELECT current_schema()='public' AND current_user=session_user AND\n (SELECT count(*) FROM owner)=1 AND EXISTS(SELECT 1 FROM pg_database d,owner o WHERE d.datname=current_database() AND d.datdba=o.oid) AND\n (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)=ARRAY(SELECT generate_series(1,74)) AND\n (SELECT count(*) FROM rel)=3 AND\n (SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind='r' AND c.relname LIKE 'phara_draft_voice_%')=3 AND\n NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a,owner o WHERE d.defaclrole=o.oid AND d.defaclobjtype='r' AND d.defaclnamespace IN(0,(SELECT oid FROM pg_namespace WHERE nspname='public')) AND (a.grantee<>o.oid OR a.grantor<>o.oid)) AND\n NOT EXISTS(SELECT 1 FROM rel r,owner o WHERE r.relkind<>'r' OR r.relpersistence<>'p' OR r.relowner<>o.oid OR r.relrowsecurity OR r.relforcerowsecurity OR r.relispartition OR EXISTS(SELECT 1 FROM pg_inherits h WHERE h.inhrelid=r.oid OR h.inhparent=r.oid) OR EXISTS(SELECT 1 FROM aclexplode(coalesce(r.relacl,acldefault('r',r.relowner))) a WHERE a.grantee<>o.oid OR a.grantor<>o.oid) OR EXISTS(SELECT 1 FROM pg_attribute a WHERE a.attrelid=r.oid AND a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL) OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid AND (pg_has_role(u.oid,o.oid,'MEMBER') OR has_table_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER') OR has_any_column_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,REFERENCES'))) OR EXISTS(SELECT 1 FROM pg_trigger t WHERE t.tgrelid=r.oid AND (NOT t.tgisinternal OR t.tgenabled<>'O')));\n"
M074_BOARD_ACL="BEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\n-- REVIEW ONLY. Current owner, exact ledger70 before M071 append or 74 after.\n-- Parameter $1 must be expected exact ledger (70 or 74); no generic newer admission.\n-- Run with SET LOCAL search_path=pg_catalog; separate exact catalog pin mandatory.\nWITH owner AS (\n SELECT oid FROM pg_roles WHERE rolname=current_user AND NOT rolsuper AND NOT rolcreaterole\n   AND NOT rolcreatedb AND NOT rolreplication AND NOT rolbypassrls\n ),\n rel AS (\n SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace\n WHERE n.nspname='public' AND c.relname IN (\n 'phara_board_policy','phara_visual_boards','phara_board_objects','phara_board_references',\n 'phara_board_operations','phara_board_operation_targets','phara_board_labels','phara_board_lines',\n 'phara_board_policy_history','phara_board_comment_state','phara_board_comment_threads',\n 'phara_board_comment_commands','phara_board_comment_messages','phara_board_runtime_authority')\n ),\n fn AS (\n SELECT p.* FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace\n WHERE n.nspname='public' AND p.proname IN ('phara_board_claim_sequence','phara_board_require_receipt_targets',\n 'phara_board_presentation_guard','phara_board_policy_history_immutable',\n 'phara_board_runtime_epoch_monotonic','phara_board_require_runtime_authority')\n ),\n domain_type AS (\n SELECT t.* FROM pg_type t JOIN pg_namespace n ON n.oid=t.typnamespace\n WHERE n.nspname='public' AND t.typname='phara_board_uuid' AND t.typtype='d'\n )\nSELECT current_setting('search_path')='pg_catalog' AND current_user=session_user\n AND 74 IN(74)\n AND (SELECT count(*) FROM owner)=1\n AND EXISTS(SELECT 1 FROM pg_database d,owner o WHERE d.datname=current_database() AND d.datdba=o.oid)\n AND (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)\n     =ARRAY(SELECT generate_series(1,74))\n AND (SELECT count(*) FROM rel)=14 AND (SELECT count(*) FROM fn)=6 AND (SELECT count(*) FROM domain_type)=1\n AND NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a,owner o\n       WHERE d.defaclrole=o.oid AND d.defaclobjtype='r'\n         AND d.defaclnamespace IN(0,(SELECT oid FROM pg_namespace WHERE nspname='public'))\n         AND (a.grantee<>o.oid OR a.grantor<>o.oid))\n AND NOT EXISTS(SELECT 1 FROM rel r,owner o WHERE r.relkind<>'r' OR r.relpersistence<>'p' OR r.relowner<>o.oid\n   OR r.relrowsecurity OR r.relforcerowsecurity OR r.relispartition\n   OR EXISTS(SELECT 1 FROM pg_inherits h WHERE h.inhrelid=r.oid OR h.inhparent=r.oid)\n   OR EXISTS(SELECT 1 FROM aclexplode(coalesce(r.relacl,acldefault('r',r.relowner))) a WHERE a.grantee<>o.oid OR a.grantor<>o.oid)\n   OR EXISTS(SELECT 1 FROM pg_attribute c CROSS JOIN LATERAL aclexplode(c.attacl) a\n       WHERE c.attrelid=r.oid AND c.attnum>0 AND NOT c.attisdropped AND (a.grantee<>o.oid OR a.grantor<>o.oid))\n   OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid\n       AND (pg_has_role(u.oid,o.oid,'MEMBER') OR has_table_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')\n        OR has_any_column_privilege(u.oid,r.oid,'SELECT,INSERT,UPDATE,REFERENCES'))))\n AND NOT EXISTS(SELECT 1 FROM fn f,owner o WHERE f.proowner<>o.oid OR f.pronargs<>0 OR f.prokind<>'f'\n   OR f.prorettype<>'pg_catalog.trigger'::regtype OR f.prosecdef OR f.prolang<>(SELECT oid FROM pg_language WHERE lanname='plpgsql')\n   OR cardinality(f.proconfig) IS DISTINCT FROM 1 OR replace(f.proconfig[1],' ','') IS DISTINCT FROM 'search_path=public,pg_catalog'\n   OR EXISTS(SELECT 1 FROM aclexplode(coalesce(f.proacl,acldefault('f',f.proowner))) a\n       WHERE a.grantee<>o.oid OR a.grantor<>o.oid OR a.privilege_type<>'EXECUTE')\n   OR EXISTS(SELECT 1 FROM pg_roles u WHERE u.rolcanlogin AND NOT u.rolsuper AND u.oid<>o.oid\n       AND (pg_has_role(u.oid,o.oid,'MEMBER') OR has_function_privilege(u.oid,f.oid,'EXECUTE'))))\n -- The exact reviewed domain retains PostgreSQL default PUBLIC USAGE;\n -- usage of the type is not access to Board data. No foreign named grants.\n AND NOT EXISTS(SELECT 1 FROM domain_type t,owner o WHERE t.typowner<>o.oid\n   OR EXISTS(SELECT 1 FROM aclexplode(coalesce(t.typacl,acldefault('T',t.typowner))) a\n       WHERE a.grantor<>o.oid OR a.grantee NOT IN(0,o.oid) OR a.privilege_type<>'USAGE'\n         OR (a.grantee=0 AND a.is_grantable)));\nCOMMIT;\n"
M074_PASSWORD_POLICY="SELECT EXISTS(\n SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace\n WHERE n.nspname='public' AND c.relname='phara_auth_settings'\n AND c.relkind='r' AND c.relowner=current_user::regrole AND c.relpersistence='p'\n AND NOT c.relrowsecurity AND NOT c.relforcerowsecurity AND NOT c.relispartition\n AND NOT EXISTS(SELECT 1 FROM pg_trigger t WHERE t.tgrelid=c.oid AND NOT t.tgisinternal)\n AND NOT EXISTS(SELECT 1 FROM pg_attribute a WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL)\n AND NOT EXISTS(SELECT 1 FROM aclexplode(COALESCE(c.relacl,acldefault('r',c.relowner))) a WHERE a.grantee<>c.relowner OR a.grantor<>c.relowner)\n AND (SELECT count(*) FROM pg_attribute a WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped)=3\n AND EXISTS(SELECT 1 FROM pg_attribute a JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum\n   WHERE a.attrelid=c.oid AND a.attname='password_min_length' AND a.attnum=3 AND NOT a.attisdropped\n   AND a.atttypid='integer'::regtype AND a.attnotnull AND a.attidentity='' AND a.attgenerated=''\n   AND pg_get_expr(d.adbin,d.adrelid)='15')\n AND EXISTS(SELECT 1 FROM pg_constraint k WHERE k.conrelid=c.oid AND k.conname='phara_auth_settings_password_min_length_check'\n    AND k.contype='c' AND k.convalidated AND NOT k.condeferrable\n    AND pg_get_constraintdef(k.oid,false)='CHECK (((password_min_length >= 8) AND (password_min_length <= 256)))')\n AND (SELECT count(*) FROM public.phara_auth_settings)=1\n AND EXISTS(SELECT 1 FROM public.phara_auth_settings WHERE singleton AND password_min_length BETWEEN 8 AND 256)\n);\n"

def verify_m074_catalog(snapshot=None,acl=True):
    require(m071_query(M074_CATALOG,snapshot)==M073_PIN,'M074 exact inherited owner catalogue or private ACL mismatch')
    pins=m071_pins()
    require(m071_query(VOICE_M069_CATALOG_QUERY,snapshot,public=True)==pins['voice'] and m071_query(M071_BOARD_CATALOG,snapshot)==pins['board'],'M074 historical catalogue mismatch')
    require(m071_query(M074_PASSWORD_POLICY,snapshot)=='t','M074 exact password settings mismatch')
    if acl:
        require(m071_query(M074_RANK_ACL,snapshot)=='t' and m071_query(M074_VOICE_ACL,snapshot,public=True)=='t' and m071_query(M074_BOARD_ACL,snapshot)=='t' and m071_query(M073_OWNER_EXPLICIT,snapshot)=='t','M074 historical or explicit owner ACL mismatch')

def verify_m074_dump_inventory(path):
    verify_m073_dump_inventory(path)
    raw=subprocess.check_output(['pg_restore','--list',str(path)],text=True,encoding='utf-8',stderr=subprocess.DEVNULL)
    tables=re.findall(r'^\d+; \d+ \d+ TABLE public ([a-z0-9_]+) [^\r\n]+$',raw,re.M)
    data=re.findall(r'^\d+; \d+ \d+ TABLE DATA public ([a-z0-9_]+) [^\r\n]+$',raw,re.M)
    require(tables.count('phara_auth_settings')==1 and data.count('phara_auth_settings')==1,'M074 durable password settings archive missing')

def restore_m074_acl():
    verify_m074_catalog(acl=False);sql=VOICE_M069_RESTORE
    for old,new,count in (('expected <> 69','expected <> 74',1),('::integer <> 69','::integer <> 74',2),('migrations)<>69','migrations)<>74',1),('generate_series(1,69)','generate_series(1,74)',1)):
        require(sql.count(old)==count,'M069 exact restore predecessor changed');sql=sql.replace(old,new)
    board=M071_BOARD_RESTORE;require(board.count('generate_series(1,71)')==1,'M071 exact restore predecessor changed');board=board.replace('generate_series(1,71)','generate_series(1,74)')
    require(M073_RETIRE.count('generate_series(1,73)')==1,'M073 exact retirement predecessor changed')
    retire=M073_RETIRE.replace('generate_series(1,73)','generate_series(1,74)')
    sql+="\nSELECT set_config('phara.board_m071_restore_review','isolated-m071-recovery-only',true);\n"+board+retire
    sql+="\nREVOKE ALL ON "+','.join('public.'+t for t in M073_DURABLE)+" FROM PUBLIC;\n"
    subprocess.run(common.PSQL+['--dbname=phara','--single-transaction','--set=workspace_schema=74','--file=-'],input=sql.encode('utf-8'),check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
    verify_m074_catalog()


# M075 adds the calendar tables; the inherited M074 queries differ only by the ledger number.
def m075_source(sql):
    return re.sub(r'(?<![0-9a-f])74(?![0-9a-f])','75',sql)

M075_CATALOG=m075_source(M074_CATALOG)
M075_RANK_ACL=m075_source(M074_RANK_ACL)
M075_VOICE_ACL=m075_source(M074_VOICE_ACL)
M075_BOARD_ACL=m075_source(M074_BOARD_ACL)
M075_TABLES=('phara_calendar_categories','phara_calendar_editors','phara_calendar_items','phara_calendar_skips','phara_calendar_blocks','phara_calendar_priorities','phara_calendar_operations')
# Mirrors schema75.CatalogPin. Empty never admits.
M075_CALENDAR_PIN='780d8f5dffd8eca600ed5e45ca3ee40b4ae26ed4d848b8cdc2d1aefff878c477'
M075_CALENDAR_CATALOG=r"""WITH rel AS (
    SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
    WHERE n.nspname='public' AND starts_with(c.relname,'phara_calendar_')
), lines(line) AS (
    SELECT concat_ws('|','relation',r.relname,r.relkind,r.relpersistence,r.relowner=current_user::regrole,r.relrowsecurity,r.relforcerowsecurity,r.relacl IS NULL) FROM rel r
    UNION ALL
    SELECT concat_ws('|','column',r.relname,a.attnum,a.attname,format_type(a.atttypid,a.atttypmod),a.attnotnull,a.attidentity,a.attgenerated,a.attacl IS NULL,COALESCE(pg_get_expr(d.adbin,d.adrelid),''))
    FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid AND a.attnum>0 AND NOT a.attisdropped
    LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
    WHERE r.relkind='r'
    UNION ALL
    SELECT concat_ws('|','constraint',r.relname,k.conname,k.convalidated,k.condeferrable,pg_get_constraintdef(k.oid,false)) FROM rel r JOIN pg_constraint k ON k.conrelid=r.oid
    UNION ALL
    SELECT concat_ws('|','index',i.indisvalid,pg_get_indexdef(i.indexrelid)) FROM rel r JOIN pg_index i ON i.indrelid=r.oid
    UNION ALL
    SELECT concat_ws('|','trigger',r.relname,pg_get_triggerdef(t.oid,false)) FROM rel r JOIN pg_trigger t ON t.tgrelid=r.oid WHERE NOT t.tgisinternal
)
SELECT encode(sha256(convert_to(string_agg(line,chr(10) ORDER BY line COLLATE "C"),'UTF8')),'hex') FROM lines"""

M075_SEQUENCE_CATALOG=r"""-- Explicit semantic pin from GENERATED ALWAYS AS IDENTITY bigint in 075.
-- Current last_value/is_called is durable data, deliberately not a schema pin.
WITH expected_tables(name) AS (
    VALUES ('phara_calendar_categories'),('phara_calendar_editors'),('phara_calendar_items'),
           ('phara_calendar_skips'),('phara_calendar_blocks'),('phara_calendar_priorities'),
           ('phara_calendar_operations')
), expected_sequences(table_name,sequence_name) AS (
    VALUES ('phara_calendar_categories','phara_calendar_categories_id_seq'),
           ('phara_calendar_items','phara_calendar_items_id_seq'),
           ('phara_calendar_blocks','phara_calendar_blocks_id_seq')
), tables AS (
    SELECT c.* FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
    WHERE n.nspname='public' AND starts_with(c.relname,'phara_calendar_') AND c.relkind='r'
), sequences AS (
    SELECT c.*,q.seqtypid,q.seqstart,q.seqincrement,q.seqmax,q.seqmin,q.seqcache,q.seqcycle
    FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace JOIN pg_sequence q ON q.seqrelid=c.oid
    WHERE n.nspname='public' AND starts_with(c.relname,'phara_calendar_') AND c.relkind='S'
), identities AS (
    SELECT e.table_name,e.sequence_name,s.oid AS sequence_oid,t.oid AS table_oid,a.attnum AS column_num
    FROM expected_sequences e JOIN sequences s ON s.relname=e.sequence_name
    JOIN tables t ON t.relname=e.table_name
    JOIN pg_depend d ON d.classid='pg_class'::regclass AND d.objid=s.oid AND d.objsubid=0
        AND d.refclassid='pg_class'::regclass AND d.refobjid=t.oid AND d.deptype='i'
    JOIN pg_attribute a ON a.attrelid=t.oid AND a.attnum=d.refobjsubid
        AND a.attname='id' AND a.attidentity='a' AND a.atttypid='int8'::regtype
        AND a.attnotnull AND NOT a.attisdropped
)
SELECT current_database()='phara' AND current_user='phara' AND session_user='phara'
    AND (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)
        =ARRAY(SELECT generate_series(1,75))
    AND (SELECT count(*) FROM tables)=7
    AND NOT EXISTS(SELECT 1 FROM expected_tables e WHERE NOT EXISTS(SELECT 1 FROM tables t WHERE t.relname=e.name))
    AND NOT EXISTS(SELECT 1 FROM tables WHERE relowner<>current_user::regrole OR relpersistence<>'p'
        OR relrowsecurity OR relforcerowsecurity OR relispartition OR relacl IS NOT NULL)
    AND NOT EXISTS(SELECT 1 FROM tables t JOIN pg_attribute a ON a.attrelid=t.oid
        WHERE a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL)
    AND (SELECT count(*) FROM sequences)=3
    AND NOT EXISTS(SELECT 1 FROM sequences WHERE relowner<>current_user::regrole OR relpersistence<>'p'
        OR relacl IS NOT NULL OR seqtypid<>'int8'::regtype OR seqstart<>1 OR seqincrement<>1
        OR seqmin<>1 OR seqmax<>9223372036854775807::bigint OR seqcache<>1 OR seqcycle)
    AND (SELECT count(*) FROM identities)=3
    AND (SELECT count(DISTINCT sequence_oid) FROM identities)=3
    AND (SELECT count(DISTINCT table_oid) FROM identities)=3
    AND NOT EXISTS(SELECT 1 FROM sequences s JOIN pg_depend d ON d.classid='pg_class'::regclass
        AND d.objid=s.oid AND d.objsubid=0 AND d.refclassid='pg_class'::regclass AND d.deptype IN ('a','i')
        WHERE NOT EXISTS(SELECT 1 FROM identities i WHERE i.sequence_oid=s.oid AND i.table_oid=d.refobjid
            AND i.column_num=d.refobjsubid AND d.deptype='i'))"""
M075_SEQUENCES=('phara_calendar_categories_id_seq','phara_calendar_items_id_seq','phara_calendar_blocks_id_seq')

def verify_m075_catalog(snapshot=None,acl=True):
    require(M075_CALENDAR_PIN and m071_query(M075_CALENDAR_CATALOG,snapshot)==M075_CALENDAR_PIN,'M075 calendar catalogue is unreviewed or mismatched')
    require(m071_query(M075_SEQUENCE_CATALOG,snapshot)=='t','M075 calendar identity sequence configuration or dependency mismatch')
    require(m071_query(M075_CATALOG,snapshot)==M073_PIN,'M075 exact inherited owner catalogue or private ACL mismatch')
    pins=m071_pins()
    require(m071_query(VOICE_M069_CATALOG_QUERY,snapshot,public=True)==pins['voice'] and m071_query(M071_BOARD_CATALOG,snapshot)==pins['board'],'M075 historical catalogue mismatch')
    require(m071_query(M074_PASSWORD_POLICY,snapshot)=='t','M075 exact password settings mismatch')
    if acl:
        require(m071_query(M075_RANK_ACL,snapshot)=='t' and m071_query(M075_VOICE_ACL,snapshot,public=True)=='t' and m071_query(M075_BOARD_ACL,snapshot)=='t' and m071_query(M073_OWNER_EXPLICIT,snapshot)=='t','M075 exact ACL mismatch')

def verify_m075_dump_inventory(path):
    verify_m074_dump_inventory(path)
    raw=subprocess.check_output(['pg_restore','--list',str(path)],text=True,encoding='utf-8',stderr=subprocess.DEVNULL)
    tables=re.findall(r'^\d+; \d+ \d+ TABLE public ([a-z0-9_]+) [^\r\n]+$',raw,re.M)
    data=re.findall(r'^\d+; \d+ \d+ TABLE DATA public ([a-z0-9_]+) [^\r\n]+$',raw,re.M)
    require(all(tables.count(t)==1 and data.count(t)==1 for t in M075_TABLES),'M075 durable calendar archive missing')
    sequences=re.findall(r'^\d+; \d+ \d+ SEQUENCE public ([a-z0-9_]+) [^\r\n]+$',raw,re.M)
    sequence_data=re.findall(r'^\d+; \d+ \d+ SEQUENCE SET public ([a-z0-9_]+) [^\r\n]+$',raw,re.M)
    require(all(sequences.count(s)==1 and sequence_data.count(s)==1 for s in M075_SEQUENCES),'M075 calendar identity sequence archive or state missing')

def restore_m075_acl():
    verify_m075_catalog(acl=False);sql=VOICE_M069_RESTORE
    for old,new,count in (('expected <> 69','expected <> 75',1),('::integer <> 69','::integer <> 75',2),('migrations)<>69','migrations)<>75',1),('generate_series(1,69)','generate_series(1,75)',1)):
        require(sql.count(old)==count,'M069 exact restore predecessor changed');sql=sql.replace(old,new)
    require(M071_BOARD_RESTORE.count('generate_series(1,71)')==1 and M073_RETIRE.count('generate_series(1,73)')==1,'M075 exact restore predecessor changed')
    sql+="\nSELECT set_config('phara.board_m071_restore_review','isolated-m071-recovery-only',true);\n"+M071_BOARD_RESTORE.replace('generate_series(1,71)','generate_series(1,75)')+M073_RETIRE.replace('generate_series(1,73)','generate_series(1,75)')
    sql+="\nREVOKE ALL ON "+','.join('public.'+t for t in M073_DURABLE)+" FROM PUBLIC;\n"
    subprocess.run(common.PSQL+['--dbname=phara','--single-transaction','--set=workspace_schema=75','--file=-'],input=sql.encode('utf-8'),check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
    verify_m075_catalog()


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
