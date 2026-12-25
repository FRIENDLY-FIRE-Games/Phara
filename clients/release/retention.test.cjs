"use strict";
const {test}=require("node:test");
const assert=require("node:assert/strict");
const {selectPrunable}=require("./retention.cjs");
const release=(n,changes={})=>({id:n,tag_name:"v1.0."+n,draft:false,prerelease:false,name:"Phara 1.0."+n,
  body:"Windows and Android packages for the successfully deployed web commit "+"a".repeat(40)+".",
  assets:["Phara-Setup.exe","Phara.apk","latest.json","SHA256SUMS"].map(name=>({name})),...changes});
const tags=rows=>rows.map(row=>row.tag);
test("keeps latest five stable versions in numeric order and never removes latest",()=>{
 const list=[1,100,2,70,50,5,20,10].map(n=>release(n));
 assert.deepEqual(tags(selectPrunable(list,release(100),"v1.0.100")),["v1.0.5","v1.0.2","v1.0.1"]);
});
test("preserves drafts, prereleases, pinned, immutable and user-managed releases",()=>{
 const list=[100,90,80,70,60,50,40,30,20,10,9,8,7].map(n=>release(n));
 list[5]=release(50,{draft:true});list[6]=release(40,{prerelease:true});list[7]=release(30,{immutable:true});
 list[8]=release(20,{isPinned:true});list[9]=release(10,{name:"Manual milestone"});
 list[10]=release(9,{assets:[]});list[11]=release(8,{tag_name:"v2.0.8"});
 assert.deepEqual(tags(selectPrunable(list,release(100),"v1.0.100")),["v1.0.7"]);
});
test("does nothing if current absent, latest differs, newer exists or latest is not a generated release",()=>{
 const rows=[10,9,8,7,6,5,4].map(n=>release(n));
 assert.deepEqual(selectPrunable(rows,release(9),"v1.0.10"),[]);
 assert.deepEqual(selectPrunable(rows,release(10),"v1.0.11"),[]);
 assert.deepEqual(selectPrunable(rows,release(9),"v1.0.9"),[]);
 assert.deepEqual(selectPrunable(rows.map(r=>r.id===10?{...r,name:"manual"}:r),release(10),"v1.0.10"),[]);
});
