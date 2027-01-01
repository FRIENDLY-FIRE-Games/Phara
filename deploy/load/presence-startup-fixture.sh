#!/usr/bin/env bash
# Called only by the existing isolated, disposable platform-compose CI fixture.
# Uses fresh synthetic credentials, no production data, routes or host paths.
presence_fixture_cleanup(){
  if [[ -d "$work/presence-fixture" && "$work" == /tmp/* && ! -L "$work/presence-fixture" ]]; then
    rm -rf -- "$work/presence-fixture"
  fi
}
presence_fixture_check(){
  [[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "${PHARA_PLATFORM_COMPOSE_FIXTURE:-}" == 1 && "$project" == phara && "$work" == /tmp/* && -d "$work" && ! -L "$work" ]]
  [[ ! -e "$work/presence-fixture" && ! -L "$work/presence-fixture" ]]
  local p="$work/presence-fixture" ca owner messenger name src
  umask 077
  mkdir -m 700 -- "$p"
  ca="$p/ca"; owner="$p/owner"; messenger="$p/messenger"
  mkdir -m 700 -- "$ca" "$owner" "$messenger"
  openssl genpkey -algorithm ED25519 -out "$ca/ca.key" >/dev/null 2>&1
  openssl req -new -x509 -key "$ca/ca.key" -out "$ca/ca.pem" -days 1 -subj '/CN=Disposable presence fixture CA' -addext 'basicConstraints=critical,CA:TRUE' -addext 'keyUsage=critical,keyCertSign,cRLSign' >/dev/null 2>&1
  printf '%s\n' 'basicConstraints=critical,CA:FALSE' 'keyUsage=critical,digitalSignature' 'extendedKeyUsage=serverAuth' 'subjectAltName=DNS:app' > "$ca/app.ext"
  printf '%s\n' 'basicConstraints=critical,CA:FALSE' 'keyUsage=critical,digitalSignature' 'extendedKeyUsage=clientAuth' > "$ca/direct.ext"
  for name in app direct; do
    openssl genpkey -algorithm ED25519 -out "$ca/$name.key" >/dev/null 2>&1
    openssl req -new -key "$ca/$name.key" -out "$ca/$name.csr" -subj "/CN=$name" >/dev/null 2>&1
    openssl x509 -req -in "$ca/$name.csr" -CA "$ca/ca.pem" -CAkey "$ca/ca.key" -CAcreateserial -out "$ca/$name.pem" -days 1 -extfile "$ca/$name.ext" >/dev/null 2>&1
  done
  openssl verify -purpose sslserver -verify_hostname app -CAfile "$ca/ca.pem" "$ca/app.pem" >/dev/null
  openssl verify -purpose sslclient -CAfile "$ca/ca.pem" "$ca/direct.pem" >/dev/null
  openssl rand -base64 32 > "$ca/direct-request"
  openssl rand -base64 32 > "$ca/direct-response"
  for name in app direct; do
    openssl x509 -in "$ca/$name.pem" -pubkey -noout | openssl pkey -pubin -outform DER | openssl dgst -sha256 -binary | openssl base64 -A > "$ca/$name.spki"
  done
  # The host path is synthetic; mount targets, file ownership/modes, mutual
  # TLS and directional pins are exactly the production runtime contract.
  for src in 'direct-request:direct-request' 'direct-response:direct-response' 'direct-peer-spki:direct.spki' 'peer-ca.pem:ca.pem' 'app-cert.pem:app.pem' 'app-key.pem:app.key'; do
    sudo -n install -o root -g 10001 -m 0440 "$ca/${src#*:}" "$owner/phara_presence_${src%%:*}"
  done
  for src in 'direct-request:direct-request' 'direct-response:direct-response' 'owner-spki:app.spki' 'owner-ca.pem:ca.pem' 'direct-client-cert.pem:direct.pem' 'direct-client-key.pem:direct.key'; do
    sudo -n install -o root -g 10001 -m 0440 "$ca/${src#*:}" "$messenger/phara_presence_${src%%:*}"
  done
  export PHARA_PRESENCE_CONTROL_INCARNATION="$(sql "SELECT incarnation::text FROM phara_presence_review_epoch WHERE singleton AND phase='open'")"
  [[ "$PHARA_PRESENCE_CONTROL_INCARNATION" =~ ^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$ ]]
  export PHARA_PRESENCE_CONTROL_SUBNET=172.30.240.16/29 PHARA_PRESENCE_CONTROL_GATEWAY=172.30.240.17 PHARA_PRESENCE_CONTROL_LISTEN_IP=172.30.240.18
  export PHARA_PRESENCE_ENABLED=1 PHARA_PRESENCE_PRIVATE_ENABLED=1 PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED=1 PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED=1 PHARA_PRESENCE_DIRECT_ENABLED=1 PHARA_PRESENCE_MEMBERS_ENABLED=1
  [[ -z "$(docker network ls --filter name='^phara_presence-control$' --format '{{.ID}}')" ]]
  # The only change to the checked-in overlay is its root on the disposable
  # runner. Existing project/durable fixture and exact M072/M011 ledgers stay.
  sed "s@/etc/phara/presence-control@$p@g" compose.presence-private.review.yaml > "$p/overlay.yaml"
  overlay+=(-f "$p/overlay.yaml")
  "${overlay[@]}" config -q
  "${overlay[@]}" up -d --no-deps --force-recreate --wait --wait-timeout 90 app
  "${overlay[@]}" exec -T app /usr/local/bin/phara presence-private-file-metadata owner
  "${overlay[@]}" up -d --no-deps --force-recreate --wait --wait-timeout 90 messenger
  "${overlay[@]}" exec -T messenger /usr/local/bin/phara presence-private-file-metadata messenger
  "${overlay[@]}" exec -T messenger /usr/local/bin/phara presence-private-local-state enabled
  "${overlay[@]}" exec -T messenger /usr/local/bin/phara check http://127.0.0.1:8080/readyz
  [[ "$(curl -s -o /dev/null -w '%{http_code}' "$origin/internal/presence-review/local-readyz")" == 404 ]]
  echo 'PASS actual ordinary Presence startup and mutually authenticated direct/member readiness on M072/M011'
}
