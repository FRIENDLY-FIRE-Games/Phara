import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const result=await build({entryPoints:["src/current-session-settings.ts"],bundle:true,format:"esm",platform:"node",write:false});const {parseCurrentSession}=await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));
const verified={accountId:7,asOf:"2026-01-01T00:00:00Z",expiresAt:"2026-01-01T01:00:00Z"};
test("current session projection accepts exact verified account and strict three-field DTO",()=>{assert.deepEqual(parseCurrentSession(verified,7),verified);for(const row of [{...verified,accountId:8},{...verified,expiresAt:verified.asOf},{...verified,asOf:"bad"},{...verified,token:"unexpected"},null])assert.equal(parseCurrentSession(row,7),undefined);assert.equal(parseCurrentSession(verified,0),undefined);});
