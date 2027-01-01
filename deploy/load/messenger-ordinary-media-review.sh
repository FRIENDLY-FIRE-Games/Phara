#!/usr/bin/env bash
# Independently run exact ordinary OLD or TARGET schema and actual audio.
# GitHub-hosted disposable daemon only; no production host/credentials or ports.
set -Eeuo pipefail
# Fixed stage labels only. Never echo Bash command, Docker output, credentials,
# DSN, tokens or runtime logs when a shell assertion fails.
stage=hosted-boundary
trap 'rc=$?; printf "Ordinary synthetic fixture refused stage=%s exit=%s\n" "$stage" "$rc" >&2' ERR
umask 077
[[ ${GITHUB_ACTIONS:-} == true && ${RUNNER_ENVIRONMENT:-} == github-hosted && ${PHARA_ORDINARY_MEDIA_SYNTHETIC:-} == 1 && $(uname -s) == Linux ]]
[[ -z ${DOCKER_HOST:-} && -z ${DOCKER_CONTEXT:-} && -z ${SSH_AUTH_SOCK:-} && $(docker context show) == default && $(docker context inspect default --format '{{.Endpoints.docker.Host}}') == unix:///var/run/docker.sock && -z $(docker ps -q) ]]
[[ $# == 2 && $1 =~ ^(old|target)$ && $2 =~ ^[0-9a-f]{64}$ && $(git rev-parse HEAD) == "$2" && -z $(git status --porcelain --untracked-files=all) ]]
side=$1; review=$(pwd -P); revision=$2; source=$review
old=ffe4c61b93ba5744c28b17e692ccf68de8f1c4f29acad4e97c3134e35990dc4c
if [[ $side == old ]]; then revision=$old; source="$RUNNER_TEMP/phara-ordinary-media-old"; [[ ! -e $source ]]; (umask 022; git worktree add --detach "$source" "$revision"); fi
[[ $(git -C "$source" rev-parse HEAD) == "$revision" && -z $(git -C "$source" status --porcelain --untracked-files=all) ]]
for cmd in docker openssl node timeout nsenter setpriv ip sudo certutil; do command -v "$cmd" >/dev/null; done
[[ -d $review/web/node_modules/livekit-client && -d $review/deploy/load/node_modules/playwright-core ]]
work=$(mktemp -d /tmp/phara-ordinary-media.XXXXXXXX); chmod 700 "$work"; project=phara-media-ci-$(openssl rand -hex 6)
[[ -z $(docker ps -aq --filter "label=com.docker.compose.project=$project") && -z $(docker volume ls -q --filter "label=com.docker.compose.project=$project") && -z $(docker network ls -q --filter "label=com.docker.compose.project=$project") ]]
export PHARA_MEDIA_COMPOSE_FIXTURE=1 PHARA_IMAGE=phara-ordinary-media:$revision
# Exact ordinary Dockerfile untagged executable, built only from its selected
# clean source and labeled with exact revision. No mounted replacement binary.
stage=ordinary-image-build
docker build --label "org.opencontainers.image.revision=$revision" --tag "$PHARA_IMAGE" "$source" >/dev/null
[[ $(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}:{{.Config.User}}' "$PHARA_IMAGE") == "$revision:10001:10001" ]]
expected_image=$(docker image inspect -f '{{.Id}}' "$PHARA_IMAGE")
# Public immutable registry metadata only, before any fixture credentials.
# Older Docker engines omit container.ImageManifestDescriptor; independently
# verify exact pinned index -> linux/amd64 child -> config digest instead.
stage=immutable-sfu-registry
sfu_ref=livekit/livekit-server:v1.14.1@sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c
sfu_child=livekit/livekit-server@sha256:c706987d9ce8f8259cf715c26d1ae079e9b381546a1fb3b012d363bd44ec0e8f
docker buildx imagetools inspect --raw "$sfu_ref" > "$work/sfu-index.json"
docker buildx imagetools inspect --raw "$sfu_child" > "$work/sfu-child.json"
docker pull --platform linux/amd64 "$sfu_ref" >/dev/null
sfu_meta='{"id":{{json .Id}},"os":{{json .Os}},"architecture":{{json .Architecture}},"repoDigests":{{json .RepoDigests}}}'
docker image inspect -f "$sfu_meta" "$sfu_ref" > "$work/sfu-image.json"
sfu_id=$(python3 -IB "$review/deploy/load/messenger-ordinary-sfu-image.py" "$work/sfu-index.json" "$work/sfu-child.json" "$work/sfu-image.json")
[[ $sfu_id =~ ^sha256:[a-f0-9]{64}$ ]]
stage=fixture-setup
cd "$source"
: > "$work/empty.env"; mkdir -m 700 "$work/empty-releases" "$work/browser-home" "$work/browser-home/.pki" "$work/browser-home/.pki/nssdb"
export PHARA_ORDINARY_MEDIA_HOME="$work/browser-home" PHARA_ORDINARY_MEDIA_WORK="$work"
source deploy/load/workspace-owner-fixture.sh; workspace_owner_fixture_config
base=(docker compose --env-file "$work/empty.env" --project-name "$project" -f compose.yaml -f "$work/workspace-owner.fixture.yaml")
overlay=("${base[@]}" -f compose.messenger.yaml -f "$work/ordinary.yaml")
cleanup(){
  code=$?; trap - EXIT INT TERM
  "${overlay[@]}" down -v --remove-orphans >/dev/null 2>&1 || code=1
  [[ -z $(docker container ls -aq --filter "label=com.docker.compose.project=$project") && -z $(docker volume ls -q --filter "label=com.docker.compose.project=$project") && -z $(docker network ls -q --filter "label=com.docker.compose.project=$project") ]] || code=1
  if [[ $work =~ ^/tmp/phara-ordinary-media\.[A-Za-z0-9]{8}$ && ! -L $work ]]; then
    if [[ -d $work/runtime && ! -L $work/runtime ]]; then sudo -n /usr/bin/rm -f -- "$work/runtime/settings.json" "$work/runtime/sfu.key" "$work/runtime/sfu.secret"; sudo -n /usr/bin/rmdir -- "$work/runtime"; fi
    rm -rf -- "$work"
  else code=1; fi
  exit "$code"
}
trap cleanup EXIT;trap 'exit 130' INT;trap 'exit 143' TERM
unset PHARA_SMTP_ADDRESS PHARA_SMTP_FROM PHARA_SMTP_USER PHARA_SMTP_PASSWORD PHARA_OPENAI_API_KEY PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY_ID PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY_UNTIL PHARA_IDENTITY_PREVIOUS_WEBHOOK_KEY_ID PHARA_IDENTITY_PREVIOUS_WEBHOOK_KEY PHARA_IDENTITY_PREVIOUS_WEBHOOK_KEY_UNTIL
export PHARA_SITE=https://127.0.0.1:19443 PHARA_BASE_URL=https://127.0.0.1:19443 PHARA_BIND=127.0.0.1 PHARA_HTTP_PORT=19081 PHARA_HTTPS_PORT=19443 PHARA_TASKS_ENABLED=1
export PHARA_MESSENGER_CHANNEL_INFO_ENABLED=true POSTGRES_PASSWORD=$(openssl rand -hex 32) PHARA_AUTH_KEY=$(openssl rand -base64 32) PHARA_PLATFORM_DB_PASSWORD=$(openssl rand -hex 32)
export PHARA_MESSENGER_BOOTSTRAP_PASSWORD=$(openssl rand -hex 32) PHARA_MESSENGER_DB_PASSWORD=$(openssl rand -hex 32) PHARA_GATEWAY_KEY=$(openssl rand -base64 32) PHARA_PLATFORM_SERVICE_KEY=$(openssl rand -base64 32) PHARA_IDENTITY_WEBHOOK_KEY=$(openssl rand -base64 32) PHARA_IDENTITY_WEBHOOK_KEY_ID=fixture-hook-v1
openssl genpkey -algorithm ED25519 -out "$work/ed25519.pem" >/dev/null 2>&1
export PHARA_PLATFORM_SIGNING_KEY_ID=fixture-ticket-v1 PHARA_PLATFORM_SIGNING_SEED=$(openssl pkey -in "$work/ed25519.pem" -outform DER | tail -c 32 | base64 | tr -d '\n') PHARA_PLATFORM_PUBLIC_KEY=$(openssl pkey -in "$work/ed25519.pem" -pubout -outform DER | tail -c 32 | base64 | tr -d '\n')
sfu_key=fixture$(openssl rand -hex 12); sfu_secret=$(openssl rand -hex 32)
# Exact root-owned read-only runtime contract from ordinary executable.
printf '{"sfuIPv4":"10.77.89.2"}' > "$work/settings"; printf %s "$sfu_key" > "$work/key"; printf %s "$sfu_secret" > "$work/secret"
sudo -n /usr/bin/install -d -o 0 -g 0 -m 0555 "$work/runtime"
sudo -n /usr/bin/install -o 0 -g 0 -m 0444 "$work/settings" "$work/runtime/settings.json"
sudo -n /usr/bin/install -o 10001 -g 10001 -m 0400 "$work/key" "$work/runtime/sfu.key"
sudo -n /usr/bin/install -o 10001 -g 10001 -m 0400 "$work/secret" "$work/runtime/sfu.secret"
rm -f -- "$work/settings" "$work/key" "$work/secret"
# Private fixture CA + leaf, trust only in fixture Chromium NSS.
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=Phara-ordinary-fixture-CA -addext basicConstraints=critical,CA:TRUE -keyout "$work/ca.key" -out "$work/ca.crt" >/dev/null 2>&1
openssl req -new -newkey rsa:2048 -nodes -subj /CN=127.0.0.1 -keyout "$work/tls.key" -out "$work/tls.csr" >/dev/null 2>&1
printf '%s\n' 'subjectAltName=IP:127.0.0.1' 'basicConstraints=critical,CA:FALSE' 'extendedKeyUsage=serverAuth' > "$work/tls.ext"
openssl x509 -req -in "$work/tls.csr" -CA "$work/ca.crt" -CAkey "$work/ca.key" -CAcreateserial -days 1 -extfile "$work/tls.ext" -out "$work/tls.crt" >/dev/null 2>&1
openssl verify -CAfile "$work/ca.crt" -verify_ip 127.0.0.1 "$work/tls.crt" >/dev/null
# Chromium M146 defaults to the new NSS location; older engines and an
# existing legacy database can select the former. Trust only this fixture CA
# in both isolated paths, never the runner's shared or system trust store.
mkdir -p -m 700 "$work/browser-home/.local/share/pki/nssdb"
for nss in "$work/browser-home/.pki/nssdb" "$work/browser-home/.local/share/pki/nssdb";do
  certutil -N --empty-password -d "sql:$nss"
  certutil -A -n phara-ordinary-fixture -t 'C,,' -i "$work/ca.crt" -d "sql:$nss"
  certutil -L -n phara-ordinary-fixture -a -d "sql:$nss" > "$work/nss-ca.pem"
  [[ $(openssl x509 -in "$work/nss-ca.pem" -outform DER | sha256sum | cut -d' ' -f1) == $(openssl x509 -in "$work/ca.crt" -outform DER | sha256sum | cut -d' ' -f1) ]]
done
rm -f -- "$work/nss-ca.pem"
rm -f "$work/ca.key" "$work/tls.csr" "$work/tls.ext" "$work/ca.srl"
# Same exact gateway authentication/redactions, one fixture TLS certificate.
# IP-literal HTTPS clients legitimately omit SNI. The TLS byte bridge
# reaches Caddy via its isolated Docker address, not the public loopback
# literal; select the fixture IP certificate for no-SNI ClientHello only.
# Client certificate validation still requires exact loopback IP SAN.
awk 'NR==1 && $0=="{"{print;print "    default_sni 127.0.0.1";next}/^\{\$PHARA_SITE\} \{$/{print;print "    tls /fixture/tls.crt /fixture/tls.key";next}{print}' deploy/Caddyfile.messenger > "$work/Caddyfile"
[[ $(grep -c 'tls /fixture/tls.crt /fixture/tls.key' "$work/Caddyfile") == 1 && $(grep -c '^    default_sni 127.0.0.1$' "$work/Caddyfile") == 1 ]]
cat > "$work/sfu.yaml" <<YAML
port: 7880
rtc:
  tcp_port: 7881
  udp_port: 7882
  use_external_ip: false
  node_ip: 127.0.0.1
  enable_loopback_candidate: true
  ips:
    includes: [127.0.0.1/32]
room:
  auto_create: false
  max_participants: 8
  empty_timeout: 60
  departure_timeout: 15
turn:
  enabled: false
keys:
  $sfu_key: $sfu_secret
logging:
  level: warn
YAML
chmod 0444 "$work/sfu.yaml" "$work/tls.crt" "$work/Caddyfile"
cat > "$work/ordinary.yaml" <<'YAML'
services:
  app:
    volumes:
      - ${PHARA_ORDINARY_MEDIA_WORK}/empty-releases:/var/lib/phara-releases:ro
  messenger:
    environment:
      PHARA_VOICE_ENABLED: "false"
      PHARA_VOICE_CANARY_REQUESTED: "false"
      PHARA_VOICE_SUPERVISED_DIRECT_REQUESTED: "false"
      PHARA_VOICE_REGULAR_DIRECT_REQUESTED: "true"
    networks: [messenger-control, messenger-data, voice-control]
    volumes:
      - type: bind
        source: ${PHARA_ORDINARY_MEDIA_WORK}/runtime
        target: /run/phara-voice-regular-direct/runtime
        read_only: true
        bind: {create_host_path: false}
  caddy:
    ports: !reset []
    networks: [default, messenger-control, voice-media]
    volumes:
      - ${PHARA_ORDINARY_MEDIA_WORK}/Caddyfile:/etc/caddy/Caddyfile:ro
      - ${PHARA_ORDINARY_MEDIA_WORK}/tls.crt:/fixture/tls.crt:ro
      - ${PHARA_ORDINARY_MEDIA_WORK}/tls.key:/fixture/tls.key:ro
  livekit:
    image: livekit/livekit-server:v1.14.1@sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c
    pull_policy: never
    platform: linux/amd64
    command: ["--config", "/fixture/sfu.yaml"]
    user: "10001:10001"
    read_only: true
    cap_drop: [ALL]
    security_opt: [no-new-privileges:true]
    restart: "no"
    volumes: ["${PHARA_ORDINARY_MEDIA_WORK}/sfu.yaml:/fixture/sfu.yaml:ro"]
    networks:
      voice-control:
        ipv4_address: 10.77.89.2
      voice-media: {}
    mem_limit: 512m
    cpus: 2.0
networks:
  voice-control:
    internal: true
    ipam:
      config: [{subnet: 10.77.89.0/29}]
  voice-media:
    internal: true
YAML
# Exact ordinary role + registry. Both pairs built/started independently.
stage=ordinary-schema-registry
"${base[@]}" up -d --wait --wait-timeout 90 postgres >/dev/null
workspace_owner_fixture_bootstrap
wa=(-e PHARA_WORKSPACE_M069_APPROVAL=205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3 -e PHARA_WORKSPACE_M070_APPROVAL=86adf2faa62555a77d7671dc7d62b05257359ac11ce77529dd49b7be2ec24675 -e PHARA_WORKSPACE_M071_APPROVAL=41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01 -e PHARA_WORKSPACE_M072_APPROVAL=31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02)
ma=(-e PHARA_MESSENGER_M010_APPROVAL=548dd9d324a8488550ebe447ea35180020fbc6faf33693fe03f89af3040cefec -e PHARA_MESSENGER_M011_APPROVAL=7ec3c13c692eea579dc85d47ed715b7b79893502ced8cbfde7efe5c1ee640882)
if [[ $side == target ]]; then wa+=(-e PHARA_WORKSPACE_M073_APPROVAL=be31089e4528cadb32e32f4ade38bbe1215e8b8ad0bd01afa23720c26d36aa78);ma+=(-e PHARA_MESSENGER_M012_APPROVAL=3ed7f0cb1394091b119568eeb7d6512fd94fc56a6960c55b3c2e325e7e714f85 -e PHARA_MESSENGER_M013_APPROVAL=247bf7cf436f70b45f22f029f5a27ae59af1c4e3c0222213aefc6070ada714dd);fi
"${base[@]}" run --rm --no-deps "${wa[@]}" migrate >/dev/null
workspace_owner_fixture_provision_platform
export PHARA_PLATFORM_SCOPE=$("${base[@]}" run --rm --no-deps --entrypoint /usr/local/bin/phara-platform migrate scope | tail -1 | tr -d '\r')
[[ $PHARA_PLATFORM_SCOPE =~ ^[0-9a-f-]{36}$ ]]
"${overlay[@]}" up -d --wait --wait-timeout 90 messenger-postgres >/dev/null
"${overlay[@]}" run --rm --no-deps "${ma[@]}" messenger-migrate >/dev/null
stage=ordinary-sfu-start
"${overlay[@]}" up -d --no-deps --wait --wait-timeout 90 livekit >/dev/null
# A bounded private control readiness check using existing phara binary in a
# one-shot container attached to the exact project's internal voice network.
for attempt in $(seq 1 30); do
 if docker run --rm --pull never --network "${project}_voice-control" --cap-drop ALL --security-opt no-new-privileges --entrypoint /usr/local/bin/phara "$PHARA_IMAGE" check http://10.77.89.2:7880/ >/dev/null 2>&1; then break; fi
 [[ $attempt != 30 ]];sleep 1
done
stage=ordinary-service-start
"${overlay[@]}" up -d --no-deps --wait --wait-timeout 90 platform app >/dev/null
"${overlay[@]}" up -d --no-deps --wait --wait-timeout 90 messenger >/dev/null
"${overlay[@]}" up -d --no-deps --wait --wait-timeout 90 caddy >/dev/null
stage=running-sfu-image
sfu=$("${overlay[@]}" ps -q livekit); gateway=$("${overlay[@]}" ps -q caddy); messenger=$("${overlay[@]}" ps -q messenger)
for id in "$sfu" "$gateway" "$messenger";do [[ $id =~ ^[a-f0-9]{64}$ ]];done
[[ $(docker inspect -f '{{.Image}}:{{json .Config.Entrypoint}}:{{len .HostConfig.PortBindings}}' "$messenger") == "$expected_image:[\"/usr/local/bin/phara-messenger\"]:0" ]]
[[ $(docker inspect -f '{{len .HostConfig.PortBindings}}' "$gateway") == 0 ]]
[[ $(docker inspect -f '{{.Config.Image}}:{{.Config.User}}:{{.HostConfig.ReadonlyRootfs}}:{{len .HostConfig.PortBindings}}' "$sfu") == 'livekit/livekit-server:v1.14.1@sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c:10001:10001:true:0' ]]
[[ $(docker inspect -f '{{.Image}}' "$sfu") == "$sfu_id" ]]
docker image inspect -f "$sfu_meta" "$sfu_id" > "$work/sfu-image-running.json"
[[ $(python3 -IB "$review/deploy/load/messenger-ordinary-sfu-image.py" "$work/sfu-index.json" "$work/sfu-child.json" "$work/sfu-image-running.json") == "$sfu_id" ]]
printf 'PASS exact registry index, amd64 child, and running SFU config ID\n'
# Startup authorization is real ordinary installed-provider, not legacy.
stage=ordinary-flags
flags=$(docker inspect -f '{{range .Config.Env}}{{if or (eq (index (split . "=") 0) "PHARA_VOICE_ENABLED") (eq (index (split . "=") 0) "PHARA_VOICE_CANARY_REQUESTED") (eq (index (split . "=") 0) "PHARA_VOICE_SUPERVISED_DIRECT_REQUESTED") (eq (index (split . "=") 0) "PHARA_VOICE_REGULAR_DIRECT_REQUESTED")}}{{println .}}{{end}}{{end}}' "$messenger" | sed '/^$/d' | LC_ALL=C sort)
[[ $flags == $'PHARA_VOICE_CANARY_REQUESTED=false\nPHARA_VOICE_ENABLED=false\nPHARA_VOICE_REGULAR_DIRECT_REQUESTED=true\nPHARA_VOICE_SUPERVISED_DIRECT_REQUESTED=false' ]]
printf 'PASS exact ordinary voice flags\n'
stage=ordinary-runtime-mount
[[ $(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/run/phara-voice-regular-direct/runtime"}}{{.Source}}:{{.RW}}:{{.Type}}{{end}}{{end}}' "$messenger") == "$work/runtime:false:bind" ]]
printf 'PASS exact readonly ordinary runtime mount\n'
stage=ordinary-startup-log
docker logs "$messenger" > "$work/messenger.log" 2>&1
if grep -Eq 'voice disabled:|synthetic-fixture-ready' "$work/messenger.log"; then
  reason=unexpected-voice-mode
  for known in regular-direct-unavailable regular-direct-validation-failed configuration-invalid legacy-voice-disabled; do
    if grep -Fq -- "voice disabled: $known" "$work/messenger.log"; then reason=$known;break;fi
  done
  printf 'Ordinary synthetic startup refused: %s\n' "$reason" >&2;exit 1
else
  rc=$?;[[ $rc == 1 ]]
fi
printf 'PASS no ordinary startup refusal\n'
stage=private-topology
container_view='{"id":{{json .Id}},"project":{{json (index .Config.Labels "com.docker.compose.project")}},"service":{{json (index .Config.Labels "com.docker.compose.service")}},"running":{{json .State.Running}},"pid":{{json .State.Pid}},"privileged":{{json .HostConfig.Privileged}},"networkMode":{{json .HostConfig.NetworkMode}},"portBindings":{{json .HostConfig.PortBindings}},"ports":{{json .NetworkSettings.Ports}},"networks":{{json .NetworkSettings.Networks}}}'
network_view='{"name":{{json .Name}},"project":{{json (index .Labels "com.docker.compose.project")}},"network":{{json (index .Labels "com.docker.compose.network")}},"internal":{{json .Internal}},"driver":{{json .Driver}},"subnets":{{json .IPAM.Config}},"containers":{{json .Containers}}}'
verified=$( { docker inspect -f "$container_view" "$sfu" "$gateway" "$messenger";docker network inspect -f "$network_view" "${project}_voice-control" "${project}_voice-media"; } | node "$review/deploy/load/messenger-media-topology.mjs" "$project")
read -r sfu_pid PHARA_MEDIA_CADDY_IP sfu_ip_a sfu_ip_b extra <<< "$verified"; [[ -z ${extra:-} && $sfu_pid =~ ^[1-9][0-9]+$ ]]
printf 'PASS exact isolated SFU topology\n'
stage=network-namespace
PHARA_MEDIA_HOST_NETNS=$(readlink /proc/self/ns/net);PHARA_MEDIA_EXPECTED_NETNS=$(sudo -n /usr/bin/readlink "/proc/$sfu_pid/ns/net");PHARA_MEDIA_NETNS_UID=$(id -u);PHARA_MEDIA_NETNS_GID=$(id -g)
[[ $PHARA_MEDIA_HOST_NETNS =~ ^net:\[[0-9]+\]$ && $PHARA_MEDIA_EXPECTED_NETNS =~ ^net:\[[0-9]+\]$ && $PHARA_MEDIA_HOST_NETNS != "$PHARA_MEDIA_EXPECTED_NETNS" && $PHARA_MEDIA_NETNS_UID =~ ^[1-9][0-9]*$ && $PHARA_MEDIA_NETNS_GID =~ ^[1-9][0-9]*$ ]]
export PHARA_MEDIA_CADDY_IP PHARA_MEDIA_HOST_NETNS PHARA_MEDIA_EXPECTED_NETNS PHARA_MEDIA_NETNS_UID PHARA_MEDIA_NETNS_GID PHARA_MEDIA_NETNS_IPS="$sfu_ip_a $sfu_ip_b"
stage=exact-ledgers
sql(){ "${overlay[@]}" exec -T postgres psql -XAtq -v ON_ERROR_STOP=1 -U phara -d phara -c "$1"; }
ws=72;ms=11;[[ $side == old ]] || { ws=73;ms=13; }
[[ $(sql "SELECT array_agg(version::integer order by version)=ARRAY(SELECT generate_series(1,$ws)) FROM phara_schema_migrations") == t ]]
[[ $("${overlay[@]}" exec -T messenger-postgres psql -XAtq -v ON_ERROR_STOP=1 -U phara_messenger -d messenger -c "SELECT array_agg(version::integer order by version)=ARRAY(SELECT generate_series(1,$ms)) FROM messenger_schema_migrations") == t ]]
printf 'PASS exact ordinary owner/Messenger ledgers\n'
stage=synthetic-sessions
tokens=();for i in 1 2 3;do account=$(sql "INSERT INTO phara_accounts(email,totp_secret,activated_at) VALUES('ordinary-fixture-$i@example.invalid',decode('aa','hex'),clock_timestamp()) RETURNING id"); [[ $account =~ ^[0-9]+$ ]];token=$(openssl rand -base64 32 | tr '+/' '-_' | tr -d '=\n');digest=$(printf %s "$token" | openssl dgst -sha256 -r | cut -d' ' -f1);sql "INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES(decode('$digest','hex'),$account,clock_timestamp()+interval '1 hour',false)" >/dev/null;tokens+=("$token");done
export PHARA_MEDIA_TOKENS_JSON=$(printf '%s\n' "${tokens[@]}" | node --input-type=module -e 'let s="";for await(const c of process.stdin)s+=c;process.stdout.write(JSON.stringify(s.trim().split("\n")))')
stage=isolated-browser-exec
node_bin=$(command -v node);[[ $node_bin == /* ]]
for bin in /usr/bin/nsenter /usr/bin/setpriv /usr/bin/sudo;do [[ $(stat -c %u "$bin") == 0 && $(stat -c %a "$bin") =~ ^[0-7]*[0145][0145]$ ]];done
timeout --signal=TERM --kill-after=15s 5m /usr/bin/sudo -n --preserve-env=HOME,GITHUB_ACTIONS,RUNNER_ENVIRONMENT,PHARA_ORDINARY_MEDIA_SYNTHETIC,PHARA_ORDINARY_MEDIA_HOME,PHARA_MEDIA_TOKENS_JSON,PHARA_MEDIA_CADDY_IP,PHARA_MEDIA_HOST_NETNS,PHARA_MEDIA_EXPECTED_NETNS,PHARA_MEDIA_NETNS_UID,PHARA_MEDIA_NETNS_GID,PHARA_MEDIA_NETNS_IPS,PLAYWRIGHT_BROWSERS_PATH,PHARA_LOAD_BROWSER /usr/bin/nsenter --target "$sfu_pid" --net -- /usr/bin/setpriv --reuid "$PHARA_MEDIA_NETNS_UID" --regid "$PHARA_MEDIA_NETNS_GID" --clear-groups --bounding-set=-all --inh-caps=-all --ambient-caps=-all --no-new-privs -- "$node_bin" "$review/deploy/load/messenger-ordinary-media-browser.mjs"
unset PHARA_MEDIA_TOKENS_JSON
stage=credential-log-absence
# Actual logs never printed; fail on session/signalling/fixture credential leak.
"${overlay[@]}" logs --no-color caddy messenger livekit > "$work/all.log"
require_absent(){
  if grep "$@"; then printf 'Ordinary synthetic log credential absence refused\n' >&2;return 1;else local rc=$?;[[ $rc == 1 ]];fi
}
require_absent -Eq 'access_token=|phara_client_id=|join_request=|eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+' "$work/all.log"
for secret in "${tokens[@]}" "$sfu_secret" "$PHARA_GATEWAY_KEY";do require_absent -Fq -- "$secret" "$work/all.log";done
printf 'PASS actual ordinary media schema %s/%s exact side %s\n' "$ws" "$ms" "$side"
