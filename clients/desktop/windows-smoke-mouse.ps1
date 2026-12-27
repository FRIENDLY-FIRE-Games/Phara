# Hosted disposable Windows runner only. Never invoke on a developer machine.
param([Parameter(Mandatory)][long]$WindowHandle,[Parameter(Mandatory)][uint32]$FixturePid,[Parameter(Mandatory)][uint32]$LauncherPid,[Parameter(Mandatory)][string]$FixtureExecutable)
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -cne 'true' -or $env:RUNNER_ENVIRONMENT -cne 'github-hosted' -or $env:RUNNER_OS -cne 'Windows') { throw 'hosted Windows fixture only' }
# Verify direct process lineage independently of the Inspector transport.
# Playwright creates a cmd.exe wrapper on Windows (shell=true).
$fixture=Get-CimInstance Win32_Process -Filter "ProcessId=$FixturePid" -Property ProcessId,ParentProcessId,ExecutablePath,CreationDate
if (!$fixture -or !$fixture.ExecutablePath -or ![string]::Equals([IO.Path]::GetFullPath($fixture.ExecutablePath),[IO.Path]::GetFullPath($FixtureExecutable),[StringComparison]::OrdinalIgnoreCase)) { throw 'fixture executable mismatch' }
if ($FixturePid -ne $LauncherPid) {
  $launcher=Get-CimInstance Win32_Process -Filter "ProcessId=$LauncherPid" -Property ProcessId,ExecutablePath,CreationDate
  if (!$launcher -or $fixture.ParentProcessId -ne $LauncherPid -or !$launcher.ExecutablePath -or ![string]::Equals([IO.Path]::GetFullPath($launcher.ExecutablePath),[IO.Path]::GetFullPath($env:ComSpec),[StringComparison]::OrdinalIgnoreCase) -or $launcher.CreationDate -gt $fixture.CreationDate) { throw 'fixture launcher lineage mismatch' }
}
Add-Type -TypeDefinition @"
using System;
using System.Runtime.InteropServices;
public static class PharaSmokeMouse {
  [StructLayout(LayoutKind.Sequential)] public struct Point { public int X,Y; }
  [StructLayout(LayoutKind.Sequential)] public struct Rect { public int Left,Top,Right,Bottom; }
  [StructLayout(LayoutKind.Sequential)] public struct MouseInput { public int X,Y; public uint Data,Flags,Time; public UIntPtr Extra; }
  [StructLayout(LayoutKind.Sequential)] public struct Input { public uint Type; public MouseInput Mouse; }
  [DllImport("user32.dll")] public static extern IntPtr SetThreadDpiAwarenessContext(IntPtr value);
  [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
  [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr window,out uint process);
  [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr window);
  [DllImport("user32.dll")] public static extern bool GetClientRect(IntPtr window,out Rect rect);
  [DllImport("user32.dll")] public static extern bool ClientToScreen(IntPtr window,ref Point point);
  [DllImport("user32.dll")] public static extern IntPtr WindowFromPoint(Point point);
  [DllImport("user32.dll")] public static extern IntPtr GetAncestor(IntPtr window,uint flags);
  [DllImport("user32.dll")] public static extern bool GetCursorPos(out Point point);
  [DllImport("user32.dll")] public static extern bool SetCursorPos(int x,int y);
  [DllImport("user32.dll")] public static extern short GetAsyncKeyState(int key);
  [DllImport("user32.dll")] public static extern uint SendInput(uint count,Input[] inputs,int size);
  public static bool LeftHeld() { return (GetAsyncKeyState(1)&0x8000)!=0; }
  public static bool Button(uint flag) { var value=new Input{Type=0,Mouse=new MouseInput{Flags=flag}}; return SendInput(1,new[]{value},Marshal.SizeOf(typeof(Input)))==1; }
}
"@
$hwnd = [IntPtr]::new($WindowHandle)
if ([PharaSmokeMouse]::SetThreadDpiAwarenessContext([IntPtr]::new(-4)) -eq [IntPtr]::Zero) { throw 'DPI awareness failed' }
$held = $false
function Assert-Window {
  [uint32]$owner = 0
  $null = [PharaSmokeMouse]::GetWindowThreadProcessId($hwnd,[ref]$owner)
  if ($owner -ne $FixturePid -or ![PharaSmokeMouse]::IsWindowVisible($hwnd) -or [PharaSmokeMouse]::GetForegroundWindow() -ne $hwnd) { throw 'fixture not foreground' }
}
function Assert-Point([int]$x,[int]$y) {
  Assert-Window
  $r = [PharaSmokeMouse+Rect]::new(); $o = [PharaSmokeMouse+Point]::new()
  if (![PharaSmokeMouse]::GetClientRect($hwnd,[ref]$r) -or ![PharaSmokeMouse]::ClientToScreen($hwnd,[ref]$o)) { throw 'client bounds unavailable' }
  if ($x -lt $o.X -or $y -lt $o.Y -or $x -ge ($o.X + $r.Right) -or $y -ge ($o.Y + $r.Bottom)) { throw 'outside fixture client' }
  $p = [PharaSmokeMouse+Point]::new(); $p.X=$x; $p.Y=$y
  if ([PharaSmokeMouse]::GetAncestor([PharaSmokeMouse]::WindowFromPoint($p),2) -ne $hwnd) { throw 'point not owned by fixture' }
}
try {
  Assert-Window
  [Console]::WriteLine('READY')
  while ($null -ne ($line=[Console]::ReadLine())) {
    if ($line -ceq 'close') { break }
    if ($line -cmatch '^move (-?\d{1,6}) (-?\d{1,6})$') {
      $x=[int]$Matches[1];$y=[int]$Matches[2];Assert-Point $x $y
      if ([PharaSmokeMouse]::LeftHeld() -ne $held) { throw 'unexpected physical button state' }
      if (![PharaSmokeMouse]::SetCursorPos($x,$y)) { throw 'move failed' }
    } elseif ($line -ceq 'down') {
      if ($held -or [PharaSmokeMouse]::LeftHeld()) { throw 'already held' }
      $p=[PharaSmokeMouse+Point]::new();if (![PharaSmokeMouse]::GetCursorPos([ref]$p)) { throw 'cursor unavailable' };Assert-Point $p.X $p.Y
      if (![PharaSmokeMouse]::Button(2)) { throw 'down failed' };$held=$true
    } elseif ($line -ceq 'up') {
      if ($held) { if (![PharaSmokeMouse]::Button(4)) { throw 'up failed' };$held=$false }
    } else { throw 'unknown mouse command' }
    Start-Sleep -Milliseconds 18
    if ([PharaSmokeMouse]::LeftHeld() -ne $held) { throw 'physical button transition failed' }
    [Console]::WriteLine('OK')
  }
} finally { if ($held) { $null=[PharaSmokeMouse]::Button(4) } }
