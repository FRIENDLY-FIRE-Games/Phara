import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const compiled=await build({entryPoints:[new URL("./src/personal-cli-connections.ts",import.meta.url).pathname.replace(/^\/(?=[A-Za-z]:)/,"")],bundle:true,format:"esm",platform:"node",write:false});
const {parsePersonalConnections,personalCLIRequest}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const row={id:81,createdAt:"2026-01-01T00:00:00Z",expiresAt:"2027-01-01T00:00:00Z"};
test("personal CLI list only exposes validated metadata, never credential payload",()=>{
 assert.deepEqual(parsePersonalConnections([{...row,token:"synthetic-not-a-secret"}]),[row]);assert.deepEqual(parsePersonalConnections([]),[]);
 for(const value of [null,{},[row,row],[{...row,id:-1}],[{...row,id:"81"}],[{...row,createdAt:"bad"}],[{...row,expiresAt:""}]])assert.equal(parsePersonalConnections(value),undefined);
});
test("list/revoke use fixed own-account route and same-origin credentials, reject arbitrary ID",async()=>{
 const old=globalThis.fetch,calls=[],abort=new AbortController();globalThis.fetch=async(path,opts)=>{calls.push({path,opts});return new Response("{}");};try{
 await personalCLIRequest(7,abort.signal);await personalCLIRequest(7,abort.signal,81);assert.deepEqual(calls.map(c=>[c.path,c.opts.method]),[["/api/auth/cli/connections","GET"],["/api/auth/cli/connections/81","DELETE"]]);for(const {opts} of calls){assert.deepEqual(opts.headers,{"X-Phara-Account":"7"});assert.equal(opts.credentials,"same-origin");assert.equal(opts.redirect,"error");assert.equal(opts.cache,"no-store");assert.equal(opts.body,undefined);}assert.throws(()=>personalCLIRequest(7,abort.signal,"../tokens"));assert.throws(()=>personalCLIRequest(0,abort.signal));abort.abort();assert.ok(calls.every(c=>c.opts.signal.aborted));
 }finally{globalThis.fetch=old;}
});
