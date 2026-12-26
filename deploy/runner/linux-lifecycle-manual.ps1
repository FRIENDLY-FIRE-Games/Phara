# REVIEWED ONE-SHOT SOURCE ONLY. Never run from a PR checkout or install as a
# service/task. Copy into an administrator-owned reviewed directory before an
# explicitly approved manual invocation. No GitHub token or arbitrary command.
[CmdletBinding()]
param(
    [Parameter(Mandatory)][ValidateSet("Inspect","StartClean","StopReset")][string]$Operation,
    [Parameter(Mandatory)][Guid]$CheckpointId,
    [Parameter(Mandatory)][ValidatePattern('^Phara-Clean-Base-Generic(?:-v[1-9][0-9]*)?$')][string]$CheckpointName,
    [ValidatePattern('^[a-fA-F0-9]{64}$')][string]$AclSha256,
    [ValidatePattern('^[a-f0-9]{32}$')][string]$ReviewNonce,
    [long]$RunId, [long]$Attempt, [long]$JobId
)
$ErrorActionPreference='Stop'
Set-StrictMode -Version Latest
# Host-specific constants are intentionally not distributed. An administrator
# must fill these exact independently reviewed values in a local admin-owned
# copy, review/hash it, and only then set configured=true. Never use environment
# or command-line path/VM overrides. This repository template cannot operate.
$configured=$false
$vmId=[Guid]::Empty
$vmName='<reviewed fixed VM name>'
$storage='<reviewed fixed absolute dedicated VM storage directory>'
$baseDisk='<reviewed fixed absolute base VHD path>'
$stateRoot='<reviewed fixed absolute ordinary host state directory>'
$expectedMac='<reviewed fixed 12 hexadecimal MAC>'
$expectedSwitch='<reviewed fixed switch name>'
$approvedCheckpoint=[Guid]::Empty
$approvedCheckpointName='<reviewed fixed checkpoint name>'
$approvedAclSha256='<reviewed fixed canonical ACL SHA256>'
if(-not $configured -or $vmId -eq [Guid]::Empty -or $approvedCheckpoint -eq [Guid]::Empty -or
    $vmId -eq $approvedCheckpoint -or $CheckpointId -ne $approvedCheckpoint -or $CheckpointName -cne $approvedCheckpointName -or
    $approvedAclSha256 -notmatch '^[a-fA-F0-9]{64}$' -or ($Operation -ne 'Inspect' -and $AclSha256 -ine $approvedAclSha256) -or
    $expectedMac -notmatch '^[a-fA-F0-9]{12}$' -or $vmName -match '[<>]' -or $expectedSwitch -match '[<>]' -or
    @($storage,$baseDisk,$stateRoot | Where-Object {$_ -match '[<>]' -or $_ -notmatch '^[a-zA-Z]:\\'}).Count -ne 0){
    throw 'Unconfigured or mismatched local administrator-reviewed host identity; refusing all operations'
}

