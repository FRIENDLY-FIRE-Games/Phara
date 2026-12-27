import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const result=await build({entryPoints:["src/appearance-model.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {themeStorageKey,motionStorageKey,readTheme,resolvedTheme,defaultTheme,readReducedMotion,effectiveReducedMotion,contentTextStorageKey,readContentTextSize,isContentTextSize,defaultContentTextSize}=await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));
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
