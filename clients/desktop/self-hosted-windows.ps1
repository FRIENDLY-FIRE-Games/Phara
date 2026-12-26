# Run in a separate pwsh child only on the isolated self-hosted Windows runner.
param([Parameter(Mandatory)][ValidateSet('prepare-electron','package')][string]$Action)
$ErrorActionPreference = 'Stop'
if (!$IsWindows -or $env:RUNNER_ENVIRONMENT -cne 'self-hosted' -or $env:RUNNER_ARCH -cne 'X64') {
    throw 'Only the reviewed self-hosted Windows x64 runner is supported.'
}
Set-Location (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
# Some native downloaders ignore NO_PROXY. Limit direct networking to this child;
# the GitHub runner's own control-plane proxy is not changed.
Get-ChildItem Env: | Where-Object Name -Match '^(HTTP|HTTPS|ALL)_PROXY$' | ForEach-Object {
    Remove-Item -LiteralPath ("Env:" + $_.Name)
}
if ($Action -ceq 'package') {
    npm --prefix clients/desktop run package
    exit $LASTEXITCODE
}

# Electron's native extractor needs VCRUNTIME140.dll, absent in a clean Sandbox.
# Use the official distribution with an independently reviewed publisher pin.
$version = '45.8.2'
$zipName = "electron-v$version-win32-x64.zip"
$sha = '995589212d0daceb6e37e828dcc565765c343aba9bf2b7acbc4f912c8b1be3b3'
$size = 158598101L
$electron = Join-Path $PSScriptRoot 'node_modules\electron'
$lock = Get-Content -LiteralPath (Join-Path $PSScriptRoot 'package-lock.json') -Raw | ConvertFrom-Json -AsHashtable
$package = Get-Content -LiteralPath (Join-Path $electron 'package.json') -Raw | ConvertFrom-Json
$checksums = Get-Content -LiteralPath (Join-Path $electron 'checksums.json') -Raw | ConvertFrom-Json -AsHashtable
if ($lock.packages['node_modules/electron'].version -cne $version -or $package.version -cne $version -or $checksums[$zipName] -cne $sha) {
    throw 'Electron lock and independent publisher checksum must match; review the new release before updating the pin.'
}
if ((Resolve-Path -LiteralPath $electron).Path -cne [IO.Path]::GetFullPath($electron) -or
    ((Get-Item -LiteralPath $electron).Attributes -band [IO.FileAttributes]::ReparsePoint)) {
    throw 'Unexpected Electron package location.'
}
$dist = Join-Path $electron 'dist'
$pathFile = Join-Path $electron 'path.txt'
if (Test-Path -LiteralPath $pathFile) { throw 'Refusing to overwrite an existing Electron install.' }
if (Test-Path -LiteralPath $dist) {
    if ((Get-Item -LiteralPath $dist).Attributes -band [IO.FileAttributes]::ReparsePoint -or @(Get-ChildItem -LiteralPath $dist -Force).Count) {
        throw 'Refusing to overwrite an existing Electron distribution.'
    }
    Remove-Item -LiteralPath $dist
}
$tmp = Join-Path $electron ('.phara-electron-' + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $tmp | Out-Null
$zip = Join-Path $tmp $zipName
$stage = Join-Path $tmp 'dist'
$tar = Join-Path $env:SystemRoot 'System32\tar.exe'
$timeout = [Threading.CancellationTokenSource]::new([TimeSpan]::FromMinutes(6))
$handler = [Net.Http.HttpClientHandler]::new()
$handler.AllowAutoRedirect = $false
$handler.UseProxy = $false
$handler.UseCookies = $false
$http = [Net.Http.HttpClient]::new($handler)
$http.DefaultRequestHeaders.UserAgent.ParseAdd('PharaCI/1.0')
try {
    $uri = [Uri]"https://github.com/electron/electron/releases/download/v$version/$zipName"
    $allowed = @('github.com','release-assets.githubusercontent.com','objects.githubusercontent.com','github-releases.githubusercontent.com')
    for ($i = 0; $i -lt 4; $i++) {
        if ($uri.Scheme -cne 'https' -or $uri.Port -ne 443 -or $uri.UserInfo -or $uri.Fragment -or $uri.Host -cnotin $allowed) {
            throw 'Unexpected Electron download redirect.'
        }
        try { $response = $http.GetAsync($uri, [Net.Http.HttpCompletionOption]::ResponseHeadersRead, $timeout.Token).GetAwaiter().GetResult() }
        catch { throw 'Direct Electron download failed.' }
        try {
            if ([int]$response.StatusCode -in @(301,302,303,307,308)) {
                if (!$response.Headers.Location) { throw 'Invalid Electron redirect.' }
                $uri = [Uri]::new($uri, $response.Headers.Location)
                continue
            }
            if ([int]$response.StatusCode -ne 200 -or ($null -ne $response.Content.Headers.ContentLength -and $response.Content.Headers.ContentLength -ne $size)) {
                throw "Unexpected Electron download status or size ($([int]$response.StatusCode))."
            }
            $stream = $response.Content.ReadAsStream($timeout.Token)
            $file = [IO.File]::Open($zip, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write)
            try {
                $buffer = [byte[]]::new(1MB)
                $count = 0L
                while (($read = $stream.ReadAsync($buffer, 0, $buffer.Length, $timeout.Token).GetAwaiter().GetResult()) -gt 0) {
                    $count += $read
                    if ($count -gt $size) { throw 'Electron archive exceeds the pinned size.' }
                    $file.Write($buffer, 0, $read)
                }
                if ($count -ne $size) { throw 'Incomplete Electron archive.' }
                $file.Flush($true)
            } finally { $file.Dispose(); $stream.Dispose() }
            break
        } finally { $response.Dispose() }
    }
    if (!(Test-Path -LiteralPath $zip -PathType Leaf) -or (Get-Item -LiteralPath $zip).Length -ne $size -or
        (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash.ToLowerInvariant() -cne $sha) {
        throw 'Electron publisher download checksum mismatch.'
    }
    $entries = @(& $tar -tf $zip)
    if ($LASTEXITCODE -ne 0 -or $entries.Count -lt 1 -or $entries.Count -gt 1000) { throw 'Electron archive listing failed.' }
    $seen = [Collections.Generic.HashSet[string]]::new([StringComparer]::OrdinalIgnoreCase)
    foreach ($entry in $entries) {
        $norm = $entry.Replace('\','/').TrimEnd('/')
        if (!$norm -or $norm.StartsWith('/') -or $norm.Contains(':') -or ($norm.Split('/') -contains '..') -or
            ($norm.Split('/') -contains '.') -or $norm.Contains('//') -or !$seen.Add($norm)) {
            throw 'Unsafe or duplicate Electron archive path.'
        }
    }
    $details = @(& $tar -tvf $zip)
    if ($LASTEXITCODE -ne 0 -or $details.Count -ne $entries.Count -or @($details | Where-Object { $_ -notmatch '^[d-]' -or $_ -match ' -> | link to ' }).Count) {
        throw 'Unsafe Electron archive link or entry type.'
    }
    New-Item -ItemType Directory -Path $stage | Out-Null
    & $tar -xf $zip -C $stage
    if ($LASTEXITCODE -ne 0 -or !(Test-Path -LiteralPath "$stage\electron.exe" -PathType Leaf) -or
        (Get-Content -LiteralPath "$stage\version" -Raw).TrimStart('v') -cne $version -or
        @(Get-ChildItem -LiteralPath $stage -Recurse -Force | Where-Object { $_.Attributes -band [IO.FileAttributes]::ReparsePoint }).Count) {
        throw 'Invalid extracted Electron distribution.'
    }
    # The source and destination are known exact descendants of the verified package path.
    if ((Resolve-Path -LiteralPath $stage).Path -cne [IO.Path]::GetFullPath($stage) -or
        [IO.Path]::GetDirectoryName([IO.Path]::GetFullPath($dist)) -cne $electron) { throw 'Unexpected extraction target.' }
    Move-Item -LiteralPath $stage -Destination $dist
    [IO.File]::WriteAllText($pathFile, 'electron.exe', [Text.UTF8Encoding]::new($false))
    node -e "const fs=require('node:fs'); if(!fs.existsSync(require('./clients/desktop/node_modules/electron'))) throw Error('Electron binary unavailable')"
    if ($LASTEXITCODE -ne 0) { throw 'Electron binary check failed.' }
    $actualVersion = (& "$dist\electron.exe" --version | Out-String).Trim().TrimStart('v')
    if ($LASTEXITCODE -ne 0 -or $actualVersion -cne $version) { throw 'Electron executable version check failed.' }
    Write-Host "Verified official Electron $version x64 ($size bytes)."
} finally {
    $http.Dispose()
    $timeout.Dispose()
    if (Test-Path -LiteralPath $tmp) {
        if ((Resolve-Path -LiteralPath $tmp).Path -cne [IO.Path]::GetFullPath($tmp) -or
            [IO.Path]::GetDirectoryName([IO.Path]::GetFullPath($tmp)) -cne $electron) { throw 'Unexpected Electron staging path.' }
        Remove-Item -LiteralPath $tmp -Recurse -Force
    }
}
