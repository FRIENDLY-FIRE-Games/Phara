import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const compiled=await build({entryPoints:[new URL("./src/voice-preferences-settings.ts",import.meta.url).pathname.replace(/^\/(?=[A-Za-z]:)/,"")],bundle:true,format:"esm",platform:"node",write:false});
const {setupVoicePreferencesSettings,voicePreferencesChanged}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const flush=()=>new Promise(resolve=>setImmediate(resolve));
test("voice settings use exact actor, preserve ignored IDs, avoid stale success and require verified response",async()=>{
 const oldFetch=globalThis.fetch,oldWindow=globalThis.window;globalThis.window=new EventTarget();let actor=7,changes=0,authLoss=0;window.addEventListener(voicePreferencesChanged,()=>changes++);
 const ids=["ring-enabled","ring-dnd","preferences-reset","preferences-reload","preferences-status"],nodes=new Map(ids.map(id=>["#voice-"+id,Object.assign(new EventTarget(),{disabled:false,checked:false,textContent:""})]));
 const [ring,dnd,reset,reload,status]=nodes.values(),calls=[];let resolveRequest;
 globalThis.fetch=(path,opts)=>new Promise(resolve=>{calls.push({path,opts});resolveRequest=resolve;});
 const reply=(value,code=200)=>resolveRequest(new Response(JSON.stringify(value),{status:code}));
 const panel=setupVoicePreferencesSettings({querySelector:id=>nodes.get(id)},()=>actor,()=>authLoss++);
 try{
  const defaults={version:0,ringEnabled:true,doNotDisturb:false,ignoredAccountIds:[99]};panel.open();assert.equal(calls[0].path,"/api/messenger/v1/voice/preferences");assert.equal(calls[0].opts.headers["X-Phara-Account"],"7");assert.equal(calls[0].opts.credentials,"same-origin");assert.equal(calls[0].opts.redirect,"error");assert.equal(ring.disabled,true);reply(defaults);await flush();assert.equal(ring.checked,true);assert.equal(ring.disabled,false);
  dnd.checked=true;dnd.dispatchEvent(new Event("change"));assert.equal(dnd.checked,true);assert.equal(dnd.disabled,true);assert.deepEqual(JSON.parse(calls.at(-1).opts.body),{...defaults,doNotDisturb:true});panel.open();assert.equal(calls.length,2);reply({...defaults,version:1,doNotDisturb:true});await flush();assert.equal(changes,1);assert.equal(dnd.checked,true);
  reset.dispatchEvent(new Event("click"));assert.deepEqual(JSON.parse(calls.at(-1).opts.body),{...defaults,version:1});reply({error:"conflict"},409);await flush();assert.equal(ring.disabled,true);assert.equal(changes,1);assert.match(status.textContent,/изменились/);
  reload.dispatchEvent(new Event("click"));const pending=calls.at(-1).opts.signal;panel.clear();actor=8;panel.open();assert.equal(pending.aborted,true);assert.equal(calls.at(-1).opts.headers["X-Phara-Account"],"8");reply({error:"auth"},401);await flush();assert.equal(authLoss,1);assert.equal(ring.disabled,true);
  reload.dispatchEvent(new Event("click"));reply({...defaults,ignoredAccountIds:[8]});await flush();assert.equal(ring.disabled,true);assert.equal(changes,1);
 } finally {panel.clear();globalThis.fetch=oldFetch;globalThis.window=oldWindow;}
});
