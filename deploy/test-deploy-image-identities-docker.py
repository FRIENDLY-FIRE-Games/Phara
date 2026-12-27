#!/usr/bin/env python3
"""Real hosted Docker archive/inspect/load contract, isolated scratch fixtures only."""
import gzip
import hashlib
import importlib.util
import os
import json
import pathlib
import secrets
import subprocess
import tempfile

spec = importlib.util.spec_from_file_location('image_identity', pathlib.Path(__file__).with_name('verify-deploy-images.py'))
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)
prune_spec = importlib.util.spec_from_file_location('image_cleanup', pathlib.Path(__file__).with_name('prune-phara-images.py'))
prune = importlib.util.module_from_spec(prune_spec)
prune_spec.loader.exec_module(prune)


def docker(*args):
    return subprocess.run(['docker', *args], check=True, stdout=subprocess.PIPE, timeout=120).stdout


def require(condition, message):
    if not condition:
        raise AssertionError(message)


def write_fixture_configuration(root, tags):
    (root / '.env').write_text('PHARA_IMAGE='+tags['app']+'\nPHARA_MESSENGER_BACKUP_IMAGE='+tags['backup']+'\n', encoding='utf-8')


def check_containerd_pruning(stage, context, commit, tags, target_runner, target_docker):
    # A fresh isolated target already contains only the fixture's current pair.
    # Produce two separately addressed old classic-save images; only these two
    # may be removed by the real production selection function.
    old_commit=secrets.token_hex(20)
    old_tags={kind:repo+':'+old_commit for kind,repo in m.REPOS.items()}
    unrecorded='phara:'+secrets.token_hex(20)
    all_old=[*old_tags.values(),unrecorded]
    for tag in all_old:
        require(m.inspect_image(tag) is None and m.inspect_image(tag,target_runner) is None,
                'unexpected old fixture tag')
    container_name='phara-prune-fixture-'+secrets.token_hex(12)
    own_container=False
    def target_read(*args):return target_docker(*args).decode()
    try:
        root=stage/'prune-root';root.mkdir()
        old_stage=stage/'obsolete';old_stage.mkdir()
        for kind,tag in old_tags.items():
            (context/'fixture').write_text(old_commit+':'+kind,encoding='utf-8')
            docker('build','--network','none','--platform','linux/amd64','--provenance=false','--label',
                   m.REVISION+'='+old_commit,'--tag',tag,str(context))
            path=old_stage/m.ARCHIVES[kind]
            with gzip.open(path,'wb') as archive:archive.write(docker('image','save',tag))
        app,backup=(m.archive_hash(old_stage/m.ARCHIVES[k])[0] for k in ('app','backup'))
        m.derive(old_stage,old_commit,app,backup,'1','1','1','0'*64)
        receipt_sha=hashlib.sha256((old_stage/m.RECEIPT).read_bytes()).hexdigest()
        prune.load_and_record(root,old_stage,old_commit,receipt_sha,m,target_runner,target_read)
        provenance=prune.read_provenance(root)
        require(set(provenance)==set(old_tags.values()),'only actual verified archive loads receive provenance')
        prune.load_and_record(root,old_stage,old_commit,receipt_sha,m,target_runner,target_read)
        require(prune.read_provenance(root)==provenance,'reusing an existing tag must not change proof')
        for tag in old_tags.values():
            loaded=m.inspect_image(tag,target_runner)
            aliases,digests=prune.inspected_tag(target_read,tag,loaded['id'])
            require(aliases=={tag} and digests,'without local proof the generated digest remains protected')
            aliases,digests=prune.inspected_tag(target_read,tag,loaded['id'],provenance)
            require(aliases=={tag} and not digests,'recorded exact local digest eligible')
        # An independently loaded third exact canonical image has the same
        # generated alias metadata, but no authenticated local load proof.
        (context/'fixture').write_text(unrecorded,encoding='utf-8')
        docker('build','--network','none','--platform','linux/amd64','--provenance=false','--label',
               m.REVISION+'='+unrecorded.split(':')[1],'--tag',unrecorded,str(context))
        path=stage/'unrecorded.tar.gz'
        with gzip.open(path,'wb') as archive:archive.write(docker('image','save',unrecorded))
        target_docker('image','load','--input',str(path))
        absent_proof=m.inspect_image(unrecorded,target_runner)
        _,protected=prune.inspected_tag(target_read,unrecorded,absent_proof['id'],provenance)
        require(protected,'an unrecorded own manifest digest must stay protected')
        # Docker create records a stopped container reference; nothing is run.
        target_docker('container','create','--name',container_name,'--network','none','--entrypoint','/fixture',tags['app'])
        own_container=True
        write_fixture_configuration(root,tags)
        removed=[]
        def run(*args):
            if args[:2]==('image','rm'):
                require(args[2:4]==('--no-prune','--') and args[4] in old_tags.values(),
                        'refuse any nonfixture or forced removal')
                removed.append(args[4])
            return target_read(*args)
        count,error=prune.prune(commit,root,run,{})
        require(error is None and count==2 and set(removed)==set(old_tags.values()),'obsolete exact containerd tags were not removed')
        require(prune.read_provenance(root)=={},'consumed proof remained after deletion')
        for tag in old_tags.values():require(m.inspect_image(tag,target_runner) is None,'obsolete tag remains')
        for tag in [*tags.values(),unrecorded]:require(m.inspect_image(tag,target_runner) is not None,'protected fixture image removed')
        print('Real isolated containerd authenticated local provenance cleanup removed only two obsolete unreferenced recorded tags PASS')
    finally:
        if own_container:target_docker('container','rm',container_name)
        for tag in all_old:
            if m.inspect_image(tag,target_runner) is not None:target_docker('image','rm',tag)
            if m.inspect_image(tag) is not None:docker('image','rm',tag)


