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
const headerColors={dark:"rgb(7, 11, 20)",light:"rgb(221, 217, 210)"};
const luminance=color=>color.match(/\d+/g).slice(0,3).map(n=>Number(n)/255).map(v=>v<=.04045?v/12.92:((v+.055)/1.055)**2.4).reduce((sum,v,i)=>sum+[.2126,.7152,.0722][i]*v,0);
const palette=({header,canvas,sidebar,ink,muted,theme})=>{assert.equal(header,headerColors[theme]);assert.ok(luminance(header)<luminance(canvas)&&luminance(header)<luminance(sidebar),"dedicated header darker than canvas and sidebar");for(const fg of [ink,muted])assert.ok((Math.max(luminance(header),luminance(fg))+.05)/(Math.min(luminance(header),luminance(fg))+.05)>=4.5,"text contrast on header");};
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
    $("messenger-channel-detail").hidden=false;$("messenger-header-add").hidden=false;
    for(const id of ["messenger-channel-info","messenger-channel-members","messenger-search","personal-settings-button","header-profile"])$(id).hidden=false;
    $("messenger-chat-host").innerHTML='<section class="messenger-chat-main"><header class="messenger-voice-chat-heading"><h2>Voice channel</h2><button class="header-icon-button" type="button">×</button></header>Messages</section><div class="messenger-pane-resize messenger-pane-resize-right" tabindex="0" hidden></div><aside class="messenger-thread-panel" hidden><header class="messenger-thread-header"><h2>Discussion</h2><button type="button">×</button></header></aside>';
    $("messenger-channel-panel").insertAdjacentHTML("beforebegin",'<div class="messenger-pane-resize messenger-pane-resize-right" tabindex="0" hidden></div>');
  });
  const checkPalette=async(selector)=>palette(await page.evaluate(selector=>{const header=document.querySelector(selector);const probe=document.createElement("span");probe.style.background="var(--sidebar)";probe.style.color="var(--muted)";document.body.append(probe);const result={header:getComputedStyle(header).backgroundColor,canvas:getComputedStyle(document.body).backgroundColor,sidebar:getComputedStyle(probe).backgroundColor,ink:getComputedStyle(document.body).color,muted:getComputedStyle(probe).color,theme:document.documentElement.dataset.theme==="light"?"light":"dark"};probe.remove();return result;},selector));
  const checkAdd=async(mobile)=>{const a=await page.evaluate(()=>{const btn=document.querySelector("#messenger-channel-add"),mark=document.querySelector("#messenger-home .brand-mark"),icon=btn.querySelector("svg"),b=btn.getBoundingClientRect(),m=mark.getBoundingClientRect(),i=icon.getBoundingClientRect(),circle=getComputedStyle(btn,"::before");return {mark:m.height,markCenter:m.top+m.height/2,buttonCenter:b.top+b.height/2,buttonWidth:b.width,buttonHeight:b.height,icon:i.width,iconX:i.left+i.width/2,iconY:i.top+i.height/2,buttonX:b.left+b.width/2,circleW:parseFloat(circle.width),circleH:parseFloat(circle.height),radius:circle.borderRadius};});near(a.circleW,a.mark*.77,"add circle matches visible logo art");near(a.circleH,a.circleW,"add circle diameter");near(a.buttonCenter,a.markCenter,"add/logo vertical alignment");near(a.iconX,a.buttonX,"plus centered horizontally");near(a.iconY,a.buttonCenter,"plus centered vertically");assert.ok(a.icon<a.circleW&&a.radius==="50%");assert.ok(a.buttonWidth>a.circleW&&a.buttonHeight>a.circleH);if(mobile)assert.ok(a.buttonWidth>=44&&a.buttonHeight>=44,"mobile hit target retained");};
  await checkPalette(".messenger-toolbar");await checkAdd(false);
  const messenger=async(mode,width)=>{
    await page.evaluate(()=>{const $=id=>document.getElementById(id);$("messenger-channel-panel").hidden=true;$("messenger-channel-panel").previousElementSibling.hidden=true;$("messenger-chat-host").querySelector(".messenger-thread-panel").hidden=true;$("messenger-channel-body").dataset.voice="false";$("messenger-channel-body").dataset.voiceChat="false";$("messenger-voice-chat-resize").hidden=true;});
    const normal=await page.evaluate(()=>{const toolbar=document.querySelector(".messenger-toolbar"),actions=toolbar.querySelector(".header-actions");return {gap:getComputedStyle(actions).gap,padding:getComputedStyle(toolbar).paddingInlineEnd,button:document.querySelector("#personal-settings-button").getBoundingClientRect().width};});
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
      const heading={info:".messenger-channel-panel-heading",thread:".messenger-thread-header",voice:".messenger-voice-chat-heading"}[mode],handle={info:".messenger-channel-workspace>.messenger-pane-resize-right",thread:".messenger-chat-host>.messenger-pane-resize-right",voice:"#messenger-voice-chat-resize"}[mode];const grip=document.querySelector(handle);grip.dataset.resizing="true";const line=getComputedStyle(grip,"::after");const lineColor=line.backgroundColor,lineWidth=parseFloat(line.width);delete grip.dataset.resizing;const inactive=getComputedStyle(grip,"::after").backgroundColor;const toolbar=document.querySelector(".messenger-toolbar"),actions=toolbar.querySelector(".header-actions");return {panel:rect, header:box(".messenger-toolbar"), actions:box(".messenger-toolbar .header-actions"), main:box(mode==="voice"?"#messenger-voice-host":".messenger-chat-main"), heading:box(heading),handle:box(handle),lineColor,lineWidth,inactive,viewport:document.documentElement.clientWidth,height:innerHeight,profile:box("#profile-toggle"),gap:getComputedStyle(actions).gap,padding:getComputedStyle(toolbar).paddingInlineEnd,button:box("#personal-settings-button").width,accent:(()=>{const probe=document.createElement("span");probe.style.color="var(--accent)";document.body.append(probe);const value=getComputedStyle(probe).color;probe.remove();return value;})(),headerColor:getComputedStyle(toolbar).backgroundColor,brandColor:getComputedStyle(document.querySelector(".messenger-brand")).backgroundColor,headingColor:getComputedStyle(document.querySelector(heading)).backgroundColor,canvas:getComputedStyle(document.body).backgroundColor,searchLabel:getComputedStyle(document.querySelector(".messenger-toolbar .header-search-label")).display};
    },mode);
    near(result.panel.top,0,mode+" top");near(result.panel.right,result.viewport,mode+" right");
    near(result.panel.bottom,result.height,mode+" bottom");near(result.panel.width,width,mode+" width");
    near(result.header.right,result.panel.left,mode+" toolbar ends at rail boundary");near(result.heading.top,0,mode+" heading top");near(result.heading.bottom,result.header.bottom,mode+" heading aligned with toolbar row");
    assert.ok(result.main.right<=result.panel.left,mode+" main content does not overlap");
    assert.ok(result.actions.right<=result.panel.left&&result.actions.left>=result.header.left,mode+" toolbar controls stay in main region");assert.equal(result.gap,normal.gap);assert.equal(result.padding,normal.padding);near(result.button,normal.button,mode+" normal button width");near((result.handle.left+result.handle.right)/2,result.panel.left,mode+" right divider exact boundary");near(result.handle.top,0,mode+" full divider top");near(result.handle.bottom,result.height,mode+" full divider bottom");near(result.lineWidth,2,mode+" active divider thickness");assert.equal(result.lineColor,result.accent);assert.equal(result.headerColor,result.brandColor);assert.equal(result.headerColor,result.headingColor);assert.notEqual(result.headerColor,result.canvas);assert.equal(result.inactive,"rgba(0, 0, 0, 0)");if(result.header.width>600)assert.notEqual(result.searchLabel,"none");
    const grip=page.locator({info:".messenger-channel-workspace>.messenger-pane-resize-right",thread:".messenger-chat-host>.messenger-pane-resize-right",voice:"#messenger-voice-chat-resize"}[mode]);
    await page.mouse.move(result.panel.left,result.header.bottom/2);assert.equal(await grip.evaluate(el=>getComputedStyle(el,"::after").backgroundColor),result.accent,mode+" hover at top edge");await page.mouse.move(10,result.height-10);
    await grip.focus();await page.keyboard.press("ArrowLeft");assert.equal(await grip.evaluate(el=>getComputedStyle(el,"::after").backgroundColor),result.accent,mode+" keyboard focus");await grip.evaluate(el=>el.blur());

  };
  await messenger("info",360);await messenger("info",220);await messenger("thread",500);await messenger("voice",400);
  await page.evaluate(()=>document.documentElement.dataset.theme="light");await messenger("info",360);await messenger("thread",500);await messenger("voice",400);await checkPalette(".messenger-toolbar");await checkAdd(false);await page.evaluate(()=>document.documentElement.removeAttribute("data-theme"));
  await page.setViewportSize({width:901,height:780});await messenger("info",220);await messenger("voice",280);
  await page.setViewportSize({width:781,height:780});await messenger("thread",220);
  await page.setViewportSize({width:390,height:780});
  await checkAdd(true);
  await page.evaluate(()=>{const $=id=>document.getElementById(id);$("messenger-channel-body").dataset.voice="false";$("messenger-channel-body").dataset.voiceChat="false";$("messenger-channel-panel").hidden=false;$("messenger-shell").dataset.mobileChannel="true";});
  const compact=await page.locator("#messenger-channel-panel").boundingBox();near(compact.x,0,"mobile info left");near(compact.y,0,"mobile info top");near(compact.width,390,"mobile info fullscreen");near(compact.height,780,"mobile info height");assert.equal(await page.locator(".messenger-channel-workspace>.messenger-pane-resize-right").isVisible(),false);
  await page.evaluate(()=>{
    const $=id=>document.getElementById(id);
    $("messenger-channel-panel").hidden=true;
    const chat=$("messenger-chat-host"),thread=chat.querySelector(".messenger-thread-panel");
    thread.hidden=false;chat.dataset.threadOpen="true";
  });
  assert.equal(await page.locator(".messenger-chat-main").isVisible(),false);
  assert.notEqual(await page.locator(".messenger-thread-panel").evaluate(el=>getComputedStyle(el).position),"fixed");assert.equal(await page.locator(".messenger-chat-host>.messenger-pane-resize-right").isVisible(),false);
  await page.evaluate(()=>{
    const $=id=>document.getElementById(id);
    $("messenger-channel-body").dataset.voice="true";$("messenger-channel-body").dataset.voiceChat="true";
    const chat=$("messenger-chat-host");chat.querySelector(".messenger-thread-panel").hidden=true;chat.dataset.threadOpen="false";
    $("messenger-voice-host").hidden=false;
  });
  assert.equal(await page.locator("#messenger-voice-host").isVisible(),false);
  assert.notEqual(await page.locator("#messenger-chat-host").evaluate(el=>getComputedStyle(el).position),"fixed");assert.equal(await page.locator(".messenger-voice-chat-heading").isVisible(),false);assert.equal(await page.locator("#messenger-voice-chat-resize").isVisible(),false);
  await page.setViewportSize({width:1440,height:900});
  await page.evaluate(()=>{document.getElementById("messenger-channel-body").dataset.voiceChat="false";document.getElementById("messenger-voice-chat-resize").hidden=true;});assert.equal(await page.locator("#messenger-voice-chat-resize").isVisible(),false);
  assert.equal(await page.locator(".messenger-toolbar").evaluate(el=>getComputedStyle(el).marginInlineEnd),"0px");
  await page.setContent(clean(await read("index.html")));
  await page.addStyleTag({content:appCSS});
  await page.evaluate(()=>{
    const $=id=>document.getElementById(id);
    $("boot-shell").hidden=true;$("account").hidden=false;$("account").dataset.activeView="tasks";$("tasks-view").hidden=false;$("task-area").hidden=false;$("task-area").dataset.cardOpen="";$("task-card").hidden=false;
  });
  const task=await page.evaluate(()=>{
    const box=s=>{const r=document.querySelector(s).getBoundingClientRect();return {left:r.left,right:r.right,top:r.top,bottom:r.bottom,width:r.width};};
    return {panel:box("#task-card"),list:box("#task-list-panel"),header:box(".app-header"),profile:box("#profile-toggle"),heading:box(".task-card-header"),actions:box(".app-header .header-actions"),viewport:document.documentElement.clientWidth,height:innerHeight};
  });
  near(task.panel.top,0,"task top");near(task.panel.right,task.viewport,"task right");near(task.panel.bottom,task.height,"task bottom");near(task.header.right,task.panel.left,"task toolbar ends at rail boundary");near(task.heading.top,0,"task heading top");near(task.heading.bottom,task.header.bottom,"task heading aligned with toolbar");assert.ok(task.list.right<=task.panel.left&&task.profile.right<=task.panel.left&&task.actions.right<=task.panel.left);

  for(const theme of ["dark","light"]){await page.evaluate(theme=>document.documentElement.dataset.theme=theme,theme);const colors=await page.evaluate(()=>{const get=s=>getComputedStyle(document.querySelector(s)).backgroundColor;const settings=document.createElement("header");settings.className="personal-settings-header";document.body.append(settings);const settingsColor=getComputedStyle(settings).backgroundColor;settings.remove();return {main:get(".app-header"),logo:get(".rail-brand"),panel:get(".task-card-header"),body:get("body"),settings:settingsColor};});assert.equal(colors.main,colors.logo);assert.equal(colors.main,colors.panel);assert.equal(colors.main,colors.settings);assert.notEqual(colors.main,colors.body);await checkPalette(".app-header");}
  const titleTop=await page.locator("#task-card").evaluate(el=>{
    const filler=document.createElement("div");filler.style.height="1800px";el.append(filler);el.scrollTop=500;
    return el.querySelector(".task-card-header").getBoundingClientRect().top;
  });
  near(titleTop,0,"task header remains reachable at top while panel scrolls");
  await page.setViewportSize({width:390,height:780});
  assert.equal(await page.locator("#task-list-panel").isVisible(),false);
  assert.notEqual(await page.locator("#task-card").evaluate(el=>getComputedStyle(el).position),"fixed");
  console.log("right panel geometry: desktop info (360/220), thread, voice, task; full-height divider hover/focus/active, normal toolbar, dark/light and mobile passed");
} finally { await browser.close(); }