#!/usr/bin/env python3
"""Pure registered-schema maintenance contract for future voice migrations.

No SQL execution, image selection or authority. A real executor must bind the
source-registered migration manifest and independently verified backup/restore
receipts, plus explicit owner-approved exact plan digest, before stopping
writers. The current ordinary release pin remains separate and unchanged.
"""
from dataclasses import dataclass,replace
from enum import Enum
import hashlib
import json
import re

HEX=re.compile('[a-f0-9]{64}')
IMAGE=re.compile('sha256:[a-f0-9]{64}')
KINDS=('workspace','messenger')
class Refused(ValueError):pass
def need(ok):
    if not ok: raise Refused('numbered schema maintenance refused')
def digest(raw):return hashlib.sha256(raw).hexdigest()
def canonical(value):return json.dumps(value,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def hex64(value):return type(value) is str and HEX.fullmatch(value) is not None
def image(value):return type(value) is str and IMAGE.fullmatch(value) is not None
def pin(value):
    need(type(value) is dict and set(value)==set(KINDS) and all(type(n) is int and 1<=n<=1024 for n in value.values()))
    return tuple(value[k] for k in KINDS)
def manifest_steps(entries,old,target):
    # The supplied manifest must be the independently verified authenticated
    # source artifact; this pure check does not grant authority to arbitrary
    # operator-authored migration hashes.
    need(type(entries) is list and len(entries)<=128)
    expected=[(k,v) for k,a,b in zip(KINDS,pin(old),pin(target)) for v in range(a+1,b+1)]
    got=[]
    for e in entries:
        need(type(e) is dict and set(e)=={'kind','version','sqlSHA256','catalogSHA256','aclSHA256','backupCompatibilitySHA256'})
        need(e['kind'] in KINDS and type(e['version']) is int and all(hex64(e[x]) for x in ('sqlSHA256','catalogSHA256','aclSHA256','backupCompatibilitySHA256')))
        got.append((e['kind'],e['version']))
    need(got==expected and bool(expected))
    return digest(canonical(entries))

@dataclass(frozen=True)
class Plan:
    approval_sha:str
    old_release:str
    old_image:str
    target_release:str
    target_image:str
    old_pin:tuple
    target_pin:tuple
    migration_manifest_sha:str
    backup_pair_sha:str
    recovery_proof_sha:str
    expires_at:int

def validate(record,*,source_pin,source_manifest,verified_pair_sha,verified_recovery_sha,approved_plan_sha,now):
    """Inputs named verified/approved must originate from the actual trusted
    source archive, recovery verifier and explicit operator approval channel.
    A matching string from a marker/ENV by itself is not approval.
    """
    need(type(record) is dict and set(record)=={'oldRelease','oldImage','targetRelease','targetImage','oldSchema','targetSchema',
                                               'migrationManifestSHA256','backupPairSHA256','recoveryProofSHA256','expiresAt'})
    need(all(hex64(record[x]) for x in ('oldRelease','targetRelease','migrationManifestSHA256','backupPairSHA256','recoveryProofSHA256')) and
         image(record['oldImage']) and image(record['targetImage']) and record['oldRelease']!=record['targetRelease'] and record['oldImage']!=record['targetImage'])
    old,target=pin(record['oldSchema']),pin(record['targetSchema'])
    need(target==pin(source_pin) and all(b>=a for a,b in zip(old,target)) and target!=old)
    need(record['migrationManifestSHA256']==manifest_steps(source_manifest,record['oldSchema'],record['targetSchema']))
    need(hex64(verified_pair_sha) and hex64(verified_recovery_sha) and record['backupPairSHA256']==verified_pair_sha and record['recoveryProofSHA256']==verified_recovery_sha)
    expires=record['expiresAt'];need(type(now) is int and type(expires) is int and 0<expires-now<=3600)
    actual=digest(canonical(record));need(hex64(approved_plan_sha) and actual==approved_plan_sha)
    return Plan(actual,record['oldRelease'],record['oldImage'],record['targetRelease'],record['targetImage'],old,target,record['migrationManifestSHA256'],verified_pair_sha,verified_recovery_sha,expires)

class Phase(str,Enum):
    APPROVED='approved'
    DRAINING='draining'
    WRITERS_STOPPED='writers-stopped'
    MIGRATION_STARTED='migration-started'
    TARGET_SCHEMA_VERIFIED='target-schema-verified'
    NEW_TEXT_READY='new-text-ready'
    VOICE_RESTORED='voice-restored'
    RECOVERY_REQUIRED='recovery-required'
class Event(str,Enum):
    PRESTOP_REVERIFIED='prestop-reverified'
    VOICE_AND_WRITERS_DRAINED='voice-and-writers-drained'
    BEFORE_FIRST_SQL='before-first-sql'
    TARGET_CATALOG_ACL_LEDGER_VERIFIED='target-catalog-acl-ledger-verified'
    TARGET_TEXT_AND_POST_RECOVERY_VERIFIED='target-text-and-post-recovery-verified'
    TARGET_VOICE_RESTORED='target-voice-restored'
    FAILURE='failure'
@dataclass(frozen=True)
class Transaction:
    plan:Plan
    phase:Phase=Phase.APPROVED
    sql_started:bool=False
    target_verified:bool=False
    text_committed:bool=False

def advance(tx,event,now):
    need(isinstance(tx,Transaction) and isinstance(event,Event) and type(now) is int)
    if event==Event.FAILURE:
        need(tx.phase not in (Phase.VOICE_RESTORED,Phase.RECOVERY_REQUIRED))
        return replace(tx,phase=Phase.RECOVERY_REQUIRED)
    # Expiration prevents new destructive work; already-started migration
    # recovery is not abandoned merely due expiration. Persist the explicit
    # SQL-start marker before any migration dispatch, even if SQL later fails.
    if not tx.sql_started:need(now<tx.plan.expires_at)
    step={(Phase.APPROVED,Event.PRESTOP_REVERIFIED):Phase.DRAINING,
          (Phase.DRAINING,Event.VOICE_AND_WRITERS_DRAINED):Phase.WRITERS_STOPPED,
          (Phase.WRITERS_STOPPED,Event.BEFORE_FIRST_SQL):Phase.MIGRATION_STARTED,
          (Phase.MIGRATION_STARTED,Event.TARGET_CATALOG_ACL_LEDGER_VERIFIED):Phase.TARGET_SCHEMA_VERIFIED,
          (Phase.TARGET_SCHEMA_VERIFIED,Event.TARGET_TEXT_AND_POST_RECOVERY_VERIFIED):Phase.NEW_TEXT_READY,
          (Phase.NEW_TEXT_READY,Event.TARGET_VOICE_RESTORED):Phase.VOICE_RESTORED}.get((tx.phase,event))
    need(step is not None)
    return replace(tx,phase=step,sql_started=tx.sql_started or event==Event.BEFORE_FIRST_SQL,
                   target_verified=tx.target_verified or event==Event.TARGET_CATALOG_ACL_LEDGER_VERIFIED,
                   text_committed=tx.text_committed or event==Event.TARGET_TEXT_AND_POST_RECOVERY_VERIFIED)

def recovery_choice(tx,*,actual_schema,old_catalog_acl_verified=False,target_catalog_acl_verified=False):
    """No old binary after first SQL dispatch, even if old ledger remains.
    New binary only when the exact registered target catalog+ACL+ledger have
    already been verified. Otherwise a separately approved paired DB restore
    or explicit migration recovery is required; no automatic old image.
    """
    need(tx.phase==Phase.RECOVERY_REQUIRED)
    current=pin(actual_schema)
    if not tx.sql_started and current==tx.plan.old_pin and old_catalog_acl_verified is True:
        return 'old-text-only'
    if tx.sql_started and tx.target_verified and current==tx.plan.target_pin and target_catalog_acl_verified is True:
        return 'target-text-only'
    return 'approved-database-recovery-required'
