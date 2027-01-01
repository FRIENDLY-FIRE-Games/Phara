import assert from "node:assert/strict";
import {test} from "node:test";
import {build} from "esbuild";
async function module(entry){const result=await build({entryPoints:[entry],bundle:true,format:"esm",platform:"node",write:false});return import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));}
const model=await module("src/device-shortcut-model.ts");
const workspace="shortcuts.workspace.search",messenger="shortcuts.messenger.search",link="shortcuts.document.link",child="shortcuts.document.child-page";
test("typed local choices reject unknown keys, reserved shortcuts and same-editor conflicts",()=>{
 const defaults=model.defaultShortcuts();assert.equal(defaults[workspace],"Mod+F");assert.equal(defaults[messenger],"Mod+F");assert.equal(defaults[link],"Mod+K");assert.equal(defaults[child],"Mod+Alt+N");
 assert.equal(model.validateShortcuts(defaults),undefined,"same chord allowed in separate contexts");
 assert.equal(model.validateShortcuts({...defaults,[child]:"Mod+K"}),"conflict");
 for(const bad of ["Mod+W","Mod+R","Mod+Alt+C","Mod+Shift+8","Mod+B","Alt+F4","javascript:evil"])assert.equal(model.validateShortcuts({...defaults,[link]:bad}),"invalid");
 assert.equal(model.validateShortcuts({...defaults,unknown:"Mod+K"}),"invalid");
 assert.deepEqual(model.parseStoredShortcuts(JSON.stringify({version:1,values:{...defaults,[child]:"Mod+K"}})),defaults);
 assert.deepEqual(model.parseStoredShortcuts("bad JSON"),defaults);assert.deepEqual(model.parseStoredShortcuts("x".repeat(2049)),defaults);
 assert.notEqual(model.shortcutStorageKey(7),model.shortcutStorageKey(8));assert.equal(model.shortcutStorageKey("7"),undefined);
});
test("old stored search default migrates without discarding custom bindings",()=>{
 const defaults=model.defaultShortcuts(),custom={...defaults,[link]:"Mod+Alt+M",[messenger]:"Mod+Alt+H"};assert.deepEqual(model.parseStoredShortcuts(JSON.stringify({version:1,values:{...custom,[workspace]:"Mod+K"}})),custom);assert.equal(model.validateShortcuts({...defaults,[workspace]:"Mod+K"}),"invalid");
});
test("match exact modifiers, keyboard layouts, and never capture repeat/composition/AltGr",()=>{
 const event={key:"k",code:"KeyK",ctrlKey:true,metaKey:false,altKey:false,shiftKey:false};
 assert.equal(model.matchesShortcut("Mod+K",event),true);
 assert.equal(model.matchesShortcut("Mod+K",{...event,ctrlKey:false,metaKey:true}),true);
 assert.equal(model.matchesShortcut("Mod+K",{...event,key:"л"}),true);
 assert.equal(model.matchesShortcut("Mod+K",{...event,key:"Dead"}),false);
 for(const change of [{shiftKey:true},{altKey:true},{repeat:true},{isComposing:true},{metaKey:true},{getModifierState:()=>true}])assert.equal(model.matchesShortcut("Mod+K",{...event,...change}),false);
 assert.equal(model.matchesShortcut("Mod+Alt+M",{...event,key:"m",code:"KeyM",altKey:true}),true);
 assert.equal(model.matchesShortcut("Mod+Alt+M",{...event,key:"m",code:"KeyM",altKey:true,getModifierState:()=>true}),false);
});
test("device storage never crosses account, validates current complete state, handles stale/damaged storage and resets",async()=>{
 const storage=new Map();let blocked=false,readsBlocked=false;
 globalThis.localStorage={getItem:k=>{if(readsBlocked)throw Error("denied");return storage.get(k)??null;},setItem:(k,v)=>{if(blocked)throw Error("denied");storage.set(k,v);},removeItem:k=>{if(blocked)throw Error("denied");storage.delete(k);}};
 globalThis.window=new EventTarget();
 const runtime=await module("src/device-shortcuts.ts");
 const changed=[];const off=runtime.observeDeviceShortcuts(()=>changed.push(runtime.currentDeviceShortcuts()));
 assert.equal(runtime.saveDeviceShortcut(link,"Mod+Alt+M"),"unverified");
 runtime.bindDeviceShortcuts(7);assert.equal(runtime.saveDeviceShortcut(link,"Mod+Alt+M"),undefined);
 assert.equal(runtime.saveDeviceShortcut(child,"Mod+Alt+M"),"conflict");assert.equal(runtime.currentDeviceShortcuts()[child],"Mod+Alt+N");
 // A default occupied by another registered action must not silently swap it.
 assert.equal(runtime.saveDeviceShortcut(child,"Mod+K"),undefined);const occupied=storage.get(model.shortcutStorageKey(7));assert.equal(runtime.resetDeviceShortcut(link),"conflict");assert.equal(storage.get(model.shortcutStorageKey(7)),occupied);assert.equal(runtime.resetDeviceShortcut(child),undefined);assert.equal(runtime.currentDeviceShortcuts()[link],"Mod+Alt+M");assert.equal(runtime.currentDeviceShortcuts()[child],"Mod+Alt+N");

 assert.deepEqual(Object.keys(JSON.parse(storage.get(model.shortcutStorageKey(7))).values).sort(),Object.keys(model.defaultShortcuts()).sort());
 runtime.bindDeviceShortcuts(8);assert.deepEqual(runtime.currentDeviceShortcuts(),model.defaultShortcuts());
 const event=new Event("storage");Object.defineProperty(event,"key",{value:model.shortcutStorageKey(7)});window.dispatchEvent(event);assert.equal(runtime.currentDeviceShortcuts()[link],"Mod+K");
 runtime.bindDeviceShortcuts(7);assert.equal(runtime.currentDeviceShortcuts()[link],"Mod+Alt+M");
 const external={...runtime.currentDeviceShortcuts(),[workspace]:"Mod+Alt+H"};storage.set(model.shortcutStorageKey(7),JSON.stringify({version:1,values:external}));window.dispatchEvent(event);assert.equal(runtime.currentDeviceShortcuts()[workspace],"Mod+Alt+H");
 readsBlocked=true;assert.equal(runtime.saveDeviceShortcut(link,"Mod+Shift+F"),"storage");readsBlocked=false;
 // Preserve latest peer values and leave the other actor alone.
 const peerValues={...runtime.currentDeviceShortcuts(),[messenger]:"Mod+Alt+H"};storage.set(model.shortcutStorageKey(7),JSON.stringify({version:1,values:peerValues}));assert.equal(runtime.resetDeviceShortcut(link),undefined);assert.equal(runtime.currentDeviceShortcuts()[link],"Mod+K");assert.equal(runtime.currentDeviceShortcuts()[workspace],"Mod+Alt+H");assert.equal(runtime.currentDeviceShortcuts()[messenger],"Mod+Alt+H");assert.equal(storage.has(model.shortcutStorageKey(8)),false);assert.equal(runtime.saveDeviceShortcut(link,"Mod+Alt+M"),undefined);

 blocked=true;assert.equal(runtime.resetDeviceShortcuts(),"storage");assert.equal(runtime.currentDeviceShortcuts()[link],"Mod+Alt+M");blocked=false;
 assert.equal(runtime.resetDeviceShortcuts(),undefined);assert.deepEqual(runtime.currentDeviceShortcuts(),model.defaultShortcuts());assert.equal(storage.has(model.shortcutStorageKey(7)),false);
 runtime.bindDeviceShortcuts();assert.equal(runtime.deviceShortcutsBound(),false);assert.equal(runtime.saveDeviceShortcut(workspace,"Mod+Alt+H"),"unverified");assert.ok(changed.length>5);off();delete globalThis.window;delete globalThis.localStorage;
});
