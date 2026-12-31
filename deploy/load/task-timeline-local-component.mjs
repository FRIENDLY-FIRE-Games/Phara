import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {chromium} from "playwright-core";

// Synthetic component only: no server, user profile, real auth or external requests.
const bundle=process.env.PHARA_TIMELINE_COMPONENT_BUNDLE;
if(!bundle) throw Error("Synthetic isolated bundle required");
const css=await readFile(new URL("../../web/src/app.css",import.meta.url),"utf8");
const source=await readFile(bundle,"utf8");
const browser=await chromium.launch({headless:true});
async function open(touch=false,writable=true) {
  const context=await browser.newContext({viewport:{width:1250,height:800},hasTouch:touch,isMobile:touch});
  await context.route("**/*",route=>route.abort());
  const page=await context.newPage();page.setDefaultTimeout(5000);
  await page.setContent('<!doctype html><meta name="viewport" content="width=device-width, initial-scale=1"><style>'+css+'</style><div id="task-timeline"></div>');
  await page.addScriptTag({content:source});
  await page.evaluate(writable=>{
    const task=(id,start,end)=>({id,number:"S-"+id,title:"Synthetic task "+id,kind:"task",parentId:null,version:1,status:"Open",completed:false,archived:false,start,end,context:false});
    const fixture={tasks:[task(1,"2027-01-03","2027-01-05"),task(2,"2027-01-04","2027-01-06")],edges:[],next:null,today:"2027-01-03",writable};
    window.attempts=[];window.opens=[];window.accept=true;window.hold=false;
    window.timeline=TimelineFixture.setupTaskTimeline(async()=>structuredClone(fixture),id=>window.opens.push(id),async action=>{
      window.attempts.push({kind:action.kind,version:action.task.version,start:action.start,end:action.end,wholeMove:action.sharedWholeMove});
      if(window.hold)await new Promise(resolve=>window.release=resolve);
      if(!window.accept)return false;
      const target=fixture.tasks.find(t=>t.id===action.task.id);target.start=action.start;target.end=action.end;target.version++;return true;
    });
    window.timeline.render({route:"/synthetic",search:"",revision:"1"});
  },writable);
  await page.locator('.timeline-bar[data-task-id="1"]').waitFor();return {context,page};
}
const bar=(p,id)=>p.locator(`.timeline-bar[data-task-id="${id}"]:not([data-drag-preview])`);
const preview=p=>p.locator("[data-drag-preview].timeline-bar");
const target=p=>p.locator('[data-drag-indicator="container"]:not([hidden])');
const rect=async l=>l.evaluate(el=>{const r=el.getBoundingClientRect();return {x:r.x,y:r.y,width:r.width,height:r.height};});
const center=async p=>{const b=await rect(bar(p,1).locator(".timeline-bar-label"));return {x:b.x+b.width/2,y:b.y+b.height/2};};
async function mouseBegin(p){const a=await center(p);await p.mouse.move(a.x,a.y);await p.mouse.down();await p.mouse.move(a.x+32,a.y,{steps:6});await preview(p).waitFor();return a;}
async function settled(p){await p.waitForFunction(()=>!document.querySelector("[data-drag-preview],[data-drag-committing]"));}
try {
  const {context,page:p}=await open();
  const first=await rect(bar(p,1)),second=await rect(bar(p,2));
  await mouseBegin(p);await target(p).waitFor();
  assert.deepEqual(await rect(bar(p,1)),first);assert.deepEqual(await rect(bar(p,2)),second);
  assert.equal((await rect(preview(p))).x,first.x+32);assert.equal(await bar(p,1).getAttribute("data-drag-placeholder"),"");
  await p.keyboard.press("Escape");await p.mouse.up();await settled(p);assert.equal(await p.evaluate(()=>attempts.length),0);
  await mouseBegin(p);await p.mouse.move(second.x+second.width/2,second.y+second.height/2,{steps:8});await target(p).waitFor({state:"hidden"});await p.mouse.up();await settled(p);assert.equal(await p.evaluate(()=>attempts.length),0);
  await p.evaluate(()=>{window.accept=false;});await mouseBegin(p);await p.mouse.up();await settled(p);assert.equal(await bar(p,1).getAttribute("data-start"),"2027-01-03");assert.equal(await p.evaluate(()=>attempts.length),1);
  await p.evaluate(()=>{window.accept=true;window.hold=true;});await mouseBegin(p);await p.mouse.up();await p.waitForFunction(()=>attempts.length===2&&!!window.release);assert.equal(await bar(p,1).getAttribute("data-start"),"2027-01-03");assert.equal(await preview(p).count(),0);assert.equal(await bar(p,1).evaluate(el=>el.inert&&el.hasAttribute("data-drag-pending")),true);assert.equal((await rect(bar(p,1))).x,first.x+32);assert.equal((await rect(bar(p,1))).width,first.width);await p.evaluate(()=>window.release());await settled(p);await p.waitForFunction(()=>document.querySelector('.timeline-bar[data-task-id="1"]')?.dataset.start==="2027-01-04");
  assert.equal(await bar(p,1).getAttribute("data-start"),"2027-01-04");assert.equal(await bar(p,1).getAttribute("data-end"),"2027-01-06");assert.deepEqual(await p.evaluate(()=>attempts.at(-1)),{kind:"range",version:1,start:"2027-01-04",end:"2027-01-06",wholeMove:true});
  await bar(p,1).locator(".timeline-bar-label").click();assert.equal(await p.evaluate(()=>opens.length),1);await context.close();
  const readonly=await open(false,false);const ro=await center(readonly.page);await readonly.page.mouse.move(ro.x,ro.y);await readonly.page.mouse.down();await readonly.page.mouse.move(ro.x+32,ro.y);await readonly.page.mouse.up();assert.equal(await preview(readonly.page).count(),0);assert.equal(await readonly.page.evaluate(()=>attempts.length),0);await readonly.context.close();
  const touch=await open(true,true),tp=touch.page,cdp=await touch.context.newCDPSession(tp),start=await center(tp);
  const touchEvent=(type,point)=>cdp.send("Input.dispatchTouchEvent",{type,touchPoints:point?[{x:point.x,y:point.y,id:1}]:[]});
  await touchEvent("touchStart",start);await touchEvent("touchMove",{x:start.x+24,y:start.y});await touchEvent("touchEnd");assert.equal(await preview(tp).count(),0);assert.equal(await tp.evaluate(()=>attempts.length),0);
  const held=await center(tp);await touchEvent("touchStart",held);await preview(tp).waitFor();await touchEvent("touchMove",{x:held.x+32,y:held.y});await target(tp).waitFor();await touchEvent("touchEnd");await settled(tp);await tp.waitForFunction(()=>document.querySelector('.timeline-bar[data-task-id="1"]')?.dataset.start==="2027-01-04");assert.equal(await tp.evaluate(()=>attempts.length),1);assert.equal(await bar(tp,1).getAttribute("data-start"),"2027-01-04");await touch.context.close();
  console.log("PASS synthetic timeline component: mouse preview/placeholder/invalid/Esc/rejected/ACK/click, reader denied, touch swipe/hold");
} finally {await browser.close();}
