#!/usr/bin/env bash
# Disposable hosted fixture ONLY. No host publications, default route, real
# accounts, DNS/cert changes, production configs or existing container touches.
set -euo pipefail
stage=hosted-fixture-approval
trap 'echo "Canary fixture failed during: $stage" >&2' ERR
[[ ${GITHUB_ACTIONS:-} == true && ${RUNNER_ENVIRONMENT:-} == github-hosted && ${PHARA_CANARY_REAL_FIXTURE:-} == 1 && $(uname -s) == Linux ]]
stage=docker-local-context
[[ -z ${DOCKER_HOST:-} || $DOCKER_HOST == unix:///var/run/docker.sock ]]
[[ -z ${DOCKER_CONTEXT:-} || $DOCKER_CONTEXT == default ]]
[[ $(docker context inspect default --format '{{.Endpoints.docker.Host}}') == unix:///var/run/docker.sock ]]
stage=nonroot-runner
[[ $# == 0 && $(id -u) != 0 && $(id -g) != 0 ]]
# Verify the canonical *regular executable* rather than the mode of an Ubuntu
# usr-merge symlink. No arbitrary PATH command is passed to sudo.
stage=trusted-readlink
[[ -f /usr/bin/readlink && ! -L /usr/bin/readlink && -x /usr/bin/readlink && $(stat -c %u /usr/bin/readlink) == 0 && $(stat -c %a /usr/bin/readlink) =~ ^[0-7]*[0145][0145]$ ]]
for bin in /usr/bin/sudo /usr/bin/nsenter /usr/bin/setpriv /usr/sbin/ip; do
 stage="trusted-executable-${bin##*/}"
 canonical=$(/usr/bin/readlink -f -- "$bin")
 [[ $canonical =~ ^/usr/(s?bin)/[a-z]+$ && ${canonical##*/} == "${bin##*/}" && -f $canonical && ! -L $canonical && -x $canonical && $(stat -c %u "$canonical") == 0 && $(stat -c %a "$canonical") =~ ^[0-7]*[0145][0145]$ ]]
 case ${bin##*/} in sudo) sudo_bin=$canonical;;nsenter) nsenter_bin=$canonical;;setpriv) setpriv_bin=$canonical;;ip) ip_bin=$canonical;;esac
done
stage=fixture-toolchain
for bin in docker openssl node timeout; do command -v "$bin" >/dev/null; done
stage=fixture-temp
work=$(mktemp -d /tmp/phara-canary-ci.XXXXXXXX); chmod 700 "$work"
label="phara-canary-$(openssl rand -hex 8)"
sfu= pg=
cleanup(){
 code=$?;trap - EXIT INT TERM
 for id in "$pg" "$sfu"; do if [[ -n $id ]];then
   if [[ $id =~ ^[0-9a-f]{64}$ && $(docker inspect -f '{{index .Config.Labels "phara.canary.fixture"}}' "$id") == "$label" ]]; then docker rm -f -v "$id" >/dev/null || code=1; else code=1; fi
 fi;done
 [[ -z $(docker container ls -aq --filter "label=phara.canary.fixture=$label") ]] || code=1
 rm -f -- "$work/voice.yaml" "$work/canary.test" "$work/pg.env"; rmdir -- "$work" || code=1
 exit "$code"
}
trap cleanup EXIT;trap 'exit 130' INT;trap 'exit 143' TERM
stage=pinned-go-compile
# Compile exact repository source in pinned disposable compiler before isolation.
docker run --rm --cap-drop=ALL --security-opt no-new-privileges --user "$(id -u):$(id -g)" -e HOME=/tmp -e GOPATH=/tmp/go -e GOCACHE=/tmp/go-cache -e GOMODCACHE=/tmp/go-mod -v "$GITHUB_WORKSPACE:/src:ro" -v "$work:/out" -w /src \
 golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e go test -c -o /out/canary.test ./internal/messenger
[[ -x $work/canary.test ]]
stage=synthetic-secret-generation
export PHARA_CANARY_KEY="canary-fixture-$(openssl rand -hex 8)" PHARA_CANARY_SECRET="$(openssl rand -hex 32)"
pgpass=$(openssl rand -hex 32)
printf 'POSTGRES_DB=phara_messenger_fixture\nPOSTGRES_USER=phara\nPOSTGRES_PASSWORD=%s\n' "$pgpass" > "$work/pg.env";chmod 600 "$work/pg.env"
export PHARA_TEST_MESSENGER_DATABASE_URL="postgres://phara:$pgpass@127.0.0.1:5432/phara_messenger_fixture?sslmode=disable"
sed -e "s/REPLACE_SYNTHETIC_KEY/$PHARA_CANARY_KEY/g" -e "s/REPLACE_WITH_RANDOM_SYNTHETIC_SECRET_AT_LEAST_32_BYTES/$PHARA_CANARY_SECRET/g" -e 's/max_participants: 8/max_participants: 2/' deploy/livekit-voice-spike.example.yaml > "$work/voice.yaml"
chmod 644 "$work/voice.yaml"
# Existing exact LiveKit pin and loopback config. Unlike full media fixture,
# network mode none has only lo; PG shares this private namespace, not host.
stage=isolated-sfu-start
sfu=$(docker run -d --name "$label-sfu" --label "phara.canary.fixture=$label" --network none --cap-drop ALL --security-opt no-new-privileges --memory 512m --cpus 2 -v "$work/voice.yaml:/etc/livekit/voice.yaml:ro" livekit/livekit-server:v1.14.1@sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c --config /etc/livekit/voice.yaml)
[[ $sfu =~ ^[0-9a-f]{64}$ ]]
stage=isolated-pg-start
pg=$(docker run -d --name "$label-pg" --label "phara.canary.fixture=$label" --network "container:$sfu" --security-opt no-new-privileges --memory 512m --cpus 1 --env-file "$work/pg.env" postgres:17.12 postgres -c listen_addresses=127.0.0.1)
[[ $pg =~ ^[0-9a-f]{64}$ ]]
stage=container-identity-and-no-published-ports
for id in "$sfu" "$pg";do
 [[ $(docker inspect -f '{{index .Config.Labels "phara.canary.fixture"}}' "$id") == "$label" ]]
 [[ $(docker inspect -f '{{.HostConfig.Privileged}}' "$id") == false ]]
 bindings=$(docker inspect -f '{{json .HostConfig.PortBindings}}' "$id");[[ $bindings == null || $bindings == '{}' ]]
done
[[ $(docker inspect -f '{{.HostConfig.NetworkMode}}' "$sfu") == none && $(docker inspect -f '{{.HostConfig.NetworkMode}}' "$pg") == container:$sfu ]]
stage=namespace-identity
pid=$(docker inspect -f '{{.State.Pid}}' "$sfu");pgpid=$(docker inspect -f '{{.State.Pid}}' "$pg");[[ $pid =~ ^[1-9][0-9]+$ && $pgpid =~ ^[1-9][0-9]+$ ]]
export PHARA_CANARY_HOST_NS=$(readlink /proc/self/ns/net)
export PHARA_CANARY_EXPECTED_NS=$("$sudo_bin" -n /usr/bin/readlink "/proc/$pid/ns/net")
[[ $PHARA_CANARY_EXPECTED_NS =~ ^net:\[[0-9]+\]$ && $PHARA_CANARY_EXPECTED_NS != "$PHARA_CANARY_HOST_NS" && $PHARA_CANARY_EXPECTED_NS == $("$sudo_bin" -n /usr/bin/readlink "/proc/$pgpid/ns/net") ]]
stage=namespace-topology-no-default-route
# Read-only exact topology verification before any test socket opens.
[[ $("$sudo_bin" -n "$nsenter_bin" --target "$pid" --net -- "$ip_bin" -o link show | awk -F': ' '{print $2}') == lo ]]
[[ -z $("$sudo_bin" -n "$nsenter_bin" --target "$pid" --net -- "$ip_bin" -4 route show default) && -z $("$sudo_bin" -n "$nsenter_bin" --target "$pid" --net -- "$ip_bin" -6 route show default) ]]
stage=pg-readiness
for ((i=0;i<30;i++)); do if docker exec "$pg" pg_isready -h 127.0.0.1 -U phara -d phara_messenger_fixture >/dev/null 2>&1;then break;fi;sleep 1;done
docker exec "$pg" pg_isready -h 127.0.0.1 -U phara -d phara_messenger_fixture >/dev/null
export PHARA_CANARY_NODE=$(command -v node);[[ $PHARA_CANARY_NODE == /* ]]
export PLAYWRIGHT_BROWSERS_PATH=${PLAYWRIGHT_BROWSERS_PATH:-$HOME/.cache/ms-playwright}
# Run pinned compiled test and child browser as actual nonroot runner user,
# zero caps/no-new-privs, isolated net namespace only. No shell is elevated.
stage=actual-pg-sfu-browser-test
timeout --signal=TERM --kill-after=10s 120s "$sudo_bin" -n --preserve-env=HOME,GITHUB_ACTIONS,RUNNER_ENVIRONMENT,PHARA_CANARY_REAL_FIXTURE,PHARA_CANARY_HOST_NS,PHARA_CANARY_EXPECTED_NS,PHARA_TEST_MESSENGER_DATABASE_URL,PHARA_CANARY_KEY,PHARA_CANARY_SECRET,PHARA_CANARY_NODE,PLAYWRIGHT_BROWSERS_PATH \
 "$nsenter_bin" --target "$pid" --net -- "$setpriv_bin" --reuid "$(id -u)" --regid "$(id -g)" --clear-groups --bounding-set=-all --inh-caps=-all --ambient-caps=-all --no-new-privs -- "$work/canary.test" -test.v -test.run '^TestVoiceCanaryRealPGAndSFUMediaReview$' -test.timeout 100s
