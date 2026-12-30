import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {chromium} from "playwright-core";

// Synthetic component only: no server, user profile, real auth or external requests.
const bundle=process.env.PHARA_WORKFLOW_COMPONENT_BUNDLE;
if(!bundle) throw Error("Synthetic isolated bundle required");
const css=await readFile(new URL("../../web/src/app.css",import.meta.url),"utf8");
const html=await readFile(new URL("../../web/src/index.html",import.meta.url),"utf8");
const source=await readFile(bundle,"utf8");
const browser=await chromium.launch({headless:true});
async function open(touch=false,allowed=true) {
  const context=await browser.newContext({viewport:{width:950,height:900},hasTouch:touch,isMobile:touch});
  await context.route("**/*",route=>route.abort());
  const page=await context.newPage();page.setDefaultTimeout(5000);
  await page.setContent('<!doctype html><meta name="viewport" content="width=device-width, initial-scale=1"><style>'+css+'</style><main></main>');
  await page.evaluate(html=>{const parsed=new DOMParser().parseFromString(html,"text/html");document.querySelector("main").append(parsed.querySelector("#task-workflow"));},html);
  await page.addScriptTag({content:source});
  await page.evaluate(allowed=>{
    const fixture={version:7,restricted:true,statuses:[{id:1,name:"Todo",start:true,completed:false},{id:2,name:"Doing",start:false,completed:false},{id:3,name:"Done",start:false,completed:true}],transitions:[{from:1,to:2},{from:2,to:3}],maxStatuses:20,usage:{}};
    window.fixture=fixture;window.writes=[];window.saved=0;window.reject=false;window.hold=false;
    window.workflow=WorkflowFixture.setupTaskWorkflow(async (path,body,method)=>{
      if(method!=="PUT")return structuredClone(fixture);
      window.writes.push(structuredClone(body));if(window.hold)await new Promise(resolve=>window.release=resolve);
      if(window.reject)throw Error("task-transition-rules-changed");
      assertPolicy(body.version===fixture.version);fixture.version++;
      fixture.statuses=body.statusOrder.map(item=>({...item,start:item.id===body.startStatusId,completed:body.completedStatusIds.includes(item.id)}));fixture.restricted=body.restricted;fixture.transitions=body.transitions;
      return structuredClone(fixture);
    },()=>window.saved++);
    function assertPolicy(ok){if(!ok)throw Error("mock policy CAS");}
    window.workflow.setRoute(allowed?"/synthetic/transitions":undefined);
    if(allowed)document.querySelector("#task-workflow").open=true;
  },allowed);
  if(allowed)await page.locator("#task-status-order > li").first().waitFor();return {context,page};
}
const row=(p,id)=>p.locator(`#task-status-order > li[data-id="${id}"]`);
const order=p=>p.locator("#task-status-order > li").evaluateAll(rows=>rows.map(r=>Number(r.dataset.id)));
const preview=p=>p.locator("[data-drag-preview].status-order-row");
const line=p=>p.locator('[data-drag-indicator="line"]:not([hidden])');
const rect=async l=>l.evaluate(el=>{const r=el.getBoundingClientRect();return {x:r.x,y:r.y,width:r.width,height:r.height};});
const center=async(p,id=1)=>{const b=await rect(row(p,id).locator(".status-order-number"));return {x:b.x+b.width/2,y:b.y+b.height/2};};
async function destination(p,id=2){const r=await rect(row(p,id));return {x:r.x+r.width/2,y:r.y+r.height-2};}
async function begin(p){const a=await center(p),b=await destination(p);await p.mouse.move(a.x,a.y);await p.mouse.down();await p.mouse.move(b.x,b.y,{steps:10});await preview(p).waitFor();await line(p).waitFor();}
async function settled(p){await preview(p).waitFor({state:"detached"});}
try {
  const {context,page:p}=await open();
  await p.waitForFunction(()=>!document.querySelector("#task-workflow-form button[type=submit]").disabled);
  const first=await rect(row(p,1)),second=await rect(row(p,2));
  await begin(p);assert.deepEqual(await rect(row(p,1)),first);assert.deepEqual(await rect(row(p,2)),second);assert.deepEqual(await order(p),[1,2,3]);assert.equal((await rect(line(p))).height,2);assert.equal(await row(p,1).getAttribute("data-drag-placeholder"),"");
  await p.keyboard.press("Escape");await p.mouse.up();await settled(p);assert.deepEqual(await order(p),[1,2,3]);assert.equal(await p.evaluate(()=>workflow.canLeave()),true);
  await begin(p);await p.mouse.move(5,5);await line(p).waitFor({state:"hidden"});await p.mouse.up();await settled(p);assert.deepEqual(await order(p),[1,2,3]);assert.equal(await p.evaluate(()=>writes.length),0);
  const input=row(p,1).locator("input");await input.fill("Todo edited");const i=await rect(input);await p.mouse.move(i.x+20,i.y+i.height/2);await p.mouse.down();await p.mouse.move(i.x+45,i.y+i.height/2);await p.mouse.up();assert.equal(await preview(p).count(),0);
  await p.locator('select[name="startStatus"]').selectOption("2");
  await begin(p);assert.equal(await preview(p).locator("input").inputValue(),"Todo edited");await p.mouse.up();await settled(p);assert.deepEqual(await order(p),[2,1,3]);assert.equal(await input.inputValue(),"Todo edited");assert.equal(await p.evaluate(()=>writes.length),0);assert.equal(await p.evaluate(()=>workflow.canLeave()),false);assert.equal(await p.evaluate(()=>fixture.version),7);
  await p.evaluate(()=>window.hold=true);await p.locator("#task-workflow-form button[type=submit]").click();await p.waitForFunction(()=>writes.length===1&&!!window.release);assert.equal(await p.evaluate(()=>saved),0);assert.equal(await p.evaluate(()=>fixture.version),7);assert.equal(await p.locator("#task-status-list").evaluate(el=>el.inert),true);
  const submitted=await p.evaluate(()=>writes[0]);assert.deepEqual(submitted,{version:7,restricted:true,transitions:[{from:1,to:2},{from:2,to:3}],startStatusId:2,completedStatusIds:[3],statusOrder:[{id:2,name:"Doing"},{id:1,name:"Todo edited"},{id:3,name:"Done"}]});
  await p.evaluate(()=>window.release());await p.waitForFunction(()=>saved===1&&workflow.canLeave());assert.equal(await p.evaluate(()=>fixture.version),8);assert.deepEqual(await order(p),[2,1,3]);
  await row(p,1).locator("button").first().click();assert.deepEqual(await order(p),[1,2,3]);assert.equal(await p.evaluate(()=>writes.length),1);
  await p.evaluate(()=>{window.hold=false;window.reject=true;});await p.locator("#task-workflow-form button[type=submit]").click();await p.waitForFunction(()=>writes.length===2&&workflow.canLeave());assert.deepEqual(await order(p),[2,1,3]);assert.equal(await p.evaluate(()=>saved),1);assert.equal(await p.evaluate(()=>writes[1].version),8);await context.close();
  const readonly=await open(false,false);assert.equal(await readonly.page.locator("#task-workflow").isVisible(),false);assert.equal(await readonly.page.evaluate(()=>writes.length),0);await readonly.context.close();
  const touch=await open(true,true),tp=touch.page,cdp=await touch.context.newCDPSession(tp),start=await center(tp);
  const touchEvent=(type,point)=>cdp.send("Input.dispatchTouchEvent",{type,touchPoints:point?[{x:point.x,y:point.y,id:1}]:[]});
  await touchEvent("touchStart",start);await touchEvent("touchMove",{x:start.x,y:start.y+24});await touchEvent("touchEnd");assert.equal(await preview(tp).count(),0);assert.deepEqual(await order(tp),[1,2,3]);
  const held=await center(tp),end=await destination(tp);await touchEvent("touchStart",held);await preview(tp).waitFor();await touchEvent("touchMove",end);await line(tp).waitFor();await touchEvent("touchEnd");await settled(tp);assert.deepEqual(await order(tp),[2,1,3]);assert.equal(await tp.evaluate(()=>writes.length),0);await touch.context.close();
  console.log("PASS workflow draft component: stable line/placeholder, Esc/outside, input edit, no drop writes, explicit whole-policy versioned Save/ACK/conflict, up/down, denied scope, swipe/hold");
} finally {await browser.close();}
