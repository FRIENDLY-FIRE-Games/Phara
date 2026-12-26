#!/usr/bin/env bash
# Source in CI only. Hosted calls keep their original commands; the isolated
# guest consumes the exact reviewed public-only cache, never a host mount.
phara_go_cache_root=/opt/phara-public-go
phara_go_cache_manifest_sha=9937a9c9d18500dffba1fa9e439c1889d3a2cc683351e31a991967b37db7d812

phara_verify_go_cache() {
  local root=$phara_go_cache_root
  if [[ ! -d "$root/proxy" || ! -d "$root/scanner" || -L "$root" ]]; then
    echo '::error title=Public Go cache::Reviewed Linux guest cache unavailable'
    return 1
  fi
  # Only the sealed public seed is accepted, not a mutable checkout/cache.
  if [[ $(stat -c %u "$root") != 0 ]] ||
     [[ -n $(find "$root" \( -type l -o ! -user root -o -perm /022 \) -print -quit) ]] ||
     [[ $(find "$root" -type f | wc -l) != 384 ]] ||
     ! printf '%s  %s\n' "$phara_go_cache_manifest_sha" "$root/SHA256SUMS" | sha256sum --check --status; then
    echo '::error title=Public Go cache::Reviewed cache inventory or permissions changed'
    return 1
  fi
  if ! (cd "$root" && sha256sum --strict --check --status SHA256SUMS); then
    echo '::error title=Public Go cache::Reviewed public cache checksum mismatch'
    return 1
  fi
}

# Preserve the Go checksum database and committed go.sum verification. A missing
# cache entry fails closed; never switch to direct VCS or an unverified proxy.
phara_go_run() {
  if [[ ${RUNNER_ENVIRONMENT:-} != self-hosted ]]; then
    docker run "$@"
    return
  fi
  phara_verify_go_cache || return
  docker run --mount "type=bind,source=$phara_go_cache_root/proxy,target=/phara-go-proxy,readonly" \
    -e GOPROXY=file:///phara-go-proxy -e GOSUMDB=sum.golang.org -e GOPRIVATE= \
    -e GONOSUMDB=none -e GONOPROXY=none -e GOVCS='*:off' -e GOTOOLCHAIN=local \
    "$@"
}

