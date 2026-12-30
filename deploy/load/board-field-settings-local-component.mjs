import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {chromium} from "playwright-core";
const bundle=process.env.PHARA_BOARD_FIELD_COMPONENT_BUNDLE;
if(!bundle)throw Error("Synthetic isolated bundle required");
const html=await readFile(new URL("../../web/src/index.html",import.meta.url),"utf8"),source=await readFile(bundle,"utf8");
const browser=await chromium.launch({headless:true});
try {
 const context=await browser.newContext();await context.route("**/*",route=>route.abort());const page=await context.newPage();
 await page.setContent("<!doctype html><main></main>");
 await page.evaluate(html=>{const parsed=new DOMParser().parseFromString(html,"text/html");document.querySelector("main").append(parsed.querySelector("#task-board-field-settings"));},html);
 await page.addScriptTag({content:source});
 await page.evaluate(()=>{window.calls=[];window.fields=[{id:11,name:"Synthetic estimate",kind:"task",type:"number",hidden:false,archived:false}];window.settings={fields:["number"],version:5};window.board=BoardFieldFixture.setupBoardFieldSettings((fields,version)=>calls.push({fields,version}));board.configure(true,fields,settings,false);document.querySelector("#task-board-field-settings").open=true;});
 const panel=page.locator("#task-board-field-settings"),check=panel.locator('input[value="field:11"]'),save=panel.locator('button[type="submit"]');
 await check.check();await page.evaluate(()=>{window.original=document.querySelector('[value="field:11"]');board.configure(true,fields,settings,true);});
 assert.ok(await check.isDisabled());assert.ok(await save.isDisabled());assert.ok(await check.isChecked());assert.equal(await page.evaluate(()=>calls.length),0);
 // Same scope renders while a workflow/task mutation is still busy. Finally
 // must unfreeze the same dynamically generated controls, preserving draft.
 await page.evaluate(()=>{board.configure(true,fields,settings,true);board.configure(true,fields,settings,false);});
 assert.ok(await check.isEnabled());assert.ok(await save.isEnabled());assert.ok(await check.isChecked());assert.equal(await page.evaluate(()=>document.querySelector('[value="field:11"]')===original),true);
 await save.click();assert.deepEqual(await page.evaluate(()=>calls),[{fields:["number","field:11"],version:5}]);
 await page.evaluate(()=>{window.settings={fields:["number","field:11"],version:6};board.configure(true,fields,settings,true);board.configure(true,fields,settings,false);});
 assert.ok(await check.isEnabled());assert.ok(await check.isChecked());await save.click();assert.equal(await page.evaluate(()=>calls[1].version),6);
 await page.evaluate(()=>board.configure(false,fields,settings,false));assert.equal(await panel.isVisible(),false);
 await context.close();console.log("PASS board-field controls busy/render/finally lifecycle: same draft preserved, new version usable, denied scope hidden");
} finally {await browser.close();}
