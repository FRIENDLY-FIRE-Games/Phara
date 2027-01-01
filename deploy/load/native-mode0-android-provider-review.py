#!/usr/bin/env python3
"""Official emulator provider observation and real mode0 startup popup only.
No WebView TLS bypass or simulated remote login. Fails if popup unavailable."""
import subprocess,time,xml.etree.ElementTree as ET,re,os
assert os.environ.get("GITHUB_ACTIONS")=="true" and os.environ.get("RUNNER_ENVIRONMENT")=="github-hosted" and os.environ.get("PHARA_MODE0_ANDROID_FIXTURE")=="1"
def adb(*args):return subprocess.check_output(["adb",*args],text=True,timeout=30)
def nodes():
    adb("shell","uiautomator","dump","/sdcard/phara-mode0.xml")
    return list(ET.fromstring(adb("shell","cat","/sdcard/phara-mode0.xml")).iter("node"))
def find(desc, prefix=False):
    for _ in range(20):
        rows=nodes()
        matched=[n for n in rows if n.get("package")=="games.friendlyfire.phara" and n.get("clickable")=="true" and n.get("enabled")=="true" and (n.get("content-desc","").startswith(desc) if prefix else n.get("content-desc")==desc)]
        if len(matched)==1:return matched[0]
        time.sleep(.5)
    print("MODE0_ANDROID_CONTROL_DIAGNOSTIC",desc,"matched",len(matched))
    for n in rows:
        if n.get("package")=="games.friendlyfire.phara":
            print({k:n.get(k,"") for k in ("class","text","content-desc","bounds","focused","focusable","enabled","clickable")})
    print("\n".join(line for line in adb("shell","dumpsys","window","windows").splitlines() if "mCurrentFocus" in line or "mFocusedApp" in line))
    raise RuntimeError("expected unique actual enabled clickable native control: "+desc)
def bounds(n):return tuple(map(int,re.findall(r"\d+",n.get("bounds",""))))
def click(n):
    x,y,a,b=bounds(n)
    adb("shell","input","tap",str((x+a)//2),str((y+b)//2))
provider=adb("shell","dumpsys","webviewupdate")
assert "Current WebView package" in provider and re.search(r"Current WebView package.*\(",provider)
print(provider)
adb("shell","am","start","-W","-n","games.friendlyfire.phara/.MainActivity")
anchor=find("Меню приложения");before=bounds(anchor)
print("MODE0_ANDROID_FIRST_TAP anchor bounds",before,"focused",anchor.get("focused"),"enabled",anchor.get("enabled"))
click(anchor) # exactly one physical tap, never a hidden retry
header=find("Серверы:",True);h=bounds(header)
print("MODE0_ANDROID_FIRST_TAP actual header after single tap",h,header.get("content-desc"))
assert h[1]>=before[3], "popup must be anchored below actual menu button"
click(header)
collapsed=find("Серверы:",True);assert "раскрыть" in collapsed.get("content-desc","")
click(collapsed)
expanded=find("Серверы:",True);assert "свернуть" in expanded.get("content-desc","")
adb("shell","input","keyevent","KEYCODE_BACK")
anchor=find("Меню приложения");assert bounds(anchor)==before
assert not any(n.get("content-desc","").startswith("Серверы:") for n in nodes())
print("PASS actual Android first physical tap opens native popup, anchored/expand/collapse/Back")
print("PASS official installed WebView provider observed and actual signed mode0 Android startup menu anchored/expand/collapse/Back")
print("REMOTE_ANDROID_WEBVIEW_NOT_PROVEN: isolated profile capability and system-trusted HTTPS old-server session need distinct device fixture")
