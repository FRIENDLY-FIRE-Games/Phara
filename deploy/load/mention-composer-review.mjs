import assert from "node:assert/strict";
import {createServer} from "node:http";
import {fileURLToPath} from "node:url";
import {build} from "../../web/node_modules/esbuild/lib/main.js";
import {chromium} from "playwright-core";
const root=fileURLToPath(new URL("../../web/src/",import.meta.url));
const code=(await build({stdin:{contents:'export {setupMessageComposer} from "./messenger/composer.ts";export {channelMentionContext} from "./messenger/channel-mention-client.ts";',resolveDir:root},bundle:true,format:"esm",write:false})).outputFiles[0].text;
const server=createServer((req,res)=>{if(req.url==="/fixture.js"){res.setHeader("Content-Type","text/javascript");res.end(code);}else{res.setHeader("Content-Type","text/html");res.end('<!doctype html><main id="host"></main>');}});
await new Promise(r=>server.listen(0,"127.0.0.1",r));
let browser;
try{
 browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER||undefined,headless:true});
 const origin="http://127.0.0.1:"+server.address().port;
 for(const phase of ["all","here","off","direct","literal"]){
  const page=await browser.newPage();await page.goto(origin);
  await page.evaluate(async phase=>{
   const {setupMessageComposer,channelMentionContext}=await import("/fixture.js");
   const session={accountId:7,serverScope:"11111111-1111-1111-1111-111111111111",platformAdmin:false,capabilities:phase==="off"?[]:["channel-mention-send-v1","channel-mention-here-v1"]};
   const channel={id:"22222222-2222-2222-2222-222222222222",kind:phase==="direct"?"direct":"text",visibility:phase==="direct"?"direct":"private",name:"Channel",description:"",emoji:"",creatorId:7,version:1,canManage:false,member:true};
   window.sent=[];const composer=setupMessageComposer({host:document.querySelector("#host"),session,emojiAPI:async()=>({}),people:new Map(),mentionContext:()=>channelMentionContext(session,channel,1,true),onDraft:()=>{},onSend:body=>{window.sent.push(body);return true;}});
   composer.setEnabled(true);composer.focus();
  },phase);
  const editor=page.locator(".messenger-message-editor");await editor.pressSequentially(phase==="here"?"@here":"@all");
  const option=page.getByRole("option").filter({hasText:phase==="here"?"@here":"@all"});
  if(phase==="all"||phase==="here"){await option.waitFor({state:"visible"});await option.click();}
  else{await page.waitForTimeout(300);if(phase==="literal")await editor.press("Escape");else assert.equal(await option.count(),0);}
  await page.locator(".messenger-send").click();
  const got=await page.evaluate(()=>window.sent);assert.equal(got.length,1,phase);
  const actual=got[0].content[0].content[0];
  if(phase==="all"||phase==="here"){assert.equal(actual.type,"channelMention");assert.equal(actual.attrs.kind,phase);}
  else{assert.equal(actual.type,"text");assert.equal(actual.text,"@all");}
  await page.close();
 }
 console.log("PASS actual normal composer explicit @all/@here typed selection, off/direct/literal remain plain and no auto promotion");
}finally{await browser?.close();await new Promise(r=>server.close(r));}
