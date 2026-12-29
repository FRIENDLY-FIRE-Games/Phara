# Hosted-only, single local synthetic pipe. No real credentials or app data.
param([Parameter(Mandatory)][string]$PipeName)
$ErrorActionPreference='Stop'
if (-not $IsWindows -or $env:GITHUB_ACTIONS -cne 'true' -or $env:RUNNER_ENVIRONMENT -cne 'github-hosted' -or $env:RUNNER_OS -cne 'Windows' -or $PipeName -cnotmatch '^phara-private-live-[0-9a-f]{64}$') { exit 1 }
$pipe=$null;$cts=$null;$data=$null;$reader=$null;$phase='pipe-init'
try {
    Add-Type -TypeDefinition @"
using System;
using System.Runtime.InteropServices;
using System.Text;
using Microsoft.Win32.SafeHandles;
public static class PharaFixturePipePeer {
    [DllImport("kernel32.dll", SetLastError=true)] public static extern bool GetNamedPipeClientProcessId(SafePipeHandle pipe, out uint pid);
    [DllImport("kernel32.dll", SetLastError=true)] public static extern bool GetNamedPipeClientSessionId(SafePipeHandle pipe, out uint session);
    [DllImport("kernel32.dll", CharSet=CharSet.Unicode, ExactSpelling=true, SetLastError=true)] private static extern bool GetNamedPipeClientComputerNameW(SafePipeHandle pipe, StringBuilder name, uint size);
    public static bool IsLocal(SafePipeHandle pipe) {
        var name = new StringBuilder(256);
        // ERROR_PIPE_LOCAL (229) is the explicit local result. A returned
        // computer name indicates network transport, even on this machine.
        return !GetNamedPipeClientComputerNameW(pipe, name, (uint)(name.Capacity * sizeof(char))) && Marshal.GetLastWin32Error() == 229;
    }
}
"@
    # Windows single-instance creation is first-instance exclusive. Explicit
    # actual-user ACL is stronger than CurrentUserOnly's token-owner SID on
    # elevated Windows (which may be Administrators). Deny NETWORK at creation,
    # never open a general-access pipe or change permissions on existing objects.
    $identity=[Security.Principal.WindowsIdentity]::GetCurrent()
    try { $sid=$identity.User } finally { $identity.Dispose() }
    if (-not $sid) { throw 'Exact current user SID unavailable' }
    $network=[Security.Principal.SecurityIdentifier]::new('S-1-5-2')
    $security=[IO.Pipes.PipeSecurity]::new()
    $security.SetOwner($sid);$security.SetAccessRuleProtection($true,$false)
    $security.AddAccessRule([IO.Pipes.PipeAccessRule]::new($network,[IO.Pipes.PipeAccessRights]::FullControl,[Security.AccessControl.AccessControlType]::Deny))
    $security.AddAccessRule([IO.Pipes.PipeAccessRule]::new($sid,[IO.Pipes.PipeAccessRights]::FullControl,[Security.AccessControl.AccessControlType]::Allow))
    $pipe=[IO.Pipes.NamedPipeServerStreamAcl]::Create($PipeName,[IO.Pipes.PipeDirection]::InOut,1,[IO.Pipes.PipeTransmissionMode]::Byte,[IO.Pipes.PipeOptions]::Asynchronous,0,0,$security,[IO.HandleInheritability]::None,[IO.Pipes.PipeAccessRights]0)
    $verified=[IO.Pipes.PipesAclExtensions]::GetAccessControl($pipe)
    $rules=@($verified.GetAccessRules($true,$true,[Security.Principal.SecurityIdentifier]))
    if ($verified.GetOwner([Security.Principal.SecurityIdentifier]).Value -cne $sid.Value -or -not $verified.AreAccessRulesProtected -or $rules.Count -ne 2 -or @($rules | Where-Object { -not $_.IsInherited -and $_.IdentityReference.Value -ceq $sid.Value -and $_.AccessControlType -eq [Security.AccessControl.AccessControlType]::Allow -and $_.PipeAccessRights -eq [IO.Pipes.PipeAccessRights]::FullControl }).Count -ne 1 -or @($rules | Where-Object { -not $_.IsInherited -and $_.IdentityReference.Value -ceq $network.Value -and $_.AccessControlType -eq [Security.AccessControl.AccessControlType]::Deny -and ($_.PipeAccessRights -band [IO.Pipes.PipeAccessRights]::ReadWrite) -eq [IO.Pipes.PipeAccessRights]::ReadWrite }).Count -ne 1) { throw 'Exact local pipe ACL required' }
    $cts=[Threading.CancellationTokenSource]::new([TimeSpan]::FromSeconds(10))
    $phase='pipe-ready';[Console]::Out.WriteLine("private-live-phase=$phase");[Console]::Out.Flush()
    # The Node parent sends expected PID and bounded config on its own private
    # stdin after spawning Electron. No input from the pipe can choose this PID.
    $reader=[IO.BinaryReader]::new([Console]::OpenStandardInput())
    [uint32]$expected=$reader.ReadUInt32();[uint32]$length=$reader.ReadUInt32()
    if ($expected -eq 0 -or $length -eq 0 -or $length -gt 16384) { throw 'Fixture input bounds' }
    $data=$reader.ReadBytes([int]$length)
    if ($data.Length -ne $length -or $reader.BaseStream.ReadByte() -ne -1) { throw 'Fixture input framing' }
    $phase='pipe-input';[Console]::Out.WriteLine("private-live-phase=$phase")
    $pipe.WaitForConnectionAsync($cts.Token).GetAwaiter().GetResult()
    [uint32]$actual=0;[uint32]$session=0
    if (-not [PharaFixturePipePeer]::GetNamedPipeClientProcessId($pipe.SafePipeHandle,[ref]$actual) -or $actual -ne $expected -or -not [PharaFixturePipePeer]::GetNamedPipeClientSessionId($pipe.SafePipeHandle,[ref]$session) -or $session -ne [Diagnostics.Process]::GetCurrentProcess().SessionId -or -not [PharaFixturePipePeer]::IsLocal($pipe.SafePipeHandle)) { throw 'Exact local peer required' }
    $phase='pipe-peer';[Console]::Out.WriteLine("private-live-phase=$phase")
    $header=[BitConverter]::GetBytes($length)
    $pipe.WriteAsync($header,0,$header.Length,$cts.Token).GetAwaiter().GetResult()
    $pipe.WriteAsync($data,0,$data.Length,$cts.Token).GetAwaiter().GetResult()
    $pipe.FlushAsync($cts.Token).GetAwaiter().GetResult()
    $ack=[byte[]]::new(1)
    if ($pipe.ReadAsync($ack,0,1,$cts.Token).GetAwaiter().GetResult() -ne 1 -or $ack[0] -ne 65) { throw 'Fixture pipe acknowledgement' }
    $phase='pipe-complete';[Console]::Out.WriteLine("private-live-phase=$phase")
} catch { [Console]::Out.WriteLine("private-live-phase=pipe-refused");exit 1 }
finally { if ($data) { [Array]::Clear($data,0,$data.Length) };if ($reader) {$reader.Dispose()};if ($pipe) {$pipe.Dispose()};if ($cts) {$cts.Dispose()} }