# npm's transport is scoped only to the reviewed lockfile install. No Docker
# proxy build arguments, registry credentials, lifecycle scripts or alternate
# host fallback; the host CONNECT gate still enforces the exact public registry.
phara_npm_proxy() {
  local proxy=${HTTPS_PROXY:-} port
  if [[ ! $proxy =~ ^http://172\.24\.240\.1:([1-9][0-9]{3,4})$ || ${https_proxy:-} != "$proxy" ]]; then
    echo '::error title=Public npm dependencies::Reviewed JIT proxy unavailable' >&2
    return 1
  fi
  port=${BASH_REMATCH[1]}
  if (( port < 1024 || port > 65535 )); then
    echo '::error title=Public npm dependencies::Invalid JIT proxy port' >&2
    return 1
  fi
  printf '%s' "$proxy"
}

phara_verify_npm_lock() {
  if ! node - "$1" <<'NODE'
const fs=require('node:fs');
try {
  const lock=JSON.parse(fs.readFileSync(process.argv[2],'utf8'));
  if(lock.lockfileVersion!==3||!lock.packages||Array.isArray(lock.packages))throw Error();
  const entries=Object.entries(lock.packages).filter(([name])=>name!=='');
  if(!entries.length)throw Error();
  for(const [,entry] of entries){
    const u=new URL(entry.resolved),s=entry.integrity;
    if(u.origin!=='https://registry.npmjs.org'||u.username||u.password||u.search||u.hash||!u.pathname.endsWith('.tgz')||typeof s!=='string'||!/^sha512-[A-Za-z0-9+/]{86}==$/.test(s)||Buffer.from(s.slice(7),'base64').length!==64||Buffer.from(s.slice(7),'base64').toString('base64')!==s.slice(7))throw Error();
  }
}catch{process.exitCode=1;}
NODE
  then
    echo '::error title=Public npm dependencies::Lockfile contains an unreviewed origin or integrity format' >&2
    return 1
  fi
}

phara_npm_ci() {
  local directory=$1
  if [[ ${RUNNER_ENVIRONMENT:-} != self-hosted ]]; then
    npm ci --prefix "$directory" --ignore-scripts --no-audit --no-fund
    return
  fi
  local proxy
  proxy=$(phara_npm_proxy) || return
  phara_verify_npm_lock "$directory/package-lock.json" || return
  npm ci --prefix "$directory" --ignore-scripts --no-audit --no-fund \
    --registry=https://registry.npmjs.org/ "--https-proxy=$proxy" --noproxy= --strict-ssl=true --maxsockets=4
}

# CI-only transport overlay for exact current and historical Dockerfiles. The
# source checkout is not modified: exact Go instructions receive the same
# read-only public BuildKit context; one npm instruction gets a scoped proxy.
# Platform/messenger builds are an optional exact pair (legacy source has neither).
# Require each line exactly once, fail closed
# on a changed Dockerfile. Hosted/prod Dockerfiles and commands stay unchanged.
phara_go_build() {
  local context=$1
  shift
  if [[ ${RUNNER_ENVIRONMENT:-} != self-hosted ]]; then
    docker build "$@" "$context"
    return
  fi
  phara_verify_go_cache || return
  local temp proxy
  proxy=$(phara_npm_proxy) || return
  phara_verify_npm_lock "$context/web/package-lock.json" || return
  temp=$(mktemp "${RUNNER_TEMP:?}/phara-go-Dockerfile.XXXXXX") || return
  if ! awk -v npm_proxy="$proxy" '
    BEGIN { mount="RUN --mount=type=bind,from=phara-public-go,target=/phara-go-proxy,ro env GOPROXY=file:///phara-go-proxy GOSUMDB=sum.golang.org GOPRIVATE= GONOSUMDB=none GONOPROXY=none GOVCS=*:off GOTOOLCHAIN=local " }
    $0 == "RUN npm ci --ignore-scripts --no-audit --no-fund" { print $0 " --registry=https://registry.npmjs.org/ --https-proxy=" npm_proxy " --noproxy= --strict-ssl=true --maxsockets=4"; npm++; next }
    $0 == "RUN go mod download" { print mount "go mod download"; download++; next }
    $0 == "RUN CGO_ENABLED=0 go build -trimpath -o /build/phara ./cmd/phara" { print mount "CGO_ENABLED=0 go build -mod=readonly -trimpath -o /build/phara ./cmd/phara"; build++; next }
    $0 == "RUN CGO_ENABLED=0 go build -trimpath -o /build/phara-platform ./cmd/phara-platform" { print mount "CGO_ENABLED=0 go build -mod=readonly -trimpath -o /build/phara-platform ./cmd/phara-platform"; platform++; next }
    $0 == "RUN CGO_ENABLED=0 go build -trimpath -o /build/phara-messenger ./cmd/phara-messenger" { print mount "CGO_ENABLED=0 go build -mod=readonly -trimpath -o /build/phara-messenger ./cmd/phara-messenger"; messenger++; next }
    /(^|[[:space:]])go[[:space:]]+build([[:space:]]|$)/ { unknown++; next }
    { print }
    END { if (npm != 1 || download != 1 || build != 1 || unknown || platform != messenger || platform > 1 || messenger > 1) exit 1 }
  ' "$context/Dockerfile" > "$temp"; then
    rm -f -- "$temp"
    echo '::error title=Public Go cache::Dockerfile reviewed Go/npm instructions changed; no unsafe fallback'
    return 1
  fi
  # The hosted Actions log API may not retain self-hosted output. Stream the
  # existing build output and retain only one fixed diagnostic category locally.
  # Never persist raw output, pass unreviewed proxy variables, or change the build.
  local diagnosis category rc=0
  local -a pipeline_status
  diagnosis=$(mktemp "${RUNNER_TEMP:?}/phara-build-category.XXXXXX") || { rm -f -- "$temp"; return 1; }
  if docker build --build-context "phara-public-go=$phara_go_cache_root/proxy" --file "$temp" "$@" "$context" 2>&1 |
    awk -v result="$diagnosis" '
      { print; fflush(); line=tolower($0) }
      line ~ /failed to read dockerfile|unable to prepare context|failed to get build context|invalid build context|failed to calculate checksum|failed to walk.*(no such file|permission denied)/ {context=1}
      line ~ /unknown flag.*build-context|failed to find.*buildx|buildx component is missing|cannot connect to the docker daemon|failed to dial.*docker|failed to solve.*unsupported.*(frontend|capabilit)|unsupported frontend capability|buildkit is enabled but/ {builder=1}
      line ~ /dockerfile parse error|unknown instruction|invalid mount|invalid field.*mount/ {syntax=1}
      line ~ /too many requests|toomanyrequests|pull rate limit|failed to authorize|failed to fetch.*token|pull access denied|manifest unknown|no matching manifest|failed to resolve source metadata/ {registry=1}
      line ~ /lookup .*no such host|temporary failure in name resolution|dial tcp|connection refused|connection reset|i\/o timeout|context deadline exceeded|tls handshake timeout|x509:|certificate signed by unknown authority|proxyconnect tcp/ {network=1}
      line ~ /no space left on device|disk quota exceeded/ {disk=1}
      line ~ /npm (err!|error)|npm ci.*(failed|exit code)/ {npm=1}
      line ~ /go:.*(module lookup disabled|reading file:|verifying module|checksum mismatch|missing go.sum|no such file)|go mod download.*(failed|exit code)/ {go=1}
      END {
        code="unclassified"
        if (disk) code="disk"; else if (builder) code="builder"; else if (syntax) code="dockerfile-syntax";
        else if (context) code="build-context"; else if (npm) code="npm"; else if (go) code="go-cache";
        else if (network) code="network"; else if (registry) code="registry";
        print code > result
      }
    '; then
    pipeline_status=("${PIPESTATUS[@]}")
  else
    pipeline_status=("${PIPESTATUS[@]}")
  fi
  rc=${pipeline_status[0]}
  if (( rc == 0 && pipeline_status[1] != 0 )); then rc=${pipeline_status[1]}; fi
  if (( rc != 0 )); then
    category=$(cat "$diagnosis") || category=unclassified
    case "$category" in disk|builder|dockerfile-syntax|build-context|npm|go-cache|network|registry|unclassified) ;; *) category=unclassified;; esac
    printf '::error title=Self-hosted Docker build::Build failed (%s, exit %d)\n' "$category" "$rc"
  fi
  rm -f -- "$diagnosis" "$temp"
  return "$rc"
}

