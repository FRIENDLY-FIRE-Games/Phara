#!/usr/bin/env bash
# Source in CI only. Hosted calls keep their original commands; the isolated
# guest consumes the exact reviewed public-only cache, never a host mount.
phara_go_cache_root=/opt/phara-public-go
phara_go_cache_manifest_sha=bc1e26ddd0df112f18d80a1c58093323950d01383af942c883e1db0d987ca065

phara_verify_go_cache() {
  local root=$phara_go_cache_root
  if [[ ! -d "$root/proxy" || ! -d "$root/scanner" || -L "$root" ]]; then
    echo '::error title=Public Go cache::Reviewed Linux guest cache unavailable'
    return 1
  fi
  # Only the sealed public seed is accepted, not a mutable checkout/cache.
  if [[ $(stat -c %u "$root") != 0 ]] ||
     [[ -n $(find "$root" \( -type l -o ! -user root -o -perm /022 \) -print -quit) ]] ||
     [[ $(find "$root" -type f | wc -l) != 381 ]] ||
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

# CI-only transport overlay for exact current and historical Dockerfiles. The
# source checkout is not modified: two known Go instructions receive the same
# read-only public BuildKit context. Require each line exactly once, fail closed
# on a changed Dockerfile. Hosted/prod Dockerfiles and commands stay unchanged.
phara_go_build() {
  local context=$1
  shift
  if [[ ${RUNNER_ENVIRONMENT:-} != self-hosted ]]; then
    docker build "$@" "$context"
    return
  fi
  phara_verify_go_cache || return
  local temp
  temp=$(mktemp "${RUNNER_TEMP:?}/phara-go-Dockerfile.XXXXXX") || return
  if ! awk '
    BEGIN { mount="RUN --mount=type=bind,from=phara-public-go,target=/phara-go-proxy,ro env GOPROXY=file:///phara-go-proxy GOSUMDB=sum.golang.org GOPRIVATE= GONOSUMDB=none GONOPROXY=none GOVCS=*:off GOTOOLCHAIN=local " }
    $0 == "RUN go mod download" { print mount "go mod download"; download++; next }
    $0 == "RUN CGO_ENABLED=0 go build -trimpath -o /build/phara ./cmd/phara" { print mount "CGO_ENABLED=0 go build -mod=readonly -trimpath -o /build/phara ./cmd/phara"; build++; next }
    { print }
    END { if (download != 1 || build != 1) exit 1 }
  ' "$context/Dockerfile" > "$temp"; then
    rm -f -- "$temp"
    echo '::error title=Public Go cache::Dockerfile Go instructions changed; no unsafe fallback'
    return 1
  fi
  local rc=0
  docker build --build-context "phara-public-go=$phara_go_cache_root/proxy" --file "$temp" "$@" "$context" || rc=$?
  rm -f -- "$temp"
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
