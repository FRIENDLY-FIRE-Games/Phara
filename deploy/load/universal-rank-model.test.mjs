import {test} from "node:test";
import assert from "node:assert/strict";
import {moveRank,reorderVisible,MAX} from "./universal-rank-model.mjs";
const make=(version,items)=>({version,items:items.map(([id,rank])=>({id,rank:BigInt(rank)}))});
const ids=bucket=>bucket.items.map(x=>x.id);
test("rail order leaves hidden slots and rejects unknown/duplicate keys",()=>{
 assert.deepEqual(reorderVisible(["overview","documents","tasks"],["overview","tasks"],"tasks","overview","before"),["tasks","documents","overview"]);
 assert.equal(reorderVisible(["overview","overview"],["overview"],"overview","tasks","before"),undefined);
 assert.equal(reorderVisible(["overview","documents","tasks"],["overview","tasks"],"tasks","documents","after"),undefined);
});
test("typed mixed siblings, after/before, rebalance, hidden relative order and immutability",()=>{
 const data={A:make(1,[["folder:1",1024],["document:1",1025],["hidden:2",1026],["folder:3",1027]])};
 const moved=moveRank(data,{source:"A",destination:"A",id:"folder:3",anchor:"document:1",side:"before",sourceVersion:1,destVersion:1,visible:id=>!id.startsWith("hidden")});
 assert.equal(moved.status,"moved");assert.equal(moved.rebalanced,true);assert.equal(moved.result.A.version,2);
 assert.deepEqual(ids(moved.result.A),["folder:1","folder:3","document:1","hidden:2"]);assert.deepEqual(ids(data.A),["folder:1","document:1","hidden:2","folder:3"]);
 assert.equal(moveRank(data,{source:"A",destination:"A",id:"folder:3",anchor:"hidden:2",side:"before",sourceVersion:1,destVersion:1,visible:id=>!id.startsWith("hidden")}).status,"invalid");
});
test("cross-bucket atomic move, CAS and no-op",()=>{
 const data={from:make(3,[["task:1",1024],["task:2",2048]]),to:make(7,[["task:3",1024]])};
 const command={source:"from",destination:"to",id:"task:2",anchor:"task:3",side:"after",sourceVersion:3,destVersion:7};
 const moved=moveRank(data,command);assert.equal(moved.status,"moved");assert.deepEqual(ids(moved.result.from),["task:1"]);assert.deepEqual(ids(moved.result.to),["task:3","task:2"]);assert.equal(moved.result.from.version,4);assert.equal(moved.result.to.version,8);
 assert.equal(moveRank(moved.result,command).status,"conflict");
 assert.equal(moveRank(moved.result,{source:"to",destination:"to",id:"task:2",anchor:"task:3",side:"after",sourceVersion:8,destVersion:8}).status,"noop");
 assert.equal(moveRank(data,{...command,anchor:"task:1"}).status,"invalid");
});
test("empty, integer max boundary, duplicates and foreign target",()=>{
 const data={A:make(1,[["task:1",1024]]),B:make(1,[])};
 const command={source:"A",destination:"B",id:"task:1",anchor:null,side:"append",sourceVersion:1,destVersion:1};
 assert.deepEqual(ids(moveRank(data,command).result.B),["task:1"]);
 const max={A:data.A,B:make(1,[["task:2",MAX-1n]])};
 const moved=moveRank(max,command);assert.equal(moved.status,"moved");assert.equal(moved.rebalanced,true);assert.ok(moved.result.B.items.every(x=>x.rank>0n&&x.rank<MAX));
 assert.equal(moveRank({A:data.A,B:make(1,[["task:2",1],["task:3",1]])},command).status,"invalid");
 assert.equal(moveRank(data,{...command,side:"before",anchor:"missing"}).status,"invalid");
});
test("deterministic repeated sparse moves preserve unique IDs, exact order and CAS",()=>{
 let seed=127;
 const random=n=>{seed=(Math.imul(seed,1664525)+1013904223)>>>0;return seed%n;};
 let state={A:make(1,Array.from({length:32},(_,i)=>["task:"+i,(i+1)*1024])),B:make(1,[])};
 for(let attempt=0;attempt<500;attempt++){
   const source=["A","B"][random(2)],destination=["A","B"][random(2)],from=state[source],to=state[destination];
   if(!from.items.length)continue;
   const id=from.items[random(from.items.length)].id,target=to.items.filter(x=>x.id!==id),side=target.length&&random(3)!==0?(random(2)?"before":"after"):"append",anchor=side==="append"?null:target[random(target.length)].id;
   const expected=target.map(x=>x.id),index=anchor===null?expected.length:expected.indexOf(anchor)+(side==="after"?1:0);expected.splice(index,0,id);
   const result=moveRank(state,{source,destination,id,anchor,side,sourceVersion:from.version,destVersion:to.version});
   assert.ok(["noop","moved"].includes(result.status));if(result.status==="moved")state=result.result;
   assert.deepEqual(ids(state[destination]),expected);
   const all=[...ids(state.A),...ids(state.B)];assert.equal(all.length,32);assert.equal(new Set(all).size,32);
   for(const bucket of Object.values(state)){let previous=0n;for(const item of bucket.items){assert.ok(item.rank>previous&&item.rank<MAX);previous=item.rank;}}
 }
});
