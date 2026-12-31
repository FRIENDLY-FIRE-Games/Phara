#!/usr/bin/env python3
"""Ordinary hosted deployment entry; disabled unless explicit producer+repo gate.

Return 0 only for acknowledged exact commit+cleanup; 10 permits original full
upload before any finalize and after current main/cleanup proof. Other return
codes terminate; never fall back after uncertain finalization.
"""
import argparse
import importlib.util
import os
from pathlib import Path
import sys
import time

spec=importlib.util.spec_from_file_location('archive_delta_sender',Path(__file__).with_name('archive-delta-ssh-review.py'))
sender=importlib.util.module_from_spec(spec);spec.loader.exec_module(sender)
FALLBACK_LIMIT_SECONDS=120


def require(ok,message):
    if not ok:raise sender.stage.Invalid(message)


def run_reviewed(transport,artifact_stage,source,receipt_pin,bundle,manifest,bundle_pin,main_check=sender.current_main_sha):
    start=time.monotonic()
    require(main_check()==source,'source no longer current main before capability check')
    if not sender.capability_probe(transport,source,receipt_pin,manifest,bundle_pin):
        require(main_check()==source,'source no longer current main after disabled capability check')
        print('Archive delta not installed; use original verified full upload')
        return 10
    try:
        sent=sender.orchestrate(transport,artifact_stage,source,receipt_pin,bundle,manifest,bundle_pin,main_check)
    except sender.PrewriteFailure as exc:
        if exc.safe_full_fallback and time.monotonic()-start<=FALLBACK_LIMIT_SECONDS and main_check()==source:
            print('Archive delta stopped before finalization; exact stage cleaned; use original verified full upload')
            return 10
        raise
    print(f'Archive delta exact release acknowledged; archive bytes transmitted={sent}')
    return 0


def main():
    p=argparse.ArgumentParser();p.add_argument('--artifact-stage',required=True,type=Path);p.add_argument('--source',required=True);p.add_argument('--receipt-sha',required=True);p.add_argument('--host',required=True);p.add_argument('--user',required=True);p.add_argument('--port',required=True,type=int);p.add_argument('--key-path',required=True,type=Path);p.add_argument('--known-hosts-path',required=True,type=Path);args=p.parse_args()
    require(os.environ.get('RUNNER_ENVIRONMENT')=='github-hosted' and os.environ.get('GITHUB_REPOSITORY')=='FRIENDLY-FIRE-Games/Phara' and os.environ.get('GITHUB_REF')=='refs/heads/main' and os.environ.get('GITHUB_SHA')==args.source and os.environ.get('PHARA_ARCHIVE_DELTA_ENABLED')=='1' and os.environ.get('PHARA_ARCHIVE_MODE')=='delta','ordinary archive delta capability not selected')
    require('VPS_SSH_KEY' not in os.environ and 'VPS_KNOWN_HOSTS' not in os.environ,'raw SSH credential environment prohibited')
    repo=Path.cwd().resolve();artifact=args.artifact_stage.resolve()
    require(artifact==Path(os.environ['RUNNER_TEMP']).resolve(),'artifact stage not exact hosted runner temp')
    bundle,manifest,bundle_pin,bootstrap=sender.make_git_bundle(repo,artifact,args.source,args.receipt_sha)
    transport=sender.SshTransport(args.host,args.user,args.port,args.key_path,args.known_hosts_path,bootstrap)
    return run_reviewed(transport,artifact,args.source,args.receipt_sha,bundle,manifest,bundle_pin)


if __name__=='__main__':
    sys.dont_write_bytecode=True
    try:sys.exit(main())
    except sender.UncertainRelease as exc:
        print(str(exc),file=sys.stderr);sys.exit(2)
    except (sender.PrewriteFailure,sender.stage.Invalid,sender.delta.Invalid,sender.delta.ver.Invalid,OSError,ValueError) as exc:
        print('Archive delta stopped; no automatic full retry: '+str(exc),file=sys.stderr);sys.exit(1)
