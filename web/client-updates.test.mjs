import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const result=await build({entryPoints:["src/client-updates.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {validRelease,progressEvent}=await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));
const release={platform:"windows",version:"1.0.3",build:3,downloadPath:"/api/client-releases/windows/1.0.3/download"};
test("shared update controls accept only matching platform, exact current release path and safe positive build",()=>{
 assert.equal(validRelease(release,"windows"),true);assert.equal(validRelease(release,"android"),false);
 for(const value of [null,undefined,{}, {...release,build:0},{...release,build:1.5},{...release,build:Number.MAX_SAFE_INTEGER+1},{...release,version:"1.0.2"},{...release,downloadPath:"https://other.invalid/setup.exe"},{...release,downloadPath:release.downloadPath+"?override=true"}])assert.equal(validRelease(value,"windows"),false);
});
test("only existing native progress stages are recognized; a stage is not install completion",()=>{
 for(const stage of ["checking","confirming","downloading","retrying","verifying","caching","ready","installing"])assert.equal(progressEvent({stage}),true);
 for(const value of [null,{}, {stage:"started"},{stage:"toString"},{stage:123},{stage:"unknown"}])assert.equal(progressEvent(value),false);
});
