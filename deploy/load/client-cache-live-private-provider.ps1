# Actual hosted Windows only: preinstalled PostgreSQL17, fresh owned cluster.
# No Windows service, default PGDATA, installation, trust-store or PC changes.
$ErrorActionPreference = 'Stop'
if (-not $IsWindows -or $env:GITHUB_ACTIONS -cne 'true' -or $env:RUNNER_ENVIRONMENT -cne 'github-hosted' -or $env:RUNNER_OS -cne 'Windows') { throw 'Hosted Windows fixture required' }
$expectedBin = Join-Path $env:ProgramFiles 'PostgreSQL\17\bin'
if (-not $env:PGBIN -or -not (Test-Path -LiteralPath $expectedBin)) { throw 'Preinstalled PostgreSQL17 unavailable' }
$bin = (Resolve-Path -LiteralPath $env:PGBIN).Path
if (-not [String]::Equals($bin,(Resolve-Path -LiteralPath $expectedBin).Path,[StringComparison]::OrdinalIgnoreCase)) { throw 'Exact preinstalled PostgreSQL17 bin required' }
$tools = @{}
foreach ($name in @('initdb','pg_ctl','createdb','psql')) {
    $file = Join-Path $bin "$name.exe"
    $item = Get-Item -LiteralPath $file
    if ($item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw 'Physical PG binary required' }
    $version = (& $file --version | Out-String).Trim()
    if ($LASTEXITCODE -ne 0 -or $version -notmatch 'PostgreSQL\) 17\.\d+$') { throw 'PostgreSQL17 binary version required' }
    $tools[$name]=$file
}
if (Get-Process postgres -ErrorAction SilentlyContinue) { throw 'Existing postgres process; refusing fixture' }
$port=55449
$listener=[Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback,$port);$listener.Start();$listener.Stop()
if (-not $env:RUNNER_TEMP -or -not [IO.Path]::IsPathRooted($env:RUNNER_TEMP) -or $env:RUNNER_TEMP.StartsWith('\\')) { throw 'Canonical runner temp required' }
$root=(Resolve-Path -LiteralPath $env:RUNNER_TEMP).Path
$nonce=[Guid]::NewGuid().ToString('N').Substring(0,24)
$marker="phara-cache-proof-$nonce"
$owned=Join-Path $root "phara-private-live-pg-$nonce"
if (Test-Path -LiteralPath $owned) { throw 'Owned fixture path collision' }
New-Item -ItemType Directory -Path $owned | Out-Null
$data=Join-Path $owned 'data';$pw=Join-Path $owned 'fixture-password.txt';$log=Join-Path $owned 'postgres.log'
try {
    # Synthetic local-only password, not a credential from user/repo secrets.
    Set-Content -LiteralPath $pw -Value 'fixture' -Encoding ascii
    & $tools.initdb -D $data -U phara_fixture -A scram-sha-256 --pwfile=$pw --encoding=UTF8 --locale=C | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Owned initdb failed' }
    Remove-Item -LiteralPath $pw -Force
    & $tools.pg_ctl -D $data -o "-p $port -h 127.0.0.1 -c cluster_name=$marker -c shared_buffers=64MB -c max_connections=12" -l $log -w start
    if ($LASTEXITCODE -ne 0) { throw 'Owned PostgreSQL start failed' }
    $env:PGPASSWORD='fixture'
    & $tools.createdb -h 127.0.0.1 -p $port -U phara_fixture phara_restoration_authority_fixture
    if ($LASTEXITCODE -ne 0) { throw 'Owned database create failed' }
    $identity=(& $tools.psql -X -v ON_ERROR_STOP=1 -Atq -h 127.0.0.1 -p $port -U phara_fixture -d phara_restoration_authority_fixture -c "SELECT current_database()='phara_restoration_authority_fixture' AND inet_server_addr()=inet '127.0.0.1' AND inet_client_addr()=inet '127.0.0.1' AND inet_server_port()=$port AND current_setting('listen_addresses')='127.0.0.1' AND current_setting('cluster_name')='$marker' AND to_regclass('public.phara_accounts') IS NULL AND to_regclass('public.phara_schema_migrations') IS NULL" | Out-String).Trim()
    if ($LASTEXITCODE -ne 0 -or $identity -cne 't') { throw 'Owned fresh loopback cluster identity failed' }
    $env:GOTOOLCHAIN='go1.27.5'
    $goVersion=(& go env GOVERSION | Out-String).Trim()
    if ($LASTEXITCODE -ne 0 -or $goVersion -cne 'go1.27.5') { throw 'Exact Go toolchain required' }
    $env:DATABASE_URL="postgres://phara_fixture:fixture@127.0.0.1:$port/phara_restoration_authority_fixture?sslmode=disable"
    $env:PHARA_AUTH_KEY='AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA='
    & go run ./cmd/phara migrate
    if ($LASTEXITCODE -ne 0) { throw 'Owned fixture migration failed' }
    $env:PHARA_TEST_RESTORATION_AUTHORITY_FIXTURE='1'
    $env:PHARA_TEST_RESTORATION_AUTHORITY_DATABASE_URL=$env:DATABASE_URL
    $env:PHARA_TEST_RESTORATION_AUTHORITY_CLUSTER=$marker
    $env:PHARA_TEST_PRIVATE_LIVE_DPAPI='1'
    $proofOutput=@(& go test ./internal/auth -run '^(TestWorkspaceRestorationAuthorityDraftFixture|TestPrivateTaskSnapshotCanonicalFixture|TestPrivateDocumentSnapshotCanonicalFixture)$' -count=1 -timeout 6m -v 2>&1)
    $proofExit=$LASTEXITCODE
    $proofOutput | Write-Output
    if ($proofExit -ne 0) { throw 'Actual live receipt/provider proof failed' }
    if (-not ($proofOutput | Where-Object { [string]$_ -clike '*private-live-boundary: PASS (actual hosted DPAPI, distinct processes); actual same-server PG/TLS receipt before/after, revoke/rejoin/lineage and expiry denial*' })) { throw 'Actual same-job live provider marker missing' }
    if (-not ($proofOutput | Where-Object { [string]$_ -clike '*private-live-document-boundary: PASS (actual hosted DPAPI, distinct processes); actual same-server PG/TLS receipt before/after, revoke/rejoin/lineage and expiry denial*' })) { throw 'Actual live document provider proof missing' }
    if (-not ($proofOutput | Where-Object { [string]$_ -clike '*actual private published document receipt: manual gen1 plain current publication, exact native codec, draft/rich/anchor/session/revoke/lineage/version/digest/expiry denial and observed publication row-lock race PASS*' })) { throw 'Actual document receipt proof missing' }
    if (-not ($proofOutput | Where-Object { [string]$_ -clike '--- PASS: TestPrivateDocumentSnapshotCanonicalFixture *' })) { throw 'Document canonical fixture missing' }
    if (-not ($proofOutput | Where-Object { [string]$_ -clike '--- PASS: TestWorkspaceRestorationAuthorityDraftFixture *' })) { throw 'Actual fresh PG authority suite missing' }
    foreach ($db in @('phara_cache_message_identity_fixture','phara_cache_message_messenger_fixture')) {
        & $tools.createdb -h 127.0.0.1 -p $port -U phara_fixture $db
        if ($LASTEXITCODE -ne 0) { throw 'Owned message database create failed' }
        $identity=(& $tools.psql -X -v ON_ERROR_STOP=1 -Atq -h 127.0.0.1 -p $port -U phara_fixture -d $db -c "SELECT current_database()='$db' AND inet_server_addr()=inet '127.0.0.1' AND inet_client_addr()=inet '127.0.0.1' AND inet_server_port()=$port AND current_setting('listen_addresses')='127.0.0.1' AND current_setting('cluster_name')='$marker' AND NOT EXISTS(SELECT 1 FROM pg_tables WHERE schemaname='public')" | Out-String).Trim()
        if ($LASTEXITCODE -ne 0 -or $identity -cne 't') { throw 'Owned fresh message database guard failed' }
    }
    $env:PHARA_TEST_MESSAGE_IDENTITY_DATABASE_URL="postgres://phara_fixture:fixture@127.0.0.1:$port/phara_cache_message_identity_fixture?sslmode=disable"
    $env:PHARA_TEST_MESSAGE_MESSENGER_DATABASE_URL="postgres://phara_fixture:fixture@127.0.0.1:$port/phara_cache_message_messenger_fixture?sslmode=disable"
    $env:DATABASE_URL=$env:PHARA_TEST_MESSAGE_IDENTITY_DATABASE_URL
    & go run ./cmd/phara migrate
    if ($LASTEXITCODE -ne 0) { throw 'Owned message identity fixture migration failed' }
    $env:PHARA_TEST_MESSAGE_LIVE_IDENTITY='1'
    $env:PHARA_TEST_MESSAGE_LIVE_PROVIDER='1'
    $messageOutput=@(& go test ./internal/messenger -run '^TestPrivateMessageReceiptLiveIdentityFixture$' -count=1 -timeout 4m -v 2>&1)
    $messageExit=$LASTEXITCODE
    $messageOutput | Write-Output
    if ($messageExit -ne 0) { throw 'Actual message receipt/provider proof failed' }
    if (-not ($messageOutput | Where-Object { [string]$_ -clike '*private-live-message-boundary: PASS (actual hosted DPAPI, distinct processes); actual same-server PG/TLS receipt before/after, identity epoch revoke, expiry denial and actual message hide without session rotation*' })) { throw 'Actual live message provider marker missing' }
    if (-not ($messageOutput | Where-Object { [string]$_ -clike '*private-message-live-attachment: actual stored attachment + current reader ACL + incomplete projection denied*' })) { throw 'Actual attachment denial marker missing' }
    if (-not ($messageOutput | Where-Object { [string]$_ -clike '--- PASS: TestPrivateMessageReceiptLiveIdentityFixture *' })) { throw 'Actual live identity message suite missing' }
} finally {
    # Stop only the exact disposable data directory. No service control, no
    # process-name kill, no cleanup if owned identity or port release uncertain.
    if (Test-Path -LiteralPath (Join-Path $data 'PG_VERSION')) {
        & $tools.pg_ctl -D $data status | Out-Null
        $status=$LASTEXITCODE
        if ($status -eq 0) { & $tools.pg_ctl -D $data -m fast -w stop; if ($LASTEXITCODE -ne 0) { throw 'Owned PG stop failed' } }
        elseif ($status -ne 3) { throw 'Owned PG status uncertain' }
        & $tools.pg_ctl -D $data status | Out-Null
        if ($LASTEXITCODE -ne 3) { throw 'Owned PG still active' }
    }
    $listener=[Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback,$port);$listener.Start();$listener.Stop()
    $resolved=(Resolve-Path -LiteralPath $owned).Path
    if (-not [String]::Equals($resolved,$owned,[StringComparison]::OrdinalIgnoreCase) -or -not [String]::Equals((Split-Path -Parent $resolved),$root,[StringComparison]::OrdinalIgnoreCase) -or (Split-Path -Leaf $resolved) -cne "phara-private-live-pg-$nonce") { throw 'Owned cleanup path uncertain' }
    Remove-Item -LiteralPath $resolved -Recurse -Force
    Write-Output 'Exact owned hosted PG port released'
}