if(-not ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    throw 'Administrator approval required for exact Phara VM lifecycle'
}
# Run explicitly via system Windows PowerShell -NoProfile; suppress user module
# lookup in this elevated process. The reviewed host currently has Hyper-V 2.0.
$env:PSModulePath='C:\Windows\System32\WindowsPowerShell\v1.0\Modules'
if([Diagnostics.Process]::GetCurrentProcess().MainModule.FileName -ine 'C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe'){throw 'Use exact system Windows PowerShell -NoProfile'}
Import-Module -Name 'C:\Windows\System32\WindowsPowerShell\v1.0\Modules\Hyper-V\2.0.0.0\Hyper-V.psd1' -ErrorAction Stop
function Assert-NoReparse([string]$Absolute) {
    $current=[IO.Path]::GetFullPath($Absolute)
    while($current) {
        $item=Get-Item -LiteralPath $current -Force -ErrorAction Stop
        if($item.Attributes -band [IO.FileAttributes]::ReparsePoint){throw 'Reparse path refused'}
        $parent=[IO.Path]::GetDirectoryName($current)
        if(-not $parent -or $parent -eq $current){break}
        $current=$parent
    }
}
function Read-State([string]$LiteralName) {
    if($LiteralName -notin @('controller.lock','active.json')){throw 'Unexpected lease filename'}
    $file=Join-Path $stateRoot $LiteralName
    Assert-NoReparse $file
    if((Get-Item -LiteralPath $file).Length -gt 65536){throw 'Oversized lease file'}
    Get-Content -LiteralPath $file -Raw | ConvertFrom-Json
}
function Assert-ApprovedLease {
    if(-not $ReviewNonce -or $RunId -le 0 -or $Attempt -le 0 -or $JobId -le 0){throw 'Exact reviewed job tuple and controller nonce required'}
    $owner=Read-State 'controller.lock'
    $lease=Read-State 'active.json'
    if($owner.nonce -cne $ReviewNonce -or $owner.pid -le 0 -or $owner.pid -gt [int]::MaxValue){throw 'Controller owner changed'}
    $controller=Get-Process -Id ([int]$owner.pid) -ErrorAction Stop
    $started=([DateTimeOffset]$controller.StartTime.ToUniversalTime()).ToUnixTimeMilliseconds()
    if($controller.Path -ine 'C:\Program Files\nodejs\node.exe' -or [Math]::Abs($started-[long]$owner.startedAt) -gt 5000){throw 'Controller PID/start identity changed'}
    if($lease.os -cne 'linux' -or $lease.review.runId -ne $RunId -or $lease.review.attempt -ne $Attempt -or $lease.review.jobId -ne $JobId){throw 'Lease job identity changed'}
    $allowed=@{
        '.github/workflows/ci.yml'=@{job='checks';events=@('pull_request')}
        '.github/workflows/dependency-upgrade.yml'=@{job='rehearsal';events=@('pull_request','workflow_dispatch')}
        '.github/workflows/mixed-load-rehearsal.yml'=@{job='rehearsal';events=@('workflow_dispatch')}
        '.github/workflows/native-android-ci.yml'=@{job='android-apk';events=@('pull_request','workflow_dispatch')}
        '.github/workflows/security.yml'=@{job='dependencies';events=@('pull_request','workflow_dispatch')}
        '.github/workflows/native-release-workflow.yml'=@{job='test-catalog';events=@('pull_request','workflow_dispatch','workflow_run')}
    }
    $policy=$allowed[[string]$lease.review.workflow]
    if(-not $policy -or $lease.review.jobName -cne $policy.job -or $lease.review.event -cnotin $policy.events){throw 'Unreviewed production or workflow operation'}
    if($Operation -eq 'StartClean'){
        if($lease.phase -cne 'preparing' -or ($lease.PSObject.Properties.Name -contains 'guest')){throw 'Fresh preparing lease required'}
    } else {
        if($lease.phase -cne 'cleanup' -or $lease.guest.os -cne 'linux' -or [Guid]$lease.guest.vmId -ne $vmId -or [Guid]$lease.guest.checkpointId -ne $CheckpointId){throw 'Exact owned cleanup lease required'}
    }
}
function Exact-VM {
    $vm=Get-VM -Id $vmId -ErrorAction Stop
    if($vm.Name -cne $vmName -or $vm.Id -ne $vmId){throw 'Wrong VM identity'}
    $disks=@(Get-VMHardDiskDrive -VM $vm)
    if($disks.Count -ne 1){throw 'Unexpected runner disk count'}
    $diskPath=[IO.Path]::GetFullPath($disks[0].Path)
    $prefix=$storage.TrimEnd('\')+'\'
    for($i=0;$i -lt 12;$i++){
        if(-not $diskPath.StartsWith($prefix,[StringComparison]::OrdinalIgnoreCase)){throw 'Runner disk outside dedicated storage'}
        Assert-NoReparse $diskPath
        $disk=Get-VHD -Path $diskPath -ErrorAction Stop
        if(-not $disk.ParentPath){break}
        $diskPath=[IO.Path]::GetFullPath($disk.ParentPath)
    }
    if($diskPath -ine $baseDisk -or $disk.ParentPath){throw 'Runner disk chain does not end at exact base VHD'}
    if(Get-VMDvdDrive -VM $vm | Where-Object Path){throw 'Unexpected mounted ISO'}
    $adapters=@(Get-VMNetworkAdapter -VM $vm)
    if($adapters.Count-ne 1 -or $adapters[0].SwitchName -cne $expectedSwitch -or $adapters[0].MacAddress -ine $expectedMac){throw 'Runner adapter identity changed'}
    $guestService=Get-VMIntegrationService -VM $vm | Where-Object Id -eq '6C09BB55-D683-4DA0-8931-C9BF705F6480'
    if($guestService -and $guestService.Enabled){throw 'Guest host integration unexpectedly enabled'}
    return $vm
}
function Exact-Checkpoint($VM) {
    $found=@(Get-VMSnapshot -VM $VM | Where-Object Id -eq $CheckpointId)
    if($found.Count-ne 1 -or $found[0].Name -cne $CheckpointName){throw 'Reviewed generic checkpoint not found'}
    return $found[0]
}
function Acl-Hash($VM) {
    $rows=@(Get-VMNetworkAdapterExtendedAcl -VMName $VM.Name | Sort-Object Weight,Direction |
       Select-Object Weight,Action,Direction,RemoteIPAddress,LocalIPAddress,Protocol,LocalPort,RemotePort,Stateful,IdleSessionTimeout)
    if($rows.Count -lt 2){throw 'Expected dedicated network ACL'}
    $json=ConvertTo-Json -InputObject $rows -Depth 4 -Compress
    $hasher=[Security.Cryptography.SHA256]::Create()
    try{([BitConverter]::ToString($hasher.ComputeHash([Text.Encoding]::UTF8.GetBytes($json)))).Replace('-','').ToLowerInvariant()}
    finally{$hasher.Dispose()}
}
function Await-VMJob($Job) {
    $result=Wait-Job -Job $Job -Timeout 120
    if(-not $result){throw 'VM operation timed out; inspect exact job before any further lifecycle action'}
    if($Job.State -ne 'Completed'){throw 'Exact VM operation failed'}
    Receive-Job -Job $Job -ErrorAction Stop | Out-Null
    Remove-Job -Job $Job
}
$vm=Exact-VM
$snapshot=Exact-Checkpoint $vm
if($Operation -eq 'Inspect'){
    [pscustomobject]@{status='inspected';vmId=$vm.Id;checkpointId=$snapshot.Id;checkpointName=$snapshot.Name;state=[string]$vm.State;aclSha256=(Acl-Hash $vm)} | ConvertTo-Json -Compress
    exit 0
}
Assert-ApprovedLease
if(-not $AclSha256){throw 'Reviewed network ACL hash required'}
if($Operation -eq 'StartClean'){
    if($vm.State-ne 'Off' -or (Acl-Hash $vm) -ine $AclSha256){throw 'Exact OFF VM and reviewed baseline ACL required'}
    $available=(Get-CimInstance Win32_OperatingSystem).FreePhysicalMemory*1KB
    if($available -lt 10GB -or (Get-PSDrive C).Free -lt 100GB){throw 'Insufficient host resources'}
    Await-VMJob (Restore-VMSnapshot -VMSnapshot $snapshot -Confirm:$false -AsJob)
    $vm=Exact-VM
    if($vm.State-ne 'Off' -or (Acl-Hash $vm) -ine $AclSha256){throw 'Restored baseline not verified'}
    Assert-ApprovedLease
    Await-VMJob (Start-VM -VM $vm -AsJob)
    $vm=Exact-VM
    if($vm.State-ne 'Running'){throw 'Owned VM did not start'}
    [pscustomobject]@{status='started';vmId=$vm.Id;checkpointId=$snapshot.Id;runId=$RunId;attempt=$Attempt;jobId=$JobId;nonce=$ReviewNonce} | ConvertTo-Json -Compress
}else{
    # Stop always precedes reset, but only after exact owned cleanup lease.
    if($vm.State-ne 'Off'){Await-VMJob (Stop-VM -VM $vm -TurnOff -Confirm:$false -AsJob)}
    $vm=Exact-VM
    if($vm.State-ne 'Off'){throw 'Owned VM stop not verified'}
    $snapshot=Exact-Checkpoint $vm
    Await-VMJob (Restore-VMSnapshot -VMSnapshot $snapshot -Confirm:$false -AsJob)
    $vm=Exact-VM
    if($vm.State-ne 'Off' -or (Acl-Hash $vm) -ine $AclSha256){throw 'Clean reset baseline not verified; leave VM off'}
    [pscustomobject]@{status='reset-off';vmId=$vm.Id;checkpointId=$snapshot.Id;runId=$RunId;attempt=$Attempt;jobId=$JobId;nonce=$ReviewNonce} | ConvertTo-Json -Compress
}
