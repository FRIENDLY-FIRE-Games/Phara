import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const result=await build({entryPoints:["src/appearance-portable.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {appearanceFields,exportPortableAppearance,parsePortableAppearance,readStoredAppearance,applyAppearanceField,resetStoredAppearance}=await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));
const options=await build({entryPoints:["src/appearance-options.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {appearanceOptions}=await import("data:text/javascript;base64,"+Buffer.from(options.outputFiles[0].text).toString("base64"));
const origin="https://fixture.invalid",actor=7;
const eachOption=make=>Object.fromEntries(Object.entries(appearanceOptions).map(([name,option])=>[name,make(option)]));
const legacyDefaults={theme:"dark",reducedMotion:false,contentTextSize:"normal",accentColor:"orange",listDensity:"comfortable"};
const legacyDesired={theme:"system",reducedMotion:true,contentTextSize:"extra-large",accentColor:"teal",listDensity:"compact"};
const defaults={...legacyDefaults,...eachOption(option=>option.fallback)};
const desired={...legacyDesired,...eachOption(option=>Object.keys(option.values).find(value=>value!==option.fallback))};
const key=(field,account=actor,server=origin)=>`phara:${({theme:"appearance:v2",reducedMotion:"appearance-motion:v1",contentTextSize:"appearance-content-size:v1",accentColor:"appearance-accent:v1",listDensity:"appearance-density:v1"})[field]??`appearance-${appearanceOptions[field].slug}:v1`}:${server}:${account}`;
function storage(){const values=new Map(),reads=[],writes=[];return{values,reads,writes,getItem(k){reads.push(k);return values.get(k)??null;},setItem(k,v){writes.push([k,v]);values.set(k,v);},removeItem(k){writes.push([k,null]);values.delete(k);}};}
test("strict anonymous canonical appearance JSON only, reject duplicates/unknowns/type/version",()=>{
 const text=exportPortableAppearance(desired);assert.deepEqual(JSON.parse(text),{schemaVersion:1,values:desired});assert.deepEqual(parsePortableAppearance(text),desired);assert.deepEqual(Object.keys(JSON.parse(text).values),appearanceFields);
 const invalid=[JSON.stringify({schemaVersion:1,values:{...desired,accountId:7}}),JSON.stringify({schemaVersion:1,values:desired,origin}),JSON.stringify({schemaVersion:2,values:desired}),JSON.stringify({schemaVersion:1,values:{...desired,reducedMotion:"true"}}),JSON.stringify({schemaVersion:1,values:{...desired,accentColor:"#fff"}}),JSON.stringify({schemaVersion:1,values:{...desired,contentTextSize:"200%"}}),text.replace('"schemaVersion": 1','"schemaVersion": 1, "schemaVersion": 1'),text.replace('"theme": "system"','"theme": "light", "theme": "system"'),text.replace('"theme": "system"','"\\u0074heme": "system"'),text.replace('"schemaVersion": 1','"schemaVersion": 1.0')," ".repeat(1025)];
 for(const raw of invalid)assert.equal(parsePortableAppearance(raw),undefined,raw);
 assert.equal(exportPortableAppearance({...desired,token:"secret"}),undefined);
});
test("exports made before the additional options still import exactly their five values",()=>{
 assert.deepEqual(parsePortableAppearance(JSON.stringify({schemaVersion:1,values:legacyDesired})),legacyDesired);
 const {corners,...partial}=desired;assert.equal(parsePortableAppearance(JSON.stringify({schemaVersion:1,values:partial})),undefined);
 assert.equal(parsePortableAppearance(JSON.stringify({schemaVersion:1,values:{...legacyDesired,corners}})),undefined);
 assert.equal(parsePortableAppearance(JSON.stringify({schemaVersion:1,values:{...desired,corners:"huge"}})),undefined);
});
test("read only the exact known keys; reject damaged, unreadable and unbound storage; no effective OS state or foreign actor",()=>{
 const store=storage();store.values.set(key("theme",8),"light");store.values.set(key("accentColor",actor,origin+":8443"),"violet");store.values.set("phara:appearance:legacy@example.invalid","light");
 const before=readStoredAppearance(store,origin,actor);assert.deepEqual(before.values,defaults);assert.deepEqual(store.reads,appearanceFields.map(field=>key(field)));assert.equal(store.writes.length,0);
 for(const id of [undefined,0,-1,1.5,"7"])assert.equal(readStoredAppearance(store,origin,id),undefined);assert.equal(readStoredAppearance(store,origin+"/",actor),undefined);
 store.values.set(key("theme"),"system");assert.equal(readStoredAppearance(store,origin,actor).values.theme,"system");store.values.set(key("reducedMotion"),"invalid");assert.equal(readStoredAppearance(store,origin,actor),undefined);assert.equal(readStoredAppearance({getItem(){throw Error("denied");}},origin,actor),undefined);
});
test("each explicit row writes exactly one key; stale and storage failure never write other fields; reset is one-key remove",()=>{
 const store=storage(),before=readStoredAppearance(store,origin,actor);
 for(const field of appearanceFields){const n=store.writes.length;assert.equal(applyAppearanceField(store,origin,actor,field,desired[field],before.raw[field]),undefined);assert.equal(store.writes.length,n+1);assert.equal(store.writes.at(-1)[0],key(field));}
 assert.deepEqual(readStoredAppearance(store,origin,actor).values,desired);
 assert.equal(applyAppearanceField(store,origin,actor,"accentColor","blue",null),"stale");assert.equal(applyAppearanceField(store,origin,actor,"theme","light","system"),undefined);
 const writes=store.writes.length;assert.equal(applyAppearanceField(store,origin,0,"theme","dark","light"),"unverified");assert.equal(applyAppearanceField(store,origin,actor,"unknown","dark",null),"invalid");assert.equal(applyAppearanceField(store,origin,actor,"accentColor","url(secret)","teal"),"invalid");assert.equal(store.writes.length,writes);
 const refusing={...store,setItem(){throw Error("quota");},removeItem(){throw Error("denied");}};assert.equal(applyAppearanceField(refusing,origin,actor,"theme","dark","light"),"storage");assert.equal(applyAppearanceField(refusing,origin,actor,"listDensity","comfortable","compact"),"storage");assert.equal(applyAppearanceField(refusing,origin,actor,"accentColor","violet","teal"),"storage");assert.equal(store.writes.length,writes);assert.equal(readStoredAppearance(store,origin,actor).values.theme,"light");
 const current=readStoredAppearance(store,origin,actor);for(const field of appearanceFields){assert.equal(applyAppearanceField(store,origin,actor,field,defaults[field],current.raw[field]),undefined);assert.deepEqual(store.writes.at(-1),[key(field),null]);}assert.deepEqual(readStoredAppearance(store,origin,actor).values,defaults);
});

test("explicit section reset clears exactly the known scoped keys including corrupt values, never other accounts or local preferences",()=>{
 const store=storage();for(const field of appearanceFields)store.values.set(key(field),"corrupt");const keep=[key("theme",8),key("theme",actor,origin+":8443"),"phara:device-shortcuts:v1:7","phara:appearance:legacy@example.invalid","unrelated"];for(const k of keep)store.values.set(k,"unchanged");
 for(const id of [undefined,0,-1,1.5,"7"])assert.equal(resetStoredAppearance(store,origin,id),undefined);assert.equal(resetStoredAppearance(store,origin+"/",actor),undefined);assert.equal(store.writes.length,0);
 assert.deepEqual(resetStoredAppearance(store,origin,actor),Object.fromEntries(appearanceFields.map(field=>[field,true])));assert.deepEqual(store.writes,appearanceFields.map(field=>[key(field),null]));assert.deepEqual(readStoredAppearance(store,origin,actor).values,defaults);for(const k of keep)assert.equal(store.values.get(k),"unchanged");
});
test("section reset reports partial storage failures and readback contention without claiming atomicity",()=>{
 const store=storage();for(const field of appearanceFields)store.values.set(key(field),"corrupt");const remove=store.removeItem.bind(store),get=store.getItem.bind(store);const failing={removeItem(k){if(k===key("theme"))throw Error("denied");return remove(k);},getItem(k){return k===key("accentColor")?"concurrent write":get(k);}};
 assert.deepEqual(resetStoredAppearance(failing,origin,actor),{...Object.fromEntries(appearanceFields.map(field=>[field,true])),theme:false,accentColor:false});assert.equal(store.values.get(key("theme")),"corrupt");assert.equal(store.writes.length,appearanceFields.length-1);assert.deepEqual(resetStoredAppearance(store,origin,actor),Object.fromEntries(appearanceFields.map(field=>[field,true])));
});
