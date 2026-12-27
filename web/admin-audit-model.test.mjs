import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const compiled=await build({entryPoints:[new URL("./src/admin-audit-model.ts",import.meta.url).pathname.replace(/^\/(?=[A-Za-z]:)/,"")],bundle:true,format:"esm",platform:"node",write:false});
const {auditQuery,decodeAdminAudit,auditCSVCell,auditExport}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const filters={days:7,action:"task.read",actor:"7",module:"tasks"};
const event={id:100,at:"2026-01-01T00:00:00Z",action:"task.read",module:"tasks",actorId:7,actor:" =2+2",origin:"web",outcome:"success",objectKind:"task",objectId:1};
const page={days:7,limit:50,scanLimit:10000,asOf:"2026-01-01T01:00:00Z",events:[event],scanLimited:false,truncated:false};
test("bounded server audit filters with exact event, name or ID, no arbitrary route",()=>{
 assert.equal(auditQuery(filters,101),"/api/auth/admin/audit?days=7&action=task.read&module=tasks&actorId=7&before=101");assert.equal(auditQuery({...filters,actor:"Name Here"},undefined,true),"/api/auth/admin/audit?days=7&action=task.read&module=tasks&actorName=Name+Here&export=1");
 for(const invalid of [{...filters,days:91},{...filters,module:"messenger"},{...filters,action:"task.read&export=1"},{...filters,actor:"01"},{...filters,actor:"Admin\nOther"}])assert.equal(auditQuery(invalid),undefined);assert.equal(auditQuery(filters,1,true),undefined);
});
test("strict metadata-only paging and bounded sparse continuation",()=>{
 const clean=decodeAdminAudit({...page,events:[{...event,rawCredential:"must-not-export"}]},filters);assert.ok(clean);assert.equal(clean.events[0].rawCredential,undefined);
 assert.equal(decodeAdminAudit({...page,nextBefore:101},filters),undefined);assert.equal(decodeAdminAudit({...page,events:[event,event]},filters),undefined);assert.equal(decodeAdminAudit({...page,scanLimited:true},filters),undefined);assert.equal(decodeAdminAudit({...page,days:30},filters),undefined);assert.equal(decodeAdminAudit({...page,events:[{...event,outcome:"invented"}]},filters),undefined);
 const sparse=decodeAdminAudit({...page,events:[],scanLimited:true,nextBefore:90},filters);assert.equal(sparse.nextBefore,90);assert.equal(sparse.events.length,0);assert.ok(decodeAdminAudit({...page,limit:1000,events:[],scanLimited:true,truncated:true},filters,undefined,true));
});
test("CSV formula and delimiter neutralization; JSON exports canonical metadata with honest partial flag",()=>{
 for(const danger of ["=2+2","+2","-2","@value","  =2","\t=2","\uFEFF=2","\u0000=2"])assert.ok(auditCSVCell(danger).startsWith(`"'`),danger);assert.equal(auditCSVCell('a,"b"'),'"a,""b"""');assert.equal(auditCSVCell(7),'"7"');
 const clean=decodeAdminAudit({...page,limit:1000,truncated:true,scanLimited:true,events:[{...event,privateContent:"never export"}]},filters,undefined,true);const csv=auditExport(clean,filters,"csv"),json=auditExport(clean,filters,"json");assert.match(csv.name,/-partial\.csv$/);assert.ok(csv.text.includes(`"' =2+2"`));assert.ok(!csv.text.includes("never export"));const parsed=JSON.parse(json.text);assert.equal(parsed.truncated,true);assert.equal(parsed.scanLimit,10000);assert.equal(parsed.events[0].privateContent,undefined);
});

test("page and filtered exports include explicit coverage and redaction, including empty CSV",()=>{
 const byName={...filters,actor:"private-input-not-exported",action:"arbitrary.input.marker"};
 const clean=decodeAdminAudit({...page,events:[{...event,rawCredential:"never-export"}]},filters,101);
 const json=auditExport(clean,byName,"json",{kind:"page",before:101}),csv=auditExport(clean,byName,"csv",{kind:"page",before:101});
 assert.match(json.name,/-page-partial\.json$/);assert.match(csv.name,/-page-partial\.csv$/);
 const data=JSON.parse(json.text);assert.equal(data.schemaVersion,1);assert.equal(data.eventCount,1);assert.equal(data.scope,"page");assert.equal(data.completeFilter,false);assert.equal(data.before,101);assert.equal(data.nextBefore,null);assert.equal(data.truncated,true);assert.equal(data.filters.actorFilter,"name");assert.equal(data.filters.actionFiltered,true);assert.match(data.redaction,/metadata-only/);
 for(const file of [json,csv]){assert.ok(!file.text.includes("private-input-not-exported"));assert.ok(!file.text.includes("arbitrary.input.marker"));assert.ok(!file.text.includes("never-export"));}
 assert.ok(csv.text.includes('"manifest","page","false"'));assert.ok(csv.text.includes('"event"'));assert.ok(csv.text.includes(`"' =2+2"`));
 const empty=auditExport({...page,events:[]},filters,"csv",{kind:"page"});
 assert.equal(empty.text.trimEnd().split("\r\n").length,2);assert.ok(empty.text.includes('"manifest","page","true"'));
 const all=JSON.parse(auditExport({...page,limit:1000,events:[]},filters,"json").text);assert.equal(all.scope,"filter");assert.equal(all.completeFilter,true);assert.equal(all.truncated,false);
 const partial=JSON.parse(auditExport({...page,limit:1000,truncated:true,scanLimited:true},filters,"json").text);assert.equal(partial.completeFilter,false);assert.equal(partial.scanLimited,true);
});
