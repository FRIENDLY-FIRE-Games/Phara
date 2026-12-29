#!/usr/bin/env python3
"""Create a review-only helper copy for one synthetic hosted schema68 fixture.
Never change the actual restore helper, its admitted schemas or its M066 hash.
"""
from pathlib import Path
import hashlib, os, sys
if os.environ.get('GITHUB_ACTIONS')!='true' or os.environ.get('RUNNER_ENVIRONMENT')!='github-hosted':
    raise SystemExit('dedicated hosted synthetic fixture only')
root=Path(__file__).resolve().parents[2]
base=(root/'deploy/workspace-local-backup.py').read_text(encoding='utf-8')
policy=(root/'deploy/load/workspace-ranked-restore-acl-68-review.sql').read_text(encoding='utf-8')
assert "MAX_REVIEWED_RESTORE_SCHEMA=67" in base and "M066_BODY_SHA256='a8746f1caa9dd6212fe24aace2c1669b41aebdd650f1795c181c501028b5fcdd'" in base
for old,new in [
    ('MAX_REVIEWED_RESTORE_SCHEMA=67','MAX_REVIEWED_RESTORE_SCHEMA=68'),
    ('expected NOT BETWEEN 49 AND 67','expected NOT BETWEEN 49 AND 68'),
    ("current_setting('phara.restore_acl_expected_schema')::integer NOT IN (66,67)","current_setting('phara.restore_acl_expected_schema')::integer NOT IN (66,67,68)"),
    ('    # Separate single transaction against the still-isolated target;', '    if schema==68:\n        sql+='+repr('\n'+policy)+'\n    # Separate single transaction against the still-isolated target;')]:
    if base.count(old)!=1: raise SystemExit('exact production helper seam changed')
    base=base.replace(old,new,1)
# Only a fresh temp fixture file may be created. No installed path, no helper overwrite.
path=Path(sys.argv[1]).resolve(); temp=Path(os.environ['RUNNER_TEMP']).resolve()
if temp not in path.parents or path.name!='rank-review-helper.py': raise SystemExit('unexpected fixture copy path')
with path.open('x',encoding='utf-8') as f:f.write(base)
print('PASS provisional helper copy extends only exact schema68; original unchanged, M066 hash/metadata/ACL guard preserved')
