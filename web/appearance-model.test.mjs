import {test} from "node:test";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import {build} from "esbuild";
const result=await build({entryPoints:["src/appearance-model.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {themeStorageKey,motionStorageKey,readTheme,resolvedTheme,defaultTheme,readReducedMotion,effectiveReducedMotion,contentTextStorageKey,readContentTextSize,isContentTextSize,defaultContentTextSize,accentStorageKey,isAccentColor,readAccentColor,defaultAccentColor,densityStorageKey,isListDensity,readListDensity,defaultListDensity}=await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));
const origin="https://fixture.invalid";
test("theme scope is stable account ID and exact origin, never an email or ambiguous route",()=>{
 const key=themeStorageKey(origin,7);
 assert.equal(key,"phara:appearance:v2:https://fixture.invalid:7");
 assert.notEqual(key,themeStorageKey(origin,8));assert.notEqual(key,themeStorageKey(origin+":8443",7));
 for(const actor of [undefined,0,-1,1.5,NaN,"7",Number.MAX_SAFE_INTEGER+1])assert.equal(themeStorageKey(origin,actor),undefined);
 for(const bad of ["null","file://","https://fixture.invalid/","https://user@fixture.invalid","https://fixture.invalid/path","https://fixture.invalid:443"])assert.equal(themeStorageKey(bad,7),undefined);
 assert.ok(themeStorageKey("http://127.0.0.1:8081",7));
});
test("read exact key only, ignore email legacy and corrupt values; remove restores default",()=>{
 const key=themeStorageKey(origin,7),other=themeStorageKey(origin,8),values=new Map([["phara:appearance:fixture@example.invalid","light"],[other,"system"]]);
 const storage={getItem:k=>values.get(k)??null};
 assert.equal(readTheme(storage,key),defaultTheme);
 values.set(key,"light");assert.equal(readTheme(storage,key),"light");assert.equal(readTheme(storage,other),"system");
 values.set(key,"{invalid}");assert.equal(readTheme(storage,key),defaultTheme);
 values.delete(key);assert.equal(readTheme(storage,key),defaultTheme);assert.equal(readTheme({getItem(){throw Error("denied");}},key),defaultTheme);
});
test("system preference follows OS light and dark without changing saved choice",()=>{
 assert.equal(resolvedTheme("system",true),"light");assert.equal(resolvedTheme("system",false),"dark");
 assert.equal(resolvedTheme("dark",true),"dark");assert.equal(resolvedTheme("light",false),"light");
});

test("local reduced motion is exact actor/origin, separate from theme, and OS reduction always wins",()=>{
 const key=motionStorageKey(origin,7);assert.equal(key,"phara:appearance-motion:v1:https://fixture.invalid:7");assert.notEqual(key,themeStorageKey(origin,7));assert.notEqual(key,motionStorageKey(origin,8));assert.notEqual(key,motionStorageKey(origin+":8443",7));
 assert.equal(motionStorageKey(origin,undefined),undefined);assert.equal(motionStorageKey(origin+"/",7),undefined);
 for(const value of ["reduced", "normal", "system", "true", null])assert.equal(readReducedMotion({getItem:()=>value},key),value==="reduced");
 assert.equal(readReducedMotion({getItem(){throw Error("denied");}},key),false);
 assert.equal(effectiveReducedMotion(false,false),false);assert.equal(effectiveReducedMotion(false,true),true);assert.equal(effectiveReducedMotion(true,false),true);assert.equal(effectiveReducedMotion(true,true),true);
});

test("content text size is bounded to supported choices and separately scoped",()=>{
 const key=contentTextStorageKey(origin,7);assert.equal(key,"phara:appearance-content-size:v1:https://fixture.invalid:7");assert.notEqual(key,themeStorageKey(origin,7));assert.notEqual(key,motionStorageKey(origin,7));assert.notEqual(key,contentTextStorageKey(origin,8));assert.notEqual(key,contentTextStorageKey(origin+":8443",7));assert.equal(contentTextStorageKey(origin+"/",7),undefined);assert.equal(contentTextStorageKey(origin,0),undefined);
 for(const value of ["normal","large","extra-large"])assert.equal(isContentTextSize(value),true);
 for(const value of ["small","200%",1.3,null,"invalid"])assert.equal(readContentTextSize({getItem:()=>value},key),defaultContentTextSize);
 assert.equal(readContentTextSize({getItem:()=>"extra-large"},key),"extra-large");assert.equal(readContentTextSize({getItem(){throw Error("denied");}},key),defaultContentTextSize);
});

test("accent uses exact independent scope and only curated names",()=>{
 const key=accentStorageKey(origin,7);assert.equal(key,"phara:appearance-accent:v1:https://fixture.invalid:7");assert.notEqual(key,themeStorageKey(origin,7));assert.notEqual(key,accentStorageKey(origin,8));assert.notEqual(key,accentStorageKey(origin+":8443",7));assert.equal(accentStorageKey(origin+"/",7),undefined);assert.equal(accentStorageKey(origin,0),undefined);
 for(const value of ["orange","blue","teal","violet"])assert.equal(isAccentColor(value),true);
 for(const value of ["red","#000","url(https://example.invalid)",null,7])assert.equal(readAccentColor({getItem:()=>value},key),defaultAccentColor);
 assert.equal(readAccentColor({getItem:()=>"teal"},key),"teal");assert.equal(readAccentColor({getItem(){throw Error("denied");}},key),"orange");
});
test("curated dark and light accent palettes provide AA text and button contrast",()=>{
 const css=readFileSync(new URL("./src/app.css",import.meta.url),"utf8");
 const luminance=hex=>{const values=hex.match(/../g).map(x=>parseInt(x,16)/255).map(v=>v<=.04045?v/12.92:((v+.055)/1.055)**2.4);return .2126*values[0]+.7152*values[1]+.0722*values[2];};
 const ratio=(a,b)=>{const [x,y]=[luminance(a),luminance(b)].sort((a,b)=>b-a);return (x+.05)/(y+.05);};
 for(const theme of ["dark","light"]){
  const base=theme==="dark"?["17191d","111317","202328","2a2e35"]:["f7f6f3","eeece8","ffffff","e9e6e1"],ink=theme==="dark"?"231307":"ffffff";
  for(const name of ["blue","teal","violet"]){
   const selector=(theme==="light"?'[data-theme="light"]':'')+'[data-accent-color="'+name+'"]';
   const line=css.split("\n").find(x=>x.includes(":root"+selector+" {"));assert.ok(line,selector);
   const [,accent,hover,soft]=line.match(/--accent: #([0-9a-f]{6}); --accent-hover: #([0-9a-f]{6}); --accent-soft: #([0-9a-f]{6});/);
   for(const color of [accent,hover]){for(const surface of [...base,soft])assert.ok(ratio(color,surface)>=4.5,[theme,name,color,surface]);assert.ok(ratio(color,ink)>=4.5,[theme,name,color,ink]);}
  }
 }
 assert.ok(css.includes("@media (forced-colors: none)"));
});

test("density is limited to desktop list spacing choices, exact scope and default",()=>{
 const key=densityStorageKey(origin,7);assert.equal(key,"phara:appearance-density:v1:https://fixture.invalid:7");assert.notEqual(key,accentStorageKey(origin,7));assert.notEqual(key,densityStorageKey(origin,8));assert.notEqual(key,densityStorageKey(origin+":8443",7));assert.equal(densityStorageKey(origin+"/",7),undefined);assert.equal(densityStorageKey(origin,0),undefined);
 assert.ok(isListDensity("comfortable")&&isListDensity("compact"));for(const value of ["tiny","dense","0",null,7])assert.equal(readListDensity({getItem:()=>value},key),defaultListDensity);
 assert.equal(readListDensity({getItem:()=>"compact"},key),"compact");assert.equal(readListDensity({getItem(){throw Error("denied");}},key),"comfortable");
 const css=readFileSync(new URL("./src/app.css",import.meta.url),"utf8");const scoped=css.slice(css.lastIndexOf("/* Compact density"));
 assert.match(scoped,/@media \(min-width: 901px\) and \(hover: hover\) and \(pointer: fine\)/);assert.ok(scoped.includes("@media not (any-pointer: coarse)"));
 assert.deepEqual([...scoped.matchAll(/:root\[data-list-density="compact"\] ([^{}]+) \{([^{}]+)\}/g)].map(([,selector,rules])=>[selector.trim(),rules.trim().split(":")[0]]),[["#task-table tbody td","padding-block"],[".messenger-message-row","padding-block"],[".messenger-message-line","padding-block"],[".messenger-category","padding-block"]]);
});
