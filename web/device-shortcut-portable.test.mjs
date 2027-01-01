import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
async function load(path){const b=await build({entryPoints:[path],bundle:true,format:"esm",platform:"node",write:false});return import("data:text/javascript;base64,"+Buffer.from(b.outputFiles[0].text).toString("base64"));}
const {exportPortableShortcuts,parsePortableShortcuts,portableShortcutMax}=await load("src/device-shortcut-portable.ts");
const {bindDeviceShortcuts,currentDeviceShortcuts,applyDeviceShortcuts,exportCurrentDeviceShortcuts}=await load("src/device-shortcuts.ts");
const defaults={"shortcuts.workspace.search":"Mod+F","shortcuts.messenger.search":"Mod+F","shortcuts.document.link":"Mod+K","shortcuts.document.child-page":"Mod+Alt+N"};
const custom={...defaults,"shortcuts.workspace.search":"Mod+Alt+M"};
test("strict typed portable hotkeys only; duplicate, unknown, noncanonical and conflicts rejected",()=>{
 const raw=exportPortableShortcuts(custom);assert.deepEqual(JSON.parse(raw),{schemaVersion:1,values:custom});assert.deepEqual(parsePortableShortcuts(raw),{values:custom});
 for(const invalid of ["", " ".repeat(portableShortcutMax+1),raw.replace('"schemaVersion": 1','"schemaVersion": 1, "schemaVersion": 1'),raw.replace('"shortcuts.workspace.search": "Mod+Alt+M"','"shortcuts.workspace.search": "Mod+K", "shortcuts.workspace.search": "Mod+Alt+M"'),raw.replace('"schemaVersion": 1','"schemaVersion": 1, "accountId": 7'),raw.replace('"shortcuts.workspace.search"','"profile.display-name"'),raw.replace('Mod+Alt+M','token=invalid'),raw.replace('"schemaVersion": 1','"schemaVersion": 1.0')])assert.deepEqual(parsePortableShortcuts(invalid),{error:"invalid"});
 const old={...custom,"shortcuts.workspace.search":"Mod+K"};assert.deepEqual(parsePortableShortcuts(JSON.stringify({schemaVersion:1,values:old})),{values:{...custom,"shortcuts.workspace.search":"Mod+F"}});
 const conflict={...defaults,"shortcuts.document.child-page":"Mod+K"};assert.deepEqual(parsePortableShortcuts(JSON.stringify({schemaVersion:1,values:conflict})),{error:"conflict"});assert.equal(exportPortableShortcuts({...defaults,token:"not-portable"}),undefined);
});
test("atomic existing storage write, reject stale preview, wrong account cleanup and no credential fields",()=>{
 const values=new Map();globalThis.localStorage={getItem:k=>values.get(k)??null,setItem:(k,v)=>values.set(k,v),removeItem:k=>values.delete(k)};bindDeviceShortcuts(7);assert.deepEqual(currentDeviceShortcuts(),defaults);assert.equal(applyDeviceShortcuts(custom,defaults),undefined);assert.deepEqual(currentDeviceShortcuts(),custom);assert.deepEqual(JSON.parse(exportCurrentDeviceShortcuts()),{schemaVersion:1,values:custom});
 assert.equal(applyDeviceShortcuts(defaults,defaults),"stale");assert.deepEqual(currentDeviceShortcuts(),custom);assert.equal(values.size,1);
 bindDeviceShortcuts(8);assert.deepEqual(currentDeviceShortcuts(),defaults);bindDeviceShortcuts();assert.equal(applyDeviceShortcuts(custom,defaults),"unverified");assert.equal(exportCurrentDeviceShortcuts(),undefined);assert.equal(values.size,1);delete globalThis.localStorage;
});
