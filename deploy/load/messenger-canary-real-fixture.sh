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
: > "$work/empty.env"
composition=(docker compose --env-file "$work/empty.env" --project-name "$label" -f "$work/compose.yaml")
[[ -z $(docker container ls -aq --filter "label=com.docker.compose.project=$label") && -z $(docker volume ls -q --filter "label=com.docker.compose.project=$label") && -z $(docker network ls -q --filter "label=com.docker.compose.project=$label") ]]
cleanup(){
 code=$?;trap - EXIT INT TERM
 if [[ -f $work/compose.yaml ]]; then "${composition[@]}" down -v --remove-orphans >/dev/null 2>&1 || code=1; fi
 remains=$(docker container ls -aq --filter "label=com.docker.compose.project=$label") || code=1
 remains+=$(docker volume ls -q --filter "label=com.docker.compose.project=$label") || code=1
 remains+=$(docker network ls -q --filter "label=com.docker.compose.project=$label") || code=1
 [[ -z $remains ]] || code=1
 rm -f -- "$work/voice.yaml" "$work/canary.test" "$work/pg.env" "$work/compose.yaml" "$work/empty.env"; rmdir -- "$work" || code=1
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
sed -e "s/REPLACE_SYNTHETIC_KEY/$PHARA_CANARY_KEY/g" -e "s/REPLACE_WITH_RANDOM_SYNTHETIC_SECRET_AT_LEAST_32_BYTES/$PHARA_CANARY_SECRET/g" -e 's/max_participants: 8/max_participants: 2/' deploy/livekit-voice-spike.example.yaml > "$work/voice.yaml"
chmod 644 "$work/voice.yaml"
# Same two internal bridge arrangement as the previously passed full media
# fixture: SFU control+media, PG control only. No published ports anywhere.
stage=render-isolated-compose
cat > "$work/compose.yaml" <<YAML
services:
  livekit:
    image: livekit/livekit-server:v1.14.1@sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c
    command: ["--config", "/etc/livekit/voice.yaml"]
    restart: "no"
    cap_drop: [ALL]
    security_opt: [no-new-privileges:true]
    mem_limit: 512m
    cpus: 2.0
    volumes: ["$work/voice.yaml:/etc/livekit/voice.yaml:ro"]
    networks: [voice-control, voice-media]
  postgres:
    image: postgres:17.12@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57
    env_file: ["$work/pg.env"]
    restart: "no"
    security_opt: [no-new-privileges:true]
    mem_limit: 512m
    cpus: 1.0
    networks: [voice-control]
    healthcheck:
      test: ["CMD", "pg_isready", "-h", "127.0.0.1", "-U", "phara", "-d", "phara_messenger_fixture"]
      interval: 2s
      timeout: 2s
      retries: 20
networks:
  voice-control: {driver: bridge, internal: true, enable_ipv6: false}
  voice-media: {driver: bridge, internal: true, enable_ipv6: false}
YAML
"${composition[@]}" config -q
stage=isolated-control-and-media-bridge-start
"${composition[@]}" up -d --wait --wait-timeout 60
sfu=$("${composition[@]}" ps -q livekit);pg=$("${composition[@]}" ps -q postgres)
[[ $sfu =~ ^[0-9a-f]{64}$ && $pg =~ ^[0-9a-f]{64}$ && $sfu != "$pg" ]]
stage=bridge-receipt-exact-members-images-and-no-published-ports
container_view='{"id":{{json .Id}},"project":{{json (index .Config.Labels "com.docker.compose.project")}},"service":{{json (index .Config.Labels "com.docker.compose.service")}},"image":{{json .Config.Image}},"running":{{json .State.Running}},"pid":{{json .State.Pid}},"privileged":{{json .HostConfig.Privileged}},"publishAll":{{json .HostConfig.PublishAllPorts}},"networkMode":{{json .HostConfig.NetworkMode}},"portBindings":{{json .HostConfig.PortBindings}},"ports":{{json .NetworkSettings.Ports}},"networks":{{json .NetworkSettings.Networks}}}'
network_view='{"id":{{json .Id}},"name":{{json .Name}},"project":{{json (index .Labels "com.docker.compose.project")}},"network":{{json (index .Labels "com.docker.compose.network")}},"internal":{{json .Internal}},"driver":{{json .Driver}},"scope":{{json .Scope}},"ipv6":{{json .EnableIPv6}},"subnets":{{json .IPAM.Config}},"containers":{{json .Containers}}}'
receipt=$(docker inspect -f "$container_view" "$sfu" "$pg"; docker network inspect -f "$network_view" "$label"_voice-control "$label"_voice-media)
verified=$(printf '%s\n' "$receipt" | node deploy/load/messenger-canary-bridge-topology.mjs "$label")
read -r pid pgpid pgip sfu_a sfu_b extra <<< "$verified"
[[ -z ${extra:-} && $pid =~ ^[1-9][0-9]+$ && $pgpid =~ ^[1-9][0-9]+$ && $pid != "$pgpid" ]]
# Actual namespace identity (distinct SFU/PG and host), no default routes in
# either private namespace; only root-owned read-only ip and readlink.
stage=namespace-running-pid-recheck
[[ $(docker inspect -f '{{.State.Pid}}' "$sfu") == "$pid" && $(docker inspect -f '{{.State.Pid}}' "$pg") == "$pgpid" ]]
export PHARA_CANARY_HOST_NS=$(readlink /proc/self/ns/net)
stage=sfu-namespace-identity
export PHARA_CANARY_EXPECTED_NS=$("$sudo_bin" -n /usr/bin/readlink "/proc/$pid/ns/net")
[[ $PHARA_CANARY_EXPECTED_NS =~ ^net:\[[0-9]+\]$ && $PHARA_CANARY_EXPECTED_NS != "$PHARA_CANARY_HOST_NS" ]]
stage=pg-separate-namespace-identity
pg_ns=$("$sudo_bin" -n /usr/bin/readlink "/proc/$pgpid/ns/net")
[[ $pg_ns =~ ^net:\[[0-9]+\]$ && $pg_ns != "$PHARA_CANARY_EXPECTED_NS" && $pg_ns != "$PHARA_CANARY_HOST_NS" ]]
stage=bridge-no-default-route
for p in "$pid" "$pgpid"; do
 [[ -z $("$sudo_bin" -n "$nsenter_bin" --target "$p" --net -- "$ip_bin" -4 route show default) && -z $("$sudo_bin" -n "$nsenter_bin" --target "$p" --net -- "$ip_bin" -6 route show default) ]]
done
stage=pg-ready-exact-control-address
"${composition[@]}" exec -T postgres pg_isready -h "$pgip" -U phara -d phara_messenger_fixture >/dev/null
export PHARA_CANARY_PG_IP="$pgip" PHARA_CANARY_BRIDGE_IPS="$sfu_a $sfu_b" PHARA_CANARY_UID=$(id -u) PHARA_CANARY_GID=$(id -g) PHARA_CANARY_IP_BIN="$ip_bin"
export PHARA_TEST_MESSENGER_DATABASE_URL="postgres://phara:$pgpass@$pgip:5432/phara_messenger_fixture?sslmode=disable"
export PHARA_CANARY_NODE=$(command -v node);[[ $PHARA_CANARY_NODE == /* ]]
export PLAYWRIGHT_BROWSERS_PATH=${PLAYWRIGHT_BROWSERS_PATH:-$HOME/.cache/ms-playwright}
# Run pinned compiled test and child browser as actual nonroot runner user,
# zero caps/no-new-privs, isolated net namespace only. No shell is elevated.
stage=actual-pg-sfu-browser-test
timeout --signal=TERM --kill-after=10s 120s "$sudo_bin" -n --preserve-env=HOME,GITHUB_ACTIONS,RUNNER_ENVIRONMENT,PHARA_CANARY_REAL_FIXTURE,PHARA_CANARY_HOST_NS,PHARA_CANARY_EXPECTED_NS,PHARA_TEST_MESSENGER_DATABASE_URL,PHARA_CANARY_KEY,PHARA_CANARY_SECRET,PHARA_CANARY_NODE,PLAYWRIGHT_BROWSERS_PATH,PHARA_CANARY_PG_IP,PHARA_CANARY_BRIDGE_IPS,PHARA_CANARY_UID,PHARA_CANARY_GID,PHARA_CANARY_IP_BIN \
 "$nsenter_bin" --target "$pid" --net -- "$setpriv_bin" --reuid "$(id -u)" --regid "$(id -g)" --clear-groups --bounding-set=-all --inh-caps=-all --ambient-caps=-all --no-new-privs -- "$work/canary.test" -test.v -test.run '^(TestVoiceCanaryPermissionReceipt|TestVoiceCanaryRealPGAndSFUMediaReview)$' -test.timeout 100s
