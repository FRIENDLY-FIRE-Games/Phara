import assert from "node:assert/strict";
import test from "node:test";
import {build} from "esbuild";
import {fileURLToPath} from "node:url";
const bundled=(await build({entryPoints:[fileURLToPath(new URL("./src/workspace-alert-chrome.ts",import.meta.url))],bundle:true,format:"esm",write:false})).outputFiles[0].text;
const {parseWorkspaceAlertCapability}=await import("data:text/javascript;base64,"+Buffer.from(bundled).toString("base64"));
const identity={accountId:7,serverScope:"11111111-1111-1111-1111-111111111111",epoch:2};
const good={version:1,accountId:7,scope:identity.serverScope,incarnation:"22222222-2222-2222-2222-222222222222",deliveryEpoch:"33333333-3333-3333-3333-333333333333",publicKey:Buffer.alloc(32,5).toString("base64")};
test("ordinary alert capability exact authenticated account and independent epoch/key",()=>{
 assert.deepEqual(parseWorkspaceAlertCapability(good,identity),good);
 for(const bad of [undefined,null,{},[],{...good,version:2},{...good,extra:"x"},{...good,accountId:8},{...good,scope:good.incarnation},{...good,deliveryEpoch:good.incarnation},{...good,incarnation:"00000000-0000-0000-0000-000000000000"},{...good,publicKey:Buffer.alloc(32).toString("base64")},{...good,publicKey:good.publicKey.slice(0,-1)},{...good,publicKey:"-"+good.publicKey.slice(1)}])assert.equal(parseWorkspaceAlertCapability(bad,identity),undefined);
 assert.equal(parseWorkspaceAlertCapability(good,undefined),undefined);
 assert.equal(parseWorkspaceAlertCapability(good,{...identity,epoch:-1}),undefined);
});
