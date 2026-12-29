"use strict";
const assert=require("node:assert/strict"),path=require("node:path"),{spawn}=require("node:child_process"),{createInterface}=require("node:readline");
// Generic/local test runs continue to use Playwright CDP, including developer PCs.
function hostedWindows(){return process.platform==="win32"&&process.env.GITHUB_ACTIONS==="true"&&process.env.RUNNER_ENVIRONMENT==="github-hosted"&&process.env.RUNNER_OS==="Windows";}
function verifyFixtureLineage(info,profile,executable,launcherPid){
  assert.ok(Number.isSafeInteger(info.pid)&&info.pid>0&&Number.isSafeInteger(launcherPid)&&launcherPid>0,"fixture process IDs");
  assert.equal(path.resolve(info.profile).toLowerCase(),path.resolve(profile).toLowerCase());
  assert.equal(path.resolve(info.executable).toLowerCase(),path.resolve(executable).toLowerCase());
  // Playwright uses childProcess.spawn({shell:true}) on Windows: process()
  // returns the cmd wrapper, not the actual Electron process over Inspector.
  assert.ok(info.pid===launcherPid||info.ppid===launcherPid,"fixture must be the launched process or exact direct child");
}
async function createFixtureMouse(app,profile,executable){
  if(!hostedWindows())return null;
  const info=await app.evaluate(({app,BrowserWindow})=>{const wins=BrowserWindow.getAllWindows();if(wins.length!==1)throw Error("expected one fixture window");const w=wins[0];return {pid:process.pid,ppid:process.ppid,executable:process.execPath,hwnd:w.getNativeWindowHandle().readBigUInt64LE().toString(),profile:app.getPath("userData"),visible:w.isVisible(),focused:w.isFocused()};});
  const launcherPid=app.process().pid;verifyFixtureLineage(info,profile,executable,launcherPid);assert.ok(info.visible&&info.focused&&/^\d+$/.test(info.hwnd),"expected exact visible focused fixture window");
  const child=spawn("pwsh",["-NoLogo","-NoProfile","-NonInteractive","-File",path.join(__dirname,"windows-smoke-mouse.ps1"),"-WindowHandle",info.hwnd,"-FixturePid",String(info.pid),"-LauncherPid",String(launcherPid),"-FixtureExecutable",path.resolve(executable)],{windowsHide:true,stdio:["pipe","pipe","inherit"]});
  const output=createInterface({input:child.stdout}),pending=[];let failure,ended=false,last;
  const fail=error=>{failure=error;while(pending.length)pending.shift().reject(error);};
  output.on("line",line=>{const command=pending.shift();if(!command){fail(Error("unexpected native fixture input response"));return;}if(line!==command.expected)command.reject(Error("native fixture input response rejected"));else command.resolve();});
  child.stdin.on("error",fail);child.on("error",fail);child.on("exit",()=>{ended=true;fail(Error("native fixture input helper exited"));});
  function expect(expected,send,timeout=5000){if(failure)return Promise.reject(failure);return new Promise((resolve,reject)=>{const timer=setTimeout(()=>{fail(Error("native fixture input timeout"));child.stdin.end();},timeout);pending.push({expected,resolve:()=>{clearTimeout(timer);resolve();},reject:e=>{clearTimeout(timer);reject(e);}});if(send)child.stdin.write(send+"\n");});}
  async function close(){if(!ended){try{await expect("OK","up");}catch{}child.stdin.end("close\n");await Promise.race([new Promise(resolve=>child.once("exit",resolve)),new Promise(resolve=>setTimeout(resolve,1500))]);if(!ended)child.kill();}output.close();}
  try{await expect("READY",null,12000);}catch(error){await close();throw error;}
  console.log("Using actual Win32 mouse input in the owned hosted fixture window (no CDP drag/OS hover mismatch)");
  return {async move(x,y,{steps=1}={}){assert.ok(Number.isFinite(x)&&Number.isFinite(y)&&Number.isInteger(steps)&&steps>=1&&steps<=50);const from=last||{x,y},points=Array.from({length:steps},(_,i)=>({x:from.x+(x-from.x)*(i+1)/steps,y:from.y+(y-from.y)*(i+1)/steps}));
    const coords=await app.evaluate(({BrowserWindow,screen},points)=>{const w=BrowserWindow.getAllWindows().find(win=>win.webContents.getURL()==="phara-shell://app/shell.html"),b=w.getContentBounds();if(w.webContents.getZoomFactor()!==1)throw Error("unexpected fixture zoom");return points.map(p=>{if(p.x<0||p.y<0||p.x>=b.width||p.y>=b.height)throw Error("fixture coordinate out of bounds");return screen.dipToScreenPoint({x:Math.round(b.x+p.x),y:Math.round(b.y+p.y)});});},points);
    for(const point of coords)await expect("OK",`move ${point.x} ${point.y}`);last={x,y};},down:()=>expect("OK","down"),up:()=>expect("OK","up"),close};
}
module.exports={hostedWindows,verifyFixtureLineage,createFixtureMouse};
