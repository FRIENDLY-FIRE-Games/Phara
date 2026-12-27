#!/usr/bin/env python3
"""Real hosted Docker archive/inspect/load contract, isolated scratch fixtures only."""
import gzip
import importlib.util
import pathlib
import secrets
import subprocess
import tempfile

spec = importlib.util.spec_from_file_location('image_identity', pathlib.Path(__file__).with_name('verify-deploy-images.py'))
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)


def docker(*args):
    return subprocess.run(['docker', *args], check=True, stdout=subprocess.PIPE, timeout=120).stdout


def require(condition, message):
    if not condition:
        raise AssertionError(message)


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
                docker('build', '--network', 'none', '--platform', 'linux/amd64', '--label', m.REVISION + '=' + commit,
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
            require(m.inspect_image(tags['app']) == identities['backup']['identity'], 'drifted tag overwritten')

            docker('image', 'rm', tags['app'], tags['backup'])
            for tag in tags.values():
                require(m.inspect_image(tag) is None, 'fixture tag removal failed')
            m.ensure(stage, commit, observed_runner)
            require(operations == list(m.ARCHIVES.values()), 'missing pair must load both exact archives')
            for kind, tag in tags.items():
                require(m.inspect_image(tag) == identities[kind]['identity'], 'loaded image identity differs from archive')
            operations.clear()
            m.ensure(stage, commit, observed_runner)
            require(not operations, 'loaded pair must be reusable with zero loads')
            print('Real Docker archive, exact reuse, mismatch refusal, and missing-pair load PASS')
        finally:
            # Never prune or remove any existing image or other tag. Each
            # candidate was proven absent before this test created it.
            for tag in tags.values():
                if m.inspect_image(tag) is not None:
                    docker('image', 'rm', tag)


if __name__ == '__main__':
    main()
