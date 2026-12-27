import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const compiled=await build({entryPoints:[new URL("./src/admin-diagnostics-model.ts",import.meta.url).pathname.replace(/^\/(?=[A-Za-z]:)/,"")],bundle:true,format:"esm",platform:"node",write:false});
const {decodeDiagnostics,diagnosticCount,diagnosticBytes,diagnosticUptime}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const snapshot={asOf:"2027-01-01T00:00:00Z",process:{state:"responding",uptimeSeconds:90061,goVersion:"go1.27.5",goroutines:12,heapBytes:1048576,runtimeBytes:8388608},readiness:"ready",pool:{max:4,total:3,acquired:1,idle:1,constructing:1,acquireCount:7,canceledAcquireCount:0}};
test("strict process and pool diagnostics with neutral optional values and no extra host/config data",()=>{
 assert.deepEqual(decodeDiagnostics(snapshot),snapshot);const partial=decodeDiagnostics({asOf:snapshot.asOf,process:{state:"responding",environment:"synthetic"},readiness:"unknown"});assert.ok(partial);assert.equal(partial.process.environment,undefined);assert.equal(partial.process.uptimeSeconds,undefined);assert.equal(partial.pool,undefined);
 for(const value of [{...snapshot,process:{...snapshot.process,state:"healthy"}},{...snapshot,readiness:"invented"},{...snapshot,process:{...snapshot.process,goroutines:-1}},{...snapshot,process:{...snapshot.process,heapBytes:Number.MAX_SAFE_INTEGER+1}},{...snapshot,pool:{...snapshot.pool,total:5}},{...snapshot,pool:{...snapshot.pool,acquired:2}},{...snapshot,pool:{...snapshot.pool,max:0}},{...snapshot,asOf:"not a date"}])assert.equal(decodeDiagnostics(value),undefined);
});
test("runtime diagnostics format measured zero versus unavailable and actual duration/bytes",()=>{
 assert.equal(diagnosticUptime(90061),"1 д 1 ч 1 мин 1 с");assert.equal(diagnosticUptime(0),"0 с");assert.equal(diagnosticUptime(undefined),"Нет данных");assert.equal(diagnosticBytes(1048576),"1 МиБ");assert.equal(diagnosticBytes(0),"0 Б");assert.equal(diagnosticBytes(undefined),"Нет данных");assert.equal(diagnosticCount(0),"0");assert.equal(diagnosticCount(undefined),"Нет данных");
});
