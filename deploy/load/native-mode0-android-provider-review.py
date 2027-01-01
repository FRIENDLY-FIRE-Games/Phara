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
        rows=[n for n in nodes() if (n.get("content-desc","").startswith(desc) if prefix else n.get("content-desc")==desc)]
        if len(rows)==1:return rows[0]
        time.sleep(.5)
    raise RuntimeError("expected unique actual native control")
def bounds(n):return tuple(map(int,re.findall(r"\d+",n.get("bounds",""))))
def click(n):
    x,y,a,b=bounds(n)
    adb("shell","input","tap",str((x+a)//2),str((y+b)//2))
provider=adb("shell","dumpsys","webviewupdate")
assert "Current WebView package" in provider and re.search(r"Current WebView package.*\(",provider)
print(provider)
adb("shell","am","start","-W","-n","games.friendlyfire.phara/.MainActivity")
anchor=find("Меню приложения");before=bounds(anchor)
click(anchor)
header=find("Серверы:",True);h=bounds(header)
assert h[1]>=before[3], "popup must be anchored below actual menu button"
click(header)
collapsed=find("Серверы:",True);assert "раскрыть" in collapsed.get("content-desc","")
click(collapsed)
expanded=find("Серверы:",True);assert "свернуть" in expanded.get("content-desc","")
adb("shell","input","keyevent","KEYCODE_BACK")
anchor=find("Меню приложения");assert bounds(anchor)==before
assert not any(n.get("content-desc","").startswith("Серверы:") for n in nodes())
print("PASS official installed WebView provider observed and actual signed mode0 Android startup menu anchored/expand/collapse/Back")
print("REMOTE_ANDROID_WEBVIEW_NOT_PROVEN: isolated profile capability and system-trusted HTTPS old-server session need distinct device fixture")