phara_go_security_scan() {
  phara_verify_go_cache || return
  # The JIT dispatcher provides this exact job-scoped CONNECT endpoint. It
  # accepts only approved destinations, including vuln.go.dev:443 for this job.
  # Docker does not implicitly forward the runner's environment to containers.
  local proxy=${HTTPS_PROXY:-} port
  if [[ ! $proxy =~ ^http://172\.24\.240\.1:([1-9][0-9]{3,4})$ || ${https_proxy:-} != "$proxy" ]]; then
    echo '::error title=Go security database::Reviewed JIT proxy unavailable'
    return 1
  fi
  port=${BASH_REMATCH[1]}
  if (( port < 1024 || port > 65535 )); then
    echo '::error title=Go security database::Invalid JIT proxy port'
    return 1
  fi
  docker run --rm --mount "type=bind,source=$phara_go_cache_root,target=/phara-public-go,readonly" \
    -v "$GITHUB_WORKSPACE:/src:ro" -w /src \
    -e "HTTPS_PROXY=$proxy" -e "https_proxy=$proxy" -e NO_PROXY= -e no_proxy= \
    -e HTTP_PROXY= -e http_proxy= -e ALL_PROXY= -e all_proxy= \
    -e GOPROXY=file:///phara-public-go/proxy -e GOSUMDB=sum.golang.org -e GOPRIVATE= \
    -e GONOSUMDB=none -e GONOPROXY=none -e GOVCS='*:off' -e GOTOOLCHAIN=local \
    golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e \
    sh -ec '
      go version
      cd /phara-public-go/scanner
      if ! go build -mod=readonly -trimpath -o /tmp/govulncheck ./cmd/govulncheck; then
        echo "::error title=Go security scanner::Pinned public source build failed"
        exit 1
      fi
      if ! curl --noproxy "" --proto "=https" --silent --fail --max-time 40 --output /dev/null https://vuln.go.dev/index/db.json; then
        echo "::error title=Go security database::Fresh official public database unavailable"
        exit 1
      fi
      cd /src
      exec /tmp/govulncheck -db https://vuln.go.dev ./...
    '
}
