#!/usr/bin/env python3
"""Authenticated source registry for exact independently measured numbered maintenance.

Add a transition only with the actual registered migration SQL, independently
measured catalog/ACL/backup compatibility pins, and verified recovery helper
stacks. No automatic registration or inference from a database version.
"""
# Released M069 compatibility invariant retained for subsequent catalogue
# checks. Not an automatically authorized old->new maintenance transition.
M069={
    'sqlSHA256':'52fc5d4d27361fa38c2892c3e8c6ba5c748233866d8f59c8399844ea18fbc42f',
    'catalogSHA256':'205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3',
    'aclQuerySHA256':'ae5203d0e356245673803e46590949827d7b1e843a5934952aaa11092b7ed44b',
}
# Exact proposed 71/9 -> 72/10 is intentionally NOT registered here until
# normal CLI/normal helper paired evidence (not the fixed synthetic helper run).
PENDING_QUIET_REVIEW='deploy/schema-guards/m071-m072-m010-pending-registry.json'
# Exact 69/9 -> 71/9 only, from isolated paired measurement run52766515963.
# An authenticated source registry is not live operator authorization.
REGISTERED_TRANSITIONS=({'oldSchema': {'messenger': 9, 'workspace': 69},
  'targetSchema': {'messenger': 9, 'workspace': 71},
  'steps': [{'kind': 'workspace',
             'version': 70,
             'sqlPath': 'cmd/phara/migrations/070_presence_status.sql',
             'sqlSHA256': '7e88e35b6d2c88fb31a4747208276a6f6c6b06e0f7eacec44646a0facd4d4178',
             'catalogSHA256': '86adf2faa62555a77d7671dc7d62b05257359ac11ce77529dd49b7be2ec24675',
             'aclSHA256': '93becbe895158a400def9d33bcba3987b855d586fa32c24b4afeecf8d583cfd5',
             'backupCompatibilityPath': 'deploy/schema-guards/m069-m071-backup-compatibility.json',
             'backupCompatibilitySHA256': '066feb68dbf787aa4ec6668a956be3cabe42feb6706c911b561005926c002ec6',
             'approvalSHA256': '86adf2faa62555a77d7671dc7d62b05257359ac11ce77529dd49b7be2ec24675'},
            {'kind': 'workspace',
             'version': 71,
             'sqlPath': 'cmd/phara/migrations/071_visual_board_r0.sql',
             'sqlSHA256': 'bbee48ee2f31db354a4a22845fa7dd8307a33fccb48913251decabce90b9ec0d',
             'catalogSHA256': '41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01',
             'aclSHA256': '294ec384fab21cfd14101fbad9be86147f2b61d7f2eb56c126cc0c63f593d955',
             'backupCompatibilityPath': 'deploy/schema-guards/m069-m071-backup-compatibility.json',
             'backupCompatibilitySHA256': '066feb68dbf787aa4ec6668a956be3cabe42feb6706c911b561005926c002ec6',
             'approvalSHA256': '41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01'}],
  'oldChecks': [{'kind': 'workspace',
                 'type': 'catalog',
                 'role': 'phara',
                 'queryPath': 'internal/schema71/sql/voice-m069-catalog.query',
                 'querySHA256': '77b2c27fb2fc02e3bbbc6da7f8a44c977b63986b63446fb819a43b5daacb1524',
                 'expected': '205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3'},
                {'kind': 'workspace',
                 'type': 'acl',
                 'role': 'phara',
                 'queryPath': 'internal/schema71/sql/voice-m069-owner-acl.query',
                 'querySHA256': 'ae5203d0e356245673803e46590949827d7b1e843a5934952aaa11092b7ed44b',
                 'expected': 't'},
                {'kind': 'workspace',
                 'type': 'acl',
                 'role': 'phara',
                 'queryPath': 'internal/schema71/sql/workspace-historical-acl-69.query',
                 'querySHA256': '626e6e6d343d3a4fcbf442c5cff5a16723089447a8dc47dba4f2bc496eac61d2',
                 'expected': 't'},
                {'kind': 'messenger',
                 'type': 'catalog',
                 'role': 'phara_messenger',
                 'queryPath': 'internal/schema71/sql/messenger-nine-catalog.query',
                 'querySHA256': '6d3f1230c08b547b34f9c818c2c756757dcd2c1b4c9e030dcbe2b3d0ecf7d602',
                 'expected': '67c59b82440cb163b54958454952a2401470826b98e2b9d0a58d3f8f520a4879'},
                {'kind': 'messenger',
                 'type': 'acl',
                 'role': 'phara_messenger',
                 'queryPath': 'internal/schema71/sql/messenger-nine-acl.query',
                 'querySHA256': '5dc8787e2c5e9cbed4c83fdba12b55249901c8e2435014c7edd61e72ea7cb45b',
                 'expected': 't'}],
  'targetChecks': [{'kind': 'workspace',
                    'type': 'catalog',
                    'role': 'phara',
                    'queryPath': 'internal/schema71/sql/voice-m069-catalog.query',
                    'querySHA256': '77b2c27fb2fc02e3bbbc6da7f8a44c977b63986b63446fb819a43b5daacb1524',
                    'expected': '205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3'},
                   {'kind': 'workspace',
                    'type': 'acl',
                    'role': 'phara',
                    'queryPath': 'internal/schema71/sql/workspace-voice-target-acl.query',
                    'querySHA256': '1e83967dcbe8357e05a489ef1d70d2b9b02fcb1f73b31e3d09be5fdd80561c7b',
                    'expected': 't'},
                   {'kind': 'workspace',
                    'type': 'acl',
                    'role': 'phara',
                    'queryPath': 'internal/schema71/sql/workspace-historical-acl-71.query',
                    'querySHA256': '232c2f71a18e4a48a15588a85b3fed7e2037bdad23c44618ebde97761b584353',
                    'expected': 't'},
                   {'kind': 'workspace',
                    'type': 'catalog',
                    'role': 'phara',
                    'queryPath': 'internal/schema71/sql/presence-target-catalog.query',
                    'querySHA256': '20f59a687534d56b51c3b181d5b4b2bbb3285f71c2372327c24f7febb292824e',
                    'expected': '86adf2faa62555a77d7671dc7d62b05257359ac11ce77529dd49b7be2ec24675'},
                   {'kind': 'workspace',
                    'type': 'acl',
                    'role': 'phara',
                    'queryPath': 'internal/schema71/sql/presence-target-acl.query',
                    'querySHA256': '93becbe895158a400def9d33bcba3987b855d586fa32c24b4afeecf8d583cfd5',
                    'expected': 't'},
                   {'kind': 'workspace',
                    'type': 'catalog',
                    'role': 'phara',
                    'queryPath': 'internal/schema71/sql/board-target-catalog.query',
                    'querySHA256': 'b216ed04d2782d9edc2f341825ab785295a48168ef9dafe8301aaa71a0b9444c',
                    'expected': '41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01'},
                   {'kind': 'workspace',
                    'type': 'acl',
                    'role': 'phara',
                    'queryPath': 'internal/schema71/sql/board-target-acl.query',
                    'querySHA256': '294ec384fab21cfd14101fbad9be86147f2b61d7f2eb56c126cc0c63f593d955',
                    'expected': 't'},
                   {'kind': 'messenger',
                    'type': 'catalog',
                    'role': 'phara_messenger',
                    'queryPath': 'internal/schema71/sql/messenger-nine-catalog.query',
                    'querySHA256': '6d3f1230c08b547b34f9c818c2c756757dcd2c1b4c9e030dcbe2b3d0ecf7d602',
                    'expected': '67c59b82440cb163b54958454952a2401470826b98e2b9d0a58d3f8f520a4879'},
                   {'kind': 'messenger',
                    'type': 'acl',
                    'role': 'phara_messenger',
                    'queryPath': 'internal/schema71/sql/messenger-nine-acl.query',
                    'querySHA256': '5dc8787e2c5e9cbed4c83fdba12b55249901c8e2435014c7edd61e72ea7cb45b',
                    'expected': 't'}],
  'backupStacks': {'old': {'workspace': '34b9b0e7ee25eb7ebc8f9642eed958b5830ea20fb474836f3b367ba889b181ab',
                           'messenger': '904b4c5f805d936f2d5fcf3d473d7c0a4752ca6b25af2a1a4d3d933a2e69b402'},
                   'target': {'workspace': '38aeaf88681ffbab07b04fface52450c384e24deed6f10ba44304d8fbee6b2f5',
                              'messenger': '904b4c5f805d936f2d5fcf3d473d7c0a4752ca6b25af2a1a4d3d933a2e69b402'}}},)

if __name__=='__main__':
    import importlib.util
    import pathlib
    import sys
    if sys.argv[1:]!=['--archive-paths']:sys.exit('unknown registered maintenance operation')
    root=pathlib.Path(__file__).resolve().parent.parent
    spec=importlib.util.spec_from_file_location('schema_maintenance_source',root/'deploy/schema-maintenance-source.py')
    module=importlib.util.module_from_spec(spec);spec.loader.exec_module(module)
    paths=set()
    for entry in REGISTERED_TRANSITIONS:
        validated,_,_=module.registry_entry(root,REGISTERED_TRANSITIONS,entry['oldSchema'],entry['targetSchema'])
        for step in validated['steps']:paths.update((step['sqlPath'],step['backupCompatibilityPath']))
        for key in ('oldChecks','targetChecks'):
            paths.update(c['queryPath'] for c in validated[key])
    for path in sorted(paths):print(path)
