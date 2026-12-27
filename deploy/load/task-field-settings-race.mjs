// Real field settings component; controlled catalog snapshots reproduce the
// overlap between a successful mutation and an older task-page refresh.
import assert from "node:assert/strict";
import {createRequire} from "node:module";
import {readFile} from "node:fs/promises";
import {fileURLToPath} from "node:url";
import {chromium} from "playwright-core";
if(process.env.GITHUB_ACTIONS!=="true"&&process.env.PHARA_LOCAL_SYNTHETIC!=="1")throw Error("Explicit isolated fixture required");
const requireWeb=createRequire(new URL("../../web/package.json",import.meta.url));
const {build}=requireWeb("esbuild");
const html=await readFile(new URL("../../web/src/index.html",import.meta.url),"utf8");
const markup=html.match(/<details id="task-field-settings" hidden>[\s\S]*?<\/details>/)?.[0];assert.ok(markup);
const fixture=await build({stdin:{contents:`
import {setupTaskFieldSettings} from "./task-fields.js";
const route="/api/spaces/1/task-fields", snapshots=[], requests=[], records=[];
const render=setupTaskFieldSettings(async (url,body,method)=>{
 const id=method==="POST"?records.length+1:Number(url.split("/").at(-1));
 const prior=records.find(item=>item.id===id);
 if(method==="PUT"&&(!prior||prior.version!==body.version))throw Error("task-field-settings-conflict");
 const saved={...body,id,version:(prior?.version??0)+1};
 if(prior)records.splice(records.indexOf(prior),1,saved);else records.push(saved);
 requests.push({url,method,body,saved});return structuredClone(saved);
},()=>snapshots.push(structuredClone(records)));
render(route,[]);document.querySelector("#task-field-settings").open=true;
window.fixture={snapshots,requests,apply:index=>render(route,structuredClone(snapshots[index])),
 current:()=>render(route,structuredClone(records)),
 external:()=>{const record=records.at(-1);record.name="Other administrator edit";record.version++;render(route,structuredClone(records));},
 revoke:()=>render(undefined,[]),switchSpace:()=>{render("/api/spaces/2/task-fields",[]);document.querySelector("#task-field-settings").open=true;}};
`,resolveDir:fileURLToPath(new URL("../../web/src/",import.meta.url)),sourcefile:"field-race-fixture.ts",loader:"ts"},bundle:true,format:"iife",write:false,platform:"browser"});
const origin="https://field-settings-fixture.test";
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
try {
 const context=await browser.newContext({serviceWorkers:"block"});
 await context.route("**/*",route=>{const url=new URL(route.request().url());if(url.origin!==origin)return route.abort();
  if(url.pathname==="/fixture.js")return route.fulfill({contentType:"text/javascript",body:fixture.outputFiles[0].text});
  if(url.pathname==="/")return route.fulfill({contentType:"text/html",body:`<!doctype html><meta charset="utf-8">${markup}<script src="/fixture.js"></script>`});
  return route.abort();});
 const page=await context.newPage();page.setDefaultTimeout(5000);const errors=[];page.on("pageerror",e=>errors.push(e.message));
 await page.goto(origin);await page.waitForFunction(()=>window.fixture);
 const form=page.locator("#task-field-form"),select=page.locator("#task-field-select"),name=form.locator('[name="name"]');
 async function save(expected,id){
  const count=await page.evaluate(()=>fixture.requests.length);
  await form.locator('button[type="submit"]').click();
  await page.waitForFunction(previous=>fixture.requests.length===previous+1,count);
  assert.equal(await select.inputValue(),String(id));
  assert.equal(await page.evaluate(()=>fixture.requests.at(-1).saved.name),expected);
 }
 async function create(type,title,id){await select.selectOption("");await form.locator('[name="type"]').selectOption(type);await name.fill(title);await form.locator('[name="position"]').fill(String(id));await save(title,id);}
 await create("employee","Employee field",1);
 // The first GET is still pending when the second POST commits.
 await create("checkbox","Checkbox field",2);
 await page.evaluate(()=>fixture.apply(0)); // delayed first list snapshot has no field 2
 assert.equal(await select.inputValue(),"2","older catalog must not clear a just-saved field");
 assert.equal(await name.inputValue(),"Checkbox field");
 await page.evaluate(()=>fixture.apply(1));assert.equal(await select.inputValue(),"2");
 await name.fill("Renamed checkbox");await save("Renamed checkbox",2);
 await page.evaluate(()=>fixture.apply(1)); // older version of the same field
 assert.equal(await name.inputValue(),"Renamed checkbox","older version must not roll back a successful edit");
 await page.evaluate(()=>fixture.apply(2));await page.evaluate(()=>fixture.external());
 assert.equal(await name.inputValue(),"Other administrator edit","a newer authoritative version must win");
 await create("text","Pending field",3);await page.evaluate(()=>fixture.revoke());
 assert.equal(await page.locator("#task-field-settings").isVisible(),false);
 await page.evaluate(()=>fixture.switchSpace());assert.equal(await select.locator("option").count(),1);assert.equal(await select.inputValue(),"");
 assert.deepEqual(errors,[]);console.log("PASS field settings: stale create/update catalogs cannot clear/rollback saved field; newer versions and permission/space changes win");
}finally{await browser.close();}
