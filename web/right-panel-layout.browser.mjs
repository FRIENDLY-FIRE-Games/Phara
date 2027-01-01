// Geometry regression for the real service HTML and styles. No server/API
// fixtures are needed: open state is applied exactly as the client applies it.
// Usage: node right-panel-layout.browser.mjs <playwright-core/index.mjs> <browser-exe>
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { pathToFileURL } from "node:url";
const {chromium}=await import(pathToFileURL(process.argv[2]).href);
const browser=await chromium.launch({executablePath:process.argv[3],headless:true});
const src=new URL("./src/",import.meta.url);
const read=name=>readFile(new URL(name,src),"utf8");
const appCSS=await read("app.css"), messengerCSS=await read("messenger/messenger.css");
const clean=markup=>markup.replace(/<script\b[^>]*>[\s\S]*?<\/script>/gi,"").replace(/<link\b[^>]*>/gi,"");
const near=(actual,expected,description)=>assert.ok(Math.abs(actual-expected)<=2,description+": "+actual+" != "+expected);
try {
  const page=await browser.newPage({viewport:{width:1440,height:900}});
  await page.setContent(clean(await read("messenger/index.html")));
  await page.addStyleTag({content:appCSS});
  await page.addStyleTag({content:messengerCSS});
  await page.evaluate(()=>{
    const $=id=>document.getElementById(id);
    $("messenger-unavailable").hidden=true;
    $("messenger-shell").hidden=false;
    $("messenger-no-channel").hidden=true;
    $("messenger-channel-detail").hidden=false;
    for(const id of ["messenger-channel-info","messenger-channel-members","messenger-search","personal-settings-button","header-profile"])$(id).hidden=false;
    $("messenger-chat-host").innerHTML='<section class="messenger-chat-main">Messages</section><div class="messenger-pane-resize messenger-pane-resize-right" hidden></div><aside class="messenger-thread-panel" hidden><header class="messenger-thread-header">Discussion</header></aside>';
    $("messenger-channel-panel").insertAdjacentHTML("beforebegin",'<div class="messenger-pane-resize messenger-pane-resize-right" hidden></div>');
  });
  const messenger=async(mode,width)=>{
    await page.evaluate(({mode,width})=>{
      const $=id=>document.getElementById(id);
      document.body.style.setProperty("--messenger-right-width",width+"px");
      document.body.style.setProperty("--voice-chat-width",width+"px");
      $("messenger-channel-panel").hidden=mode!=="info";
      $("messenger-channel-panel").previousElementSibling.hidden=mode!=="info";
      const chat=$("messenger-chat-host"), thread=chat.querySelector(".messenger-thread-panel");
      thread.hidden=mode!=="thread";thread.previousElementSibling.hidden=mode!=="thread";chat.dataset.threadOpen=String(mode==="thread");
      $("messenger-channel-body").dataset.voice=String(mode==="voice");
      $("messenger-channel-body").dataset.voiceChat=String(mode==="voice");
      $("messenger-voice-host").hidden=mode!=="voice";
      $("messenger-voice-chat-resize").hidden=mode!=="voice";
      $("messenger-voice-chat-toggle").hidden=mode!=="voice";
    },{mode,width});
    const result=await page.evaluate(mode=>{
      const box=s=>{const e=document.querySelector(s),r=e.getBoundingClientRect();return {left:r.left,right:r.right,top:r.top,bottom:r.bottom,width:r.width};};
      const selectors={info:"#messenger-channel-panel",thread:".messenger-thread-panel",voice:"#messenger-chat-host"};
      const panel=document.querySelector(selectors[mode]);
      const rect=box(selectors[mode]),style=getComputedStyle(panel);
      return {panel:rect, header:box(".messenger-toolbar"), actions:box(".messenger-toolbar .header-actions"), main:box(mode==="voice"?"#messenger-voice-host":".messenger-chat-main"), topBorder:parseFloat(style.borderTopWidth), viewport:document.documentElement.clientWidth, height:innerHeight, profile:box("#profile-toggle"), headerBackground:getComputedStyle(document.querySelector(".messenger-toolbar")).backgroundImage};
    },mode);
    near(result.panel.top,0,mode+" top");near(result.panel.right,result.viewport,mode+" right");
    near(result.panel.bottom,result.height,mode+" bottom");near(result.panel.width,width,mode+" width");
    near(result.topBorder,result.header.bottom,mode+" content starts below toolbar");
    assert.ok(result.main.right<=result.panel.left,mode+" main content does not overlap");
    assert.ok(result.actions.right<=result.panel.right&&result.actions.left>=result.panel.left,mode+" toolbar controls stay on right rail");
    assert.match(result.headerBackground,/linear-gradient/);
  };
  await messenger("info",360);await messenger("info",220);await messenger("thread",500);await messenger("voice",400);
  await page.setViewportSize({width:901,height:780});await messenger("info",220);await messenger("voice",280);
  await page.setViewportSize({width:781,height:780});await messenger("thread",220);
  await page.setViewportSize({width:390,height:780});
  await page.evaluate(()=>{const $=id=>document.getElementById(id);$("messenger-channel-body").dataset.voice="false";$("messenger-channel-body").dataset.voiceChat="false";$("messenger-channel-panel").hidden=false;$("messenger-shell").dataset.mobileChannel="true";});
  const compact=await page.locator("#messenger-channel-panel").boundingBox();near(compact.x,0,"mobile info left");near(compact.y,0,"mobile info top");near(compact.width,390,"mobile info fullscreen");near(compact.height,780,"mobile info height");
  await page.evaluate(()=>{
    const $=id=>document.getElementById(id);
    $("messenger-channel-panel").hidden=true;
    const chat=$("messenger-chat-host"),thread=chat.querySelector(".messenger-thread-panel");
    thread.hidden=false;chat.dataset.threadOpen="true";
  });
  assert.equal(await page.locator(".messenger-chat-main").isVisible(),false);
  assert.notEqual(await page.locator(".messenger-thread-panel").evaluate(el=>getComputedStyle(el).position),"fixed");
  await page.evaluate(()=>{
    const $=id=>document.getElementById(id);
    $("messenger-channel-body").dataset.voice="true";$("messenger-channel-body").dataset.voiceChat="true";
    const chat=$("messenger-chat-host");chat.querySelector(".messenger-thread-panel").hidden=true;chat.dataset.threadOpen="false";
    $("messenger-voice-host").hidden=false;
  });
  assert.equal(await page.locator("#messenger-voice-host").isVisible(),false);
  assert.notEqual(await page.locator("#messenger-chat-host").evaluate(el=>getComputedStyle(el).position),"fixed");
  await page.setViewportSize({width:1440,height:900});
  await page.evaluate(()=>document.getElementById("messenger-channel-body").dataset.voiceChat="false");
  assert.equal(await page.locator(".messenger-toolbar").evaluate(el=>getComputedStyle(el).backgroundImage),"none");
  await page.setContent(clean(await read("index.html")));
  await page.addStyleTag({content:appCSS});
  await page.evaluate(()=>{
    const $=id=>document.getElementById(id);
    $("boot-shell").hidden=true;$("account").hidden=false;$("account").dataset.activeView="tasks";$("tasks-view").hidden=false;$("task-area").hidden=false;$("task-area").dataset.cardOpen="";$("task-card").hidden=false;
  });
  const task=await page.evaluate(()=>{
    const box=s=>{const r=document.querySelector(s).getBoundingClientRect();return {left:r.left,right:r.right,top:r.top,bottom:r.bottom,width:r.width};};
    return {panel:box("#task-card"),list:box("#task-list-panel"),header:box(".app-header"),profile:box("#profile-toggle"),headerBackground:getComputedStyle(document.querySelector(".app-header")).backgroundImage,topBorder:parseFloat(getComputedStyle(document.querySelector("#task-card")).borderTopWidth),viewport:document.documentElement.clientWidth,height:innerHeight};
  });
  near(task.panel.top,0,"task top");near(task.panel.right,task.viewport,"task right");near(task.panel.bottom,task.height,"task bottom");near(task.topBorder,task.header.bottom,"task content starts below toolbar");assert.ok(task.list.right<=task.panel.left&&task.profile.left>=task.panel.left);
  assert.match(task.headerBackground,/linear-gradient/);
  const titleTop=await page.locator("#task-card").evaluate(el=>{
    const filler=document.createElement("div");filler.style.height="1800px";el.append(filler);el.scrollTop=500;
    return el.querySelector(".task-card-header").getBoundingClientRect().top;
  });
  assert.ok(titleTop>=task.header.bottom-2,"task title remains reachable while panel scrolls");
  await page.setViewportSize({width:390,height:780});
  assert.equal(await page.locator("#task-list-panel").isVisible(),false);
  assert.notEqual(await page.locator("#task-card").evaluate(el=>getComputedStyle(el).position),"fixed");
  console.log("right panel geometry: desktop info (360/220), thread, voice, task; mobile info, discussion, voice and task passed");
} finally { await browser.close(); }