#!/usr/bin/env bash
# Hosted disposable template parser/boot/cert rotation only. No ordinary
# deployment, real keys, WAN, DNS/ACME, published host ports or egress.
set -euo pipefail
stage=approval;trap 'echo "Synthetic shaped rotation failed during: $stage" >&2' ERR
[[ ${GITHUB_ACTIONS:-} == true && ${RUNNER_ENVIRONMENT:-} == github-hosted && ${PHARA_SHAPE_FIXTURE:-} == 1 && $(uname -s) == Linux && $# == 0 ]]
[[ -z ${DOCKER_HOST:-} || $DOCKER_HOST == unix:///var/run/docker.sock ]];[[ -z ${DOCKER_CONTEXT:-} || $DOCKER_CONTEXT == default ]]
[[ $(docker context inspect default --format '{{.Endpoints.docker.Host}}') == unix:///var/run/docker.sock && $(id -u) != 0 ]]
stage=trusted-executables
[[ -f /usr/bin/readlink && ! -L /usr/bin/readlink && -x /usr/bin/readlink && $(stat -c %u /usr/bin/readlink) == 0 && $(stat -c %a /usr/bin/readlink) =~ ^[0-7]*[0145][0145]$ ]]
for bin in /usr/bin/sudo /usr/bin/nsenter /usr/sbin/ip /usr/bin/chown;do
 canonical=$(/usr/bin/readlink -f -- "$bin");[[ $canonical =~ ^/usr/(s?bin)/[a-z]+$ && ${canonical##*/} == "${bin##*/}" && -f $canonical && ! -L $canonical && -x $canonical && $(stat -c %u "$canonical") == 0 && $(stat -c %a "$canonical") =~ ^[0-7]*[0145][0145]$ ]]
 case ${bin##*/} in sudo) sudo_bin=$canonical;;nsenter) nsenter_bin=$canonical;;ip) ip_bin=$canonical;;chown) chown_bin=$canonical;;esac
done
stage=fixture-workspace
work=$(mktemp -d /tmp/phara-shape-ci.XXXXXXXX);[[ $work =~ ^/tmp/phara-shape-ci\.[a-zA-Z0-9]{8}$ && ! -L $work ]];chmod 700 "$work"
project="phara-shape-ci-$(openssl rand -hex 8)"
[[ -z $(docker container ls -aq --filter "label=com.docker.compose.project=$project") && -z $(docker network ls -q --filter "label=com.docker.compose.project=$project") && -z $(docker volume ls -q --filter "label=com.docker.compose.project=$project") ]]
: > "$work/empty.env";export TURN_GENERATION=v1
compose=(docker compose --env-file "$work/empty.env" --project-name "$project" -f "$work/runtime-fixture.yaml")
cleanup(){
 code=$?;trap - EXIT INT TERM
 if [[ -f $work/runtime-fixture.yaml ]];then "${compose[@]}" down -v --remove-orphans >/dev/null 2>&1 || code=1;fi
 remains=$(docker container ls -aq --filter "label=com.docker.compose.project=$project") || code=1
 remains+=$(docker network ls -q --filter "label=com.docker.compose.project=$project") || code=1
 remains+=$(docker volume ls -q --filter "label=com.docker.compose.project=$project") || code=1
 [[ -z $remains ]] || code=1
 if [[ $work =~ ^/tmp/phara-shape-ci\.[a-zA-Z0-9]{8}$ && -d $work && ! -L $work ]];then rm -rf -- "$work" || code=1;else code=1;fi
 exit "$code"
}
trap cleanup EXIT;trap 'exit 130' INT;trap 'exit 143' TERM
stage=render-historical-receipt
node deploy/load/messenger-voice-shaped-render.mjs --render "$work"
# Exact original 93310a14 rendered Compose is parsed with canonical base files
# but never invoked for runtime. Synthetic placeholders only, no repo .env.
cat > "$work/parse.env" <<'ENV'
POSTGRES_PASSWORD=fixture-only
PHARA_AUTH_KEY=fixture-only
PHARA_PLATFORM_DB_PASSWORD=fixture-only
PHARA_PLATFORM_SCOPE=00000000-0000-4000-8000-000000000001
PHARA_PLATFORM_SIGNING_KEY_ID=fixture-only
PHARA_PLATFORM_SIGNING_SEED=fixture-only
PHARA_PLATFORM_PUBLIC_KEY=fixture-only
PHARA_GATEWAY_KEY=fixture-only
PHARA_PLATFORM_SERVICE_KEY=fixture-only
PHARA_IDENTITY_WEBHOOK_KEY_ID=fixture-only
PHARA_IDENTITY_WEBHOOK_KEY=fixture-only
PHARA_MESSENGER_BOOTSTRAP_PASSWORD=fixture-only
PHARA_MESSENGER_DB_PASSWORD=fixture-only
PHARA_BIND=127.0.0.1
PHARA_HTTP_PORT=80
PHARA_HTTPS_PORT=443
ENV
stage=compose-parse-only
# Deliberately separate command vector from all runtime commands.
docker compose --env-file "$work/parse.env" --project-name "${project}-parse-only" --project-directory "$PWD" --profile voice-pilot-manual -f compose.yaml -f compose.messenger.yaml -f "$work/PARSE-ONLY.compose.yaml" config --format json | node deploy/load/messenger-voice-shaped-render.mjs --verify-parse-only
[[ -z $(docker container ls -aq --filter "label=com.docker.compose.project=${project}-parse-only") ]]
# Caddy exact old shape parser (no network / actual ACME). Boot only the test
# copy with current-main redactions and synthetic static certs.
caddy_image=caddy:2.11.9-alpine@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0
haproxy_image=haproxy:3.2.31-alpine@sha256:8599e41b8a250dbec0e12c70f3a824cd3e447354aacc0083c27cfbec8cd0bcf5
stage=pinned-caddy-exact-parser
if ! docker run --rm --network none --user 10001:10001 --cap-drop ALL --security-opt no-new-privileges -e PHARA_GATEWAY_KEY=fixture-only -e XDG_DATA_HOME=/tmp/caddy -e XDG_CONFIG_HOME=/tmp/caddy -v "$work/Caddyfile.exact:/fixture/Caddyfile:ro" "$caddy_image" caddy validate --config /fixture/Caddyfile --adapter caddyfile > "$work/caddy-validate.log" 2>&1;then sed -E 's/fixture-only/<synthetic>/g' "$work/caddy-validate.log" | tail -n 8 >&2;exit 1;fi
stage=pinned-haproxy-exact-parser
docker run --rm --network none --user 10001:10001 --cap-drop ALL --security-opt no-new-privileges --read-only -v "$work/haproxy.cfg:/run/phara-voice/haproxy.cfg:ro" "$haproxy_image" haproxy -c -f /run/phara-voice/haproxy.cfg >/dev/null
stage=private-synthetic-certificate-pairs
umask 077;mkdir "$work/turn-v1" "$work/turn-v2";mkdir -p "$work/acme/.well-known/acme-challenge"
openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj '/CN=Disposable Phara shape fixture CA' -addext basicConstraints=critical,CA:TRUE -keyout "$work/ca.key" -out "$work/ca.crt" >/dev/null 2>&1
issue(){ local name=$1 cert=$2 key=$3 serial=$4
 openssl req -new -newkey rsa:2048 -nodes -subj "/CN=$name" -keyout "$key" -out "$work/leaf.csr" >/dev/null 2>&1
 printf 'subjectAltName=DNS:%s\nbasicConstraints=critical,CA:FALSE\nextendedKeyUsage=serverAuth\n' "$name" > "$work/leaf.ext"
 openssl x509 -req -in "$work/leaf.csr" -CA "$work/ca.crt" -CAkey "$work/ca.key" -set_serial "$serial" -days 1 -extfile "$work/leaf.ext" -out "$cert" >/dev/null 2>&1
 openssl verify -CAfile "$work/ca.crt" -verify_hostname "$name" "$cert" >/dev/null
 [[ $(openssl x509 -in "$cert" -pubkey -noout | sha256sum) == $(openssl pkey -in "$key" -pubout | sha256sum) ]]
}
issue phara.friendlyfire.games "$work/app.crt" "$work/app.key" 101
issue turn.phara.friendlyfire.games "$work/turn-v1/tls.crt" "$work/turn-v1/tls.key" 201
issue turn.phara.friendlyfire.games "$work/turn-v2/tls.crt" "$work/turn-v2/tls.key" 202
[[ $(sha256sum "$work/turn-v1/tls.crt" | cut -d' ' -f1) != $(sha256sum "$work/turn-v2/tls.crt" | cut -d' ' -f1) ]]
rm -- "$work/ca.key" "$work/leaf.csr" "$work/leaf.ext"
printf 'fixture-shape: %s\n' "$(openssl rand -hex 32)" > "$work/keys.yaml"
printf 'synthetic-http01-proof\n' > "$work/acme/.well-known/acme-challenge/fixture-proof"
chmod 755 "$work/acme" "$work/acme/.well-known" "$work/acme/.well-known/acme-challenge";chmod 444 "$work/acme/.well-known/acme-challenge/fixture-proof"
cp deploy/load/messenger-voice-shaped-probe.mjs "$work/probe.mjs";cp deploy/load/messenger-voice-shaped-stub.mjs "$work/stub.mjs";cp deploy/load/messenger-media-metrics.mjs "$work/messenger-media-metrics.mjs"
chmod 444 "$work/ca.crt" "$work/app.crt" "$work/turn-v1/tls.crt" "$work/turn-v2/tls.crt" "$work/"*.mjs
# LiveKit ValidateKeys rejects any other bits. Exact, newly-created files only;
# dedicated container UID can read, no world-readable keys or broad chown.
for key in "$work/keys.yaml" "$work/app.key" "$work/turn-v1/tls.key" "$work/turn-v2/tls.key";do
 [[ -f $key && ! -L $key && $(stat -c %u "$key") == $(id -u) ]];chmod 400 "$key";"$sudo_bin" -n "$chown_bin" -- 10001:10001 "$key";[[ $(stat -c '%u:%g:%a' "$key") == 10001:10001:400 ]]
done
stage=runtime-fixture-render
# Only this separately generated all-internal config is ever started. Actual
# Caddy/HAProxy/LiveKit config paths/rendered shape preserved; actual production
# egress and host port mappings are NOT represented in this fixture.
cat > "$work/runtime-fixture.yaml" <<YAML
x-node: &node
  image: node:24.13.0-alpine@sha256:cd6fb7efa6490f039f3471a189214d5f548c11df1ff9e5b181aa49e22c14383e
  user: "10001:10001"
  cap_drop: [ALL]
  security_opt: [no-new-privileges:true]
  read_only: true
  mem_limit: 64m
  cpus: 0.25
  command: ["node", "-e", "setInterval(()=>{},1000)"]
  volumes: &probe_mounts
    - "$work/ca.crt:/fixture/ca.crt:ro"
    - "$work/app.crt:/fixture/app.crt:ro"
    - "$work/turn-v1/tls.crt:/fixture/turn-v1.crt:ro"
    - "$work/turn-v2/tls.crt:/fixture/turn-v2.crt:ro"
    - "$work/probe.mjs:/fixture/probe.mjs:ro"
    - "$work/stub.mjs:/fixture/stub.mjs:ro"
    - "$work/messenger-media-metrics.mjs:/fixture/messenger-media-metrics.mjs:ro"
services:
  mux:
    image: $haproxy_image
    user: "10001:10001"
    command: ["haproxy", "-W", "-db", "-f", "/run/phara-voice/haproxy.cfg"]
    cap_drop: [ALL]
    security_opt: [no-new-privileges:true]
    read_only: true
    mem_limit: 64m
    cpus: 0.25
    volumes: ["$work/haproxy.cfg:/run/phara-voice/haproxy.cfg:ro"]
    networks: {edge: {ipv4_address: 10.253.10.26}, gateway: {ipv4_address: 10.253.10.19}, media: {ipv4_address: 10.253.10.11}}
  caddy:
    image: $caddy_image
    user: "10001:10001"
    command: ["caddy", "run", "--adapter", "caddyfile", "--config", "/fixture/Caddyfile"]
    cap_drop: [ALL]
    security_opt: [no-new-privileges:true]
    mem_limit: 128m
    cpus: 0.25
    environment: {XDG_DATA_HOME: /tmp/caddy, XDG_CONFIG_HOME: /tmp/caddy, PHARA_GATEWAY_KEY: fixture-only}
    volumes:
      - "$work/Caddyfile.boot:/fixture/Caddyfile:ro"
      - "$work/app.crt:/fixture/app.crt:ro"
      - "$work/app.key:/fixture/app.key:ro"
      - "$work/acme:/run/phara-voice/acme-http01:ro"
    networks: {gateway: {ipv4_address: 10.253.10.18}, app: {ipv4_address: 10.253.10.34}}
  livekit:
    image: livekit/livekit-server:v1.14.1@sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c
    user: "10001:10001"
    command: ["--config", "/run/phara-voice/livekit.yaml"]
    cap_drop: [ALL]
    security_opt: [no-new-privileges:true]
    read_only: true
    mem_limit: 512m
    cpus: 2.0
    volumes:
      - "$work/livekit.yaml:/run/phara-voice/livekit.yaml:ro"
      - "$work/keys.yaml:/run/phara-voice/keys.yaml:ro"
      - "$work/turn-\${TURN_GENERATION}/tls.crt:/run/phara-voice/turn/tls.crt:ro"
      - "$work/turn-\${TURN_GENERATION}/tls.key:/run/phara-voice/turn/tls.key:ro"
    networks: {control: {ipv4_address: 10.253.10.3}, media: {ipv4_address: 10.253.10.10}}
  edgeprobe:
    <<: *node
    networks: {edge: {ipv4_address: 10.253.10.27}}
  mediaprobe:
    <<: *node
    networks: {media: {ipv4_address: 10.253.10.12}}
  controller:
    <<: *node
    volumes:
      - "$work/ca.crt:/fixture/ca.crt:ro"
      - "$work/probe.mjs:/fixture/probe.mjs:ro"
      - "$work/messenger-media-metrics.mjs:/fixture/messenger-media-metrics.mjs:ro"
      - "$work/keys.yaml:/fixture/keys.yaml:ro"
    networks: {control: {ipv4_address: 10.253.10.2}}
  stub:
    <<: *node
    command: ["node", "/fixture/stub.mjs"]
    networks: {app: {ipv4_address: 10.253.10.35, aliases: [app, platform, messenger]}}
networks:
  control: {driver: bridge, internal: true, enable_ipv6: false, ipam: {config: [{subnet: 10.253.10.0/29}]}}
  media: {driver: bridge, internal: true, enable_ipv6: false, ipam: {config: [{subnet: 10.253.10.8/29}]}}
  gateway: {driver: bridge, internal: true, enable_ipv6: false, ipam: {config: [{subnet: 10.253.10.16/29}]}}
  edge: {driver: bridge, internal: true, enable_ipv6: false, ipam: {config: [{subnet: 10.253.10.24/29}]}}
  app: {driver: bridge, internal: true, enable_ipv6: false, ipam: {config: [{subnet: 10.253.10.32/29}]}}
YAML
# Runtime config has no use of base/production files or host mappings.
"${compose[@]}" config -q
stage=exact-shaped-runtime-boot
"${compose[@]}" up -d --wait --wait-timeout 60
container_view='{"id":{{json .Id}},"project":{{json (index .Config.Labels "com.docker.compose.project")}},"service":{{json (index .Config.Labels "com.docker.compose.service")}},"image":{{json .Config.Image}},"running":{{json .State.Running}},"pid":{{json .State.Pid}},"user":{{json .Config.User}},"privileged":{{json .HostConfig.Privileged}},"publishAll":{{json .HostConfig.PublishAllPorts}},"capDrop":{{json .HostConfig.CapDrop}},"security":{{json .HostConfig.SecurityOpt}},"portBindings":{{json .HostConfig.PortBindings}},"ports":{{json .NetworkSettings.Ports}},"networks":{{json .NetworkSettings.Networks}}}'
network_view='{"id":{{json .Id}},"name":{{json .Name}},"project":{{json (index .Labels "com.docker.compose.project")}},"network":{{json (index .Labels "com.docker.compose.network")}},"internal":{{json .Internal}},"driver":{{json .Driver}},"ipv6":{{json .EnableIPv6}},"subnets":{{json .IPAM.Config}},"containers":{{json .Containers}}}'
services=(mux caddy livekit edgeprobe controller stub mediaprobe)
verify_runtime(){
 local ids=() s pids ns host_ns p
 for s in "${services[@]}";do id=$("${compose[@]}" ps -q "$s");[[ $id =~ ^[0-9a-f]{64}$ ]];ids+=("$id");done
 pids=$( { docker inspect -f "$container_view" "${ids[@]}";for s in control media gateway edge app;do docker network inspect -f "$network_view" "${project}_$s";done; } | node deploy/load/messenger-voice-shaped-topology.mjs "$project")
 host_ns=$(readlink /proc/self/ns/net);read -ra pidlist <<< "$pids";[[ ${#pidlist[@]} == 7 ]]
 for p in "${pidlist[@]}";do [[ $p =~ ^[1-9][0-9]+$ ]];ns=$("$sudo_bin" -n /usr/bin/readlink "/proc/$p/ns/net");[[ $ns =~ ^net:\[[0-9]+\]$ && $ns != "$host_ns" ]];[[ -z $("$sudo_bin" -n "$nsenter_bin" --target "$p" --net -- "$ip_bin" -4 route show default) && -z $("$sudo_bin" -n "$nsenter_bin" --target "$p" --net -- "$ip_bin" -6 route show default) ]];done
}
stage=exact-internal-topology-before
verify_runtime
old_sfu=$("${compose[@]}" ps -q livekit);old_mux=$("${compose[@]}" ps -q mux);old_caddy=$("${compose[@]}" ps -q caddy)
stage=old-generation-and-route
"${compose[@]}" exec -T edgeprobe node /fixture/probe.mjs before
"${compose[@]}" exec -T stub node /fixture/probe.mjs http
"${compose[@]}" exec -T mediaprobe node /fixture/probe.mjs media-deny
stage=drain-no-participants-or-turn-tcp-connections
"${compose[@]}" exec -T controller node /fixture/probe.mjs drain
for i in {1..10};do
 established=$("${compose[@]}" exec -T livekit sh -ec 'for f in /proc/net/tcp /proc/net/tcp6; do if [ -r "$f" ]; then awk '\''$2 ~ /:14E5$/ && $4=="01" {n++} END {print n+0}'\'' "$f";fi;done' | awk '{n+=$1} END{print n+0}')
 [[ $established =~ ^[0-9]+$ ]] || exit 1;[[ $established != 0 ]] || break;sleep 1
done
[[ $established == 0 ]]
stage=stop-only-sfu-and-check-fallback
"${compose[@]}" stop -t 10 livekit
[[ $(docker inspect -f '{{.State.Running}}' "$old_sfu") == false && $("${compose[@]}" ps -q mux) == "$old_mux" && $("${compose[@]}" ps -q caddy) == "$old_caddy" ]]
"${compose[@]}" exec -T edgeprobe node /fixture/probe.mjs outage
stage=immutable-new-pair-recreate-only-sfu
export TURN_GENERATION=v2
"${compose[@]}" up -d --wait --wait-timeout 60 --no-deps --force-recreate livekit
new_sfu=$("${compose[@]}" ps -q livekit);[[ $new_sfu =~ ^[0-9a-f]{64}$ && $new_sfu != "$old_sfu" && $("${compose[@]}" ps -q mux) == "$old_mux" && $("${compose[@]}" ps -q caddy) == "$old_caddy" ]]
stage=exact-internal-topology-after
verify_runtime
stage=new-generation-and-route
"${compose[@]}" exec -T edgeprobe node /fixture/probe.mjs after
"${compose[@]}" exec -T stub node /fixture/probe.mjs http
"${compose[@]}" exec -T mediaprobe node /fixture/probe.mjs media-deny
"${compose[@]}" exec -T controller node /fixture/probe.mjs drain
printf '%s\n' 'PASS exact historical template parsers, shaped private runtime, controlled empty-SFU drain, isolated certificate pair recreation, old/new trusted SNI route, app/mux unchanged; no WAN/ACME/device claim'