def main():
    # No production SHA or images, no external layers, no registry, no container
    # execution, no secrets. The random tag belongs only to this fixture.
    commit = secrets.token_hex(20)
    tags = {kind: repo + ':' + commit for kind, repo in m.REPOS.items()}
    for tag in tags.values():
        require(m.inspect_image(tag) is None, 'fixture tag already exists')
    operations = []

    def observed_runner(args, **kwargs):
        # Observe, but never substitute a fake Docker API response.
        if args[:3] == ['docker', 'image', 'load']:
            operations.append(pathlib.Path(args[-1]).name)
        return subprocess.run(args, **kwargs)

    with tempfile.TemporaryDirectory(prefix='phara-deploy-docker-contract-') as tmp:
        stage = pathlib.Path(tmp)
        context = stage / 'context'
        context.mkdir()
        (context / 'Dockerfile').write_text('FROM scratch\nCOPY fixture /fixture\nUSER 10001:10001\n', encoding='utf-8')
        try:
            for kind, tag in tags.items():
                (context / 'fixture').write_text(commit + ':' + kind, encoding='utf-8')
                docker('build', '--network', 'none', '--platform', 'linux/amd64', '--provenance=false', '--label', m.REVISION + '=' + commit,
                       '--tag', tag, str(context))
                path = stage / m.ARCHIVES[kind]
                # Match the production docker image save | gzip format. The
                # fixture is tiny, so memory is bounded by the generated image.
                with gzip.open(path, 'wb') as archive:
                    archive.write(docker('image', 'save', tag))
            app_sha, _ = m.archive_hash(stage / m.ARCHIVES['app'])
            backup_sha, _ = m.archive_hash(stage / m.ARCHIVES['backup'])
            require(app_sha != backup_sha, 'fixtures must have distinct image content')
            m.derive(stage, commit, app_sha, backup_sha, '1', '1', '1', '0' * 64)
            identities = m.verified_receipt(stage, commit)
            require(identities['app']['identity'] != identities['backup']['identity'], 'fixtures must have distinct image identities')
            m.ensure(stage, commit, observed_runner)
            require(not operations, 'exact loaded pair must perform zero loads')

            # Real tag drift, with the same revision label but a different
            # config/diff ID, must not be overwritten. Backup remains present.
            docker('image', 'tag', tags['backup'], tags['app'])
            try:
                m.ensure(stage, commit, observed_runner)
            except m.Invalid as error:
                require(str(error) == 'existing deployment image identity mismatch', 'unexpected mismatch error')
            else:
                raise AssertionError('drifted tag unexpectedly accepted')
            require(not operations, 'tag drift must not perform any load')
            require(m.matches_identity({**identities['backup'], 'tag':tags['app']}, m.inspect_image(tags['app'])), 'drifted tag overwritten')

            docker('image', 'rm', tags['app'], tags['backup'])
            for tag in tags.values():
                require(m.inspect_image(tag) is None, 'fixture tag removal failed')
            m.ensure(stage, commit, observed_runner)
            require(operations == list(m.ARCHIVES.values()), 'missing pair must load both exact archives')
            for kind, tag in tags.items():
                require(m.matches_identity(identities[kind], m.inspect_image(tag)), 'loaded image identity differs from archive')
            operations.clear()
            m.ensure(stage, commit, observed_runner)
            require(not operations, 'loaded pair must be reusable with zero loads')
            print('Real Docker archive, exact reuse, mismatch refusal, and missing-pair load PASS')
            target = os.environ.get('PHARA_TEST_CONTAINERD_HOST')
            if target:
                require(os.environ.get('RUNNER_ENVIRONMENT') == 'github-hosted' and os.environ.get('CI') == 'true',
                        'containerd cross-store test requires a disposable hosted runner')
                root = pathlib.Path(os.environ['RUNNER_TEMP']).resolve()
                socket = pathlib.Path(target.removeprefix('unix://')).resolve()
                require(target.startswith('unix://') and socket.parent.parent == root and
                        socket.parent.name.startswith('phara-image-store.') and socket.name == 'docker.sock',
                        'target must be the owned isolated socket')
                env = {**os.environ, 'DOCKER_HOST':target}
                env.pop('DOCKER_CONTEXT', None)
                target_ops=[]
                def target_runner(args, **kwargs):
                    if args[:3] == ['docker','image','load']:
                        target_ops.append(pathlib.Path(args[-1]).name)
                    return subprocess.run(args, env=env, **kwargs)
                def target_docker(*args):
                    return target_runner(['docker',*args],check=True,stdout=subprocess.PIPE,timeout=120).stdout
                driver=json.loads(target_docker('info','--format','{{json .DriverStatus}}'))
                require(['driver-type','io.containerd.snapshotter.v1'] in driver, 'target is not a containerd image store')
                for kind,tag in tags.items():
                    require(m.inspect_image(tag)['id']==identities[kind]['identity']['id'],
                            'source must be classic config-addressed Docker')
                    require(identities[kind]['manifest'] is not None, 'source archive must have exact manifest descriptor')
                    require(m.inspect_image(tag,target_runner) is None,'unexpected pre-existing isolated tag')
                try:
                    m.ensure(stage,commit,target_runner)
                    require(target_ops==list(m.ARCHIVES.values()),'cross-store missing pair must load exact archives')
                    for kind,tag in tags.items():
                        actual=m.inspect_image(tag,target_runner)
                        require(actual['id']==identities[kind]['manifest']['digest'],'containerd must use exact archive manifest digest')
                        require(m.matches_identity(identities[kind],actual,target_runner),'containerd identity differs from archive')
                    target_ops.clear();m.ensure(stage,commit,target_runner)
                    require(not target_ops,'containerd pair must reuse with zero loads')
                    check_containerd_pruning(stage,context,commit,tags,target_runner,target_docker)
                    target_ops.clear()
                    target_docker('image','tag',tags['backup'],tags['app'])
                    try:m.ensure(stage,commit,target_runner)
                    except m.Invalid as error:require(str(error)=='existing deployment image identity mismatch','unexpected target drift error')
                    else:raise AssertionError('drifted containerd tag accepted')
                    require(not target_ops,'containerd drift must not load images')
                    print('Real classic Docker-save -> isolated containerd manifest-addressed load/reuse/drift refusal PASS')
                finally:
                    for tag in tags.values():
                        if m.inspect_image(tag,target_runner) is not None:
                            target_docker('image','rm',tag)

        finally:
            # Never prune or remove any existing image or other tag. Each
            # candidate was proven absent before this test created it.
            for tag in tags.values():
                if m.inspect_image(tag) is not None:
                    docker('image', 'rm', tag)


if __name__ == '__main__':
    main()
