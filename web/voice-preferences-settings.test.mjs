import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const compiled=await build({entryPoints:[new URL("./src/voice-preferences-settings.ts",import.meta.url).pathname.replace(/^\/(?=[A-Za-z]:)/,"")],bundle:true,format:"esm",platform:"node",write:false});
const {setupVoicePreferencesSettings,voicePreferencesChanged}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const flush=()=>new Promise(resolve=>setImmediate(resolve));
test("voice settings use exact actor, preserve ignored IDs, avoid stale success and require verified response",async()=>{
 const oldFetch=globalThis.fetch,oldWindow=globalThis.window;globalThis.window=new EventTarget();let actor=7,changes=0,authLoss=0;window.addEventListener(voicePreferencesChanged,()=>changes++);
 const ids=["ring-enabled","ring-dnd","preferences-reset","preferences-reload","preferences-status","exclusion-count","exclusion-reset","exclusion-confirmation","exclusion-confirmation-text","exclusion-confirm","exclusion-cancel"],nodes=new Map(ids.map(id=>["#voice-"+id,Object.assign(new EventTarget(),{disabled:false,checked:false,textContent:""})]));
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

test("personal voice exclusion reset requires an explicit current actor/version confirmation and preserves both flags",async()=>{
 const oldFetch=globalThis.fetch,oldWindow=globalThis.window;globalThis.window=new EventTarget();let actor=7,changes=0,authLoss=0;window.addEventListener(voicePreferencesChanged,()=>changes++);
 const ids=["ring-enabled","ring-dnd","preferences-reset","preferences-reload","preferences-status","exclusion-count","exclusion-reset","exclusion-confirmation","exclusion-confirmation-text","exclusion-confirm","exclusion-cancel"],nodes=new Map(ids.map(id=>["#voice-"+id,Object.assign(new EventTarget(),{disabled:false,checked:false,textContent:"",hidden:true})]));
 const [ring,dnd,reset,reload,status,count,begin,confirmation,confirmationText,confirm,cancel]=nodes.values(),calls=[];
 globalThis.fetch=(path,opts)=>new Promise(resolve=>calls.push({path,opts,resolve}));
 const reply=(value,code=200,call=calls.at(-1))=>call.resolve(new Response(JSON.stringify(value),{status:code}));
 const panel=setupVoicePreferencesSettings({querySelector:id=>nodes.get(id)},()=>actor,()=>authLoss++);
 const initial={version:5,ringEnabled:false,doNotDisturb:true,ignoredAccountIds:[99,100]},click=node=>node.dispatchEvent(new Event("click"));
 try{
  panel.open();reply(initial);await flush();assert.equal(count.textContent,"Исключённых участников: 2");assert.equal(begin.disabled,false);assert.equal(ring.checked,false);assert.equal(dnd.checked,true);
  click(begin);assert.equal(confirmation.hidden,false);assert.match(confirmationText.textContent,/\(2\)/);assert.equal(calls.length,1);click(cancel);assert.equal(confirmation.hidden,true);assert.equal(calls.length,1);
  click(begin);panel.cancelExclusionReset();click(confirm);assert.equal(calls.length,1);assert.equal(confirmation.hidden,true);
  click(begin);actor=8;click(confirm);assert.equal(calls.length,1);assert.equal(begin.disabled,true);assert.equal(count.textContent,"Сведения об исключениях недоступны.");
  panel.clear();actor=7;panel.open();reply(initial);await flush();
  click(begin);click(confirm);assert.equal(confirmation.hidden,true);assert.equal(begin.disabled,true);assert.equal(count.textContent,"Исключённых участников: 2");assert.equal(changes,0);
  assert.equal(calls.at(-1).opts.method,"PUT");assert.equal(calls.at(-1).opts.headers["X-Phara-Account"],"7");assert.deepEqual(JSON.parse(calls.at(-1).opts.body),{...initial,ignoredAccountIds:[]});
  reply({error:"conflict"},409);await flush();assert.equal(begin.disabled,true);assert.equal(changes,0);assert.match(status.textContent,/изменились/);
  const latest={...initial,version:6,ignoredAccountIds:[99,100,101]};click(reload);reply(latest);await flush();assert.equal(count.textContent,"Исключённых участников: 3");
  click(begin);click(confirm);assert.deepEqual(JSON.parse(calls.at(-1).opts.body),{...latest,ignoredAccountIds:[]});reply({...latest,version:7,ignoredAccountIds:[]});await flush();
  assert.equal(changes,1);assert.equal(count.textContent,"Исключённых участников: 0");assert.equal(begin.disabled,true);assert.equal(ring.checked,false);assert.equal(dnd.checked,true);
  // A malformed success (flags changed) is not accepted or announced.
  click(reload);reply({...initial,version:8});await flush();click(begin);click(confirm);reply({...initial,version:9,ringEnabled:true,ignoredAccountIds:[]});await flush();assert.equal(changes,1);assert.equal(begin.disabled,true);assert.match(count.textContent,/недоступны/);
  // An actor switch aborts the old request; a late response cannot update the new context.
  click(reload);reply({...initial,version:10});await flush();click(begin);click(confirm);const old=calls.at(-1);panel.clear();actor=8;panel.open();assert.equal(old.opts.signal.aborted,true);reply({...initial,version:11,ignoredAccountIds:[]},200,old);await flush();assert.equal(changes,1);
  reply({version:0,ringEnabled:true,doNotDisturb:false,ignoredAccountIds:[]});await flush();assert.equal(count.textContent,"Исключённых участников: 0");assert.equal(changes,1);assert.equal(authLoss,0);
 }finally{panel.clear();globalThis.fetch=oldFetch;globalThis.window=oldWindow;}
});
