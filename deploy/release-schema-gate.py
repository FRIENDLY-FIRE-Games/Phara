#!/usr/bin/env python3
"""Source-pinned ordinary release schema boundary (not a migration runner)."""
import json
import sys

# Update ONLY alongside a separately reviewed registered migration, canonical
# catalog/ACL/backup/restore changes and explicit maintenance approval. Never
# infer desired versions from database MAX(), environment or marker inputs.
# Promoted target: ordinary deployment must refuse live72/11 before stop.
# This exact target source is installed only through separately reviewed paired maintenance.
CURRENT={'workspace':74,'messenger':13}
LEGACY_ENABLED={'workspace':69,'messenger':9}
SERVICES={
    'workspace':('postgres','phara','phara','phara_schema_migrations'),
    'messenger':('messenger-postgres','messenger','phara_messenger_bootstrap','messenger_schema_migrations'),
}

def valid_pin(value):
    return type(value) is dict and set(value)==set(CURRENT) and all(type(n) is int and 1<=n<=1024 for n in value.values())

def ordinary_pin():
    return dict(CURRENT)

def enabled_pin(record):
    # Old exact enabled markers without an explicit schema were produced only
    # by the reviewed 69/9 ordinary version. Never reinterpret them as latest.
    value=record.get('schema',LEGACY_ENABLED)
    if not valid_pin(value):
        raise ValueError('invalid enabled schema pin')
    return dict(value)

def same_schema(enabled,target):
    # The ordinary voice path must not span numbered migration transitions;
    # neither a future schema nor a user supplied pin permits old rollback.
    return valid_pin(enabled) and valid_pin(target) and enabled==target==CURRENT

def sql(kind):
    if kind not in SERVICES:
        raise ValueError('unknown ledger')
    service,db,role,table=SERVICES[kind]
    n=CURRENT[kind]
    if not valid_pin(CURRENT):
        raise ValueError('invalid source schema pin')
    return f"SELECT current_database()='{db}' AND current_user='{role}' AND session_user='{role}' AND (SELECT array_agg(version ORDER BY version)=ARRAY(SELECT generate_series(1,{n})) FROM public.{table})"

if __name__=='__main__':
    if len(sys.argv)!=2:sys.exit('schema release gate requires one fixed operation')
    op=sys.argv[1]
    if op=='workspace-sql':print(sql('workspace'))
    elif op=='messenger-sql':print(sql('messenger'))
    elif op=='workspace-label':print('M%03d'%CURRENT['workspace'])
    elif op=='messenger-label':print('M%03d'%CURRENT['messenger'])
    elif op=='pin':print(json.dumps(CURRENT,sort_keys=True,separators=(',',':')))
    else:sys.exit('unknown schema release gate operation')
