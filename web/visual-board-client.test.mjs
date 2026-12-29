import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
import {fileURLToPath} from "node:url";
const compiled=await build({entryPoints:[fileURLToPath(new URL("./src/visual-board/structural-client.ts",import.meta.url))],bundle:true,format:"esm",platform:"node",write:false});
const {StructuralBoardClient,BoardFailure}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const id=n=>`10000000-0000-4000-8000-${n.toString(16).padStart(12,"0")}`;
const scope={server:"synthetic-selected-server",accountId:7,spaceId:9};
const boardId=id(1),frame=id(2),group=id(3),leaf=id(4),shape=id(5);
const obj=(n,kind,x,y,parentId,rotation=0)=>({id:id(n),boardId,kind,revision:1,parentId,geometry:{x,y,width:40,height:30,rotation}});
const initial=[obj(2,"frame",0,0,undefined,90),obj(3,"group",10,10,frame),obj(4,"sticky",20,10,group),obj(5,"shape",400,300)];
const near=(a,b)=>{assert.ok(Math.abs(a.x-b.x)<1e-8);assert.ok(Math.abs(a.y-b.y)<1e-8);};
const deferred=()=>{let resolve,reject;const promise=new Promise((a,b)=>{resolve=a;reject=b});return {promise,resolve,reject};};
function fixture(pageSize=2){
 let meta={id:boardId,spaceId:9,schema:1,generation:1,revision:2},objects=structuredClone(initial),access={canComment:true,canEdit:true},nextId=100,mode="",wait,readWait,requests=[],reads=[],receipts=new Map();
 const transport={
  async read(s,req,signal){assert.deepEqual(s,scope);reads.push({req:structuredClone(req),signal});if(readWait){const d=readWait;readWait=undefined;await d.promise;}if(mode==="deny")throw new BoardFailure("denied");
   if(req.board&& (req.board!==meta.id||req.generation!==meta.generation||req.revision!==meta.revision))throw new BoardFailure("conflict");
   const sorted=objects.filter(o=>!req.after||o.id>req.after).sort((a,b)=>a.id.localeCompare(b.id)),page=sorted.slice(0,req.limit);
   const result={board:{...meta},access:{...access},objects:structuredClone(page),...(sorted.length>page.length?{nextAfter:page.at(-1).id}:{})};if(mode==="leak")result.objects[0].sourceId=321;if(mode==="wrong-revision"&&req.board)result.board.revision++;return result;},
  async apply(s,req,signal){assert.deepEqual(s,scope);requests.push({req:structuredClone(req),signal});if(wait){const d=wait;wait=undefined;await d.promise;}if(mode==="deny")throw new BoardFailure("denied");if(mode==="conflict")throw new BoardFailure("conflict");
   const key=JSON.stringify(req),existing=receipts.get(req.opId);if(existing){assert.equal(existing.key,key);return structuredClone(existing.ack);}
   for(const c of req.operations){const old=objects.find(o=>o.id===c.id);if(c.action==="create"?!!old:old?.revision!==c.expectedRevision)throw new BoardFailure("conflict");}
   for(const c of req.operations){const next={id:c.id,boardId,kind:c.kind,parentId:c.parentId??undefined,geometry:{...c.geometry},revision:c.expectedRevision+1};objects=objects.filter(o=>o.id!==c.id);objects.push(next);}
   meta.revision+=mode==="gap"?2:1;const ack={opId:req.opId,generation:req.generation,seq:meta.revision,targets:req.operations.map(c=>({id:c.id,revision:c.expectedRevision+1,action:c.action==="create"?"created":"updated"}))};receipts.set(req.opId,{key,ack});
   if(mode==="lose"){mode="";throw new BoardFailure("network");}if(mode==="corrupt"){mode="";return {...ack,targets:[]};}return structuredClone(ack);}
 };
 return {client:new StructuralBoardClient(scope,transport,()=>id(nextId++),pageSize),requests,reads,setMode(value){mode=value;},hold(){wait=deferred();return wait;},holdRead(){readWait=deferred();return readWait;},count(){return objects.length;},setReadOnly(){access.canEdit=false;},peerMove(id,x){const o=objects.find(o=>o.id===id);o.geometry.x=x;o.revision++;meta.revision++;},stored(id){return structuredClone(objects.find(o=>o.id===id));}};
}

test("typed snapshot pagination preserves exact scope and builds nested graph only after all pages",async()=>{
 const f=fixture();assert.equal(await f.client.load(),true);const view=f.client.snapshot();assert.equal(view.status,"ready");assert.equal(view.scene.size,4);assert.deepEqual(view.scene.descendants(frame),[group,leaf]);assert.equal(f.reads.length,2);assert.deepEqual(f.reads.map(r=>r.req),[{limit:2},{limit:2,board:boardId,generation:1,revision:2,after:group}]);
 for(const mode of ["leak","wrong-revision"]){const x=fixture();x.setMode(mode);assert.equal(await x.client.load(),false);assert.equal(x.client.snapshot().scene,undefined);assert.deepEqual(x.client.snapshot().objects,[]);}
 const readOnly=fixture();readOnly.setReadOnly();assert.equal(await readOnly.client.load(),true);assert.equal(readOnly.client.canEdit,false);assert.equal(await readOnly.client.apply([]),false);assert.equal(readOnly.requests.length,0);
 const cancelled=fixture(),hold=cancelled.holdRead(),loading=cancelled.client.load();cancelled.client.revoke();assert.ok(cancelled.reads[0].signal.aborted);hold.resolve();assert.equal(await loading,false);assert.equal(cancelled.client.snapshot().status,"revoked");assert.equal(cancelled.client.snapshot().scene,undefined);
});

test("create frame/sticky/shape then move selected frame and children once, with exact optimistic ack",async()=>{
 const f=fixture();await f.client.load();const c=f.client;
 const createdFrame=c.createAt("frame",{x:500,y:500});assert.equal(await c.apply([createdFrame]),true);
 const sticky=c.createAt("sticky",{x:510,y:510},createdFrame.id);assert.equal(await c.apply([sticky]),true);
 const createdShape=c.createAt("shape",{x:800,y:800});assert.equal(await c.apply([createdShape]),true);
 assert.equal(c.snapshot().scene.size,7);assert.equal(c.snapshot().scene.get(sticky.id).parentId,createdFrame.id);
 const sent=f.requests.length;assert.equal(await c.apply([{...createdFrame,id:frame}]),false);assert.equal(f.requests.length,sent,"invalid duplicate must not call transport");
 const base=c.snapshot(),before=base.scene.get(leaf),preview=c.previewMove([frame,group,leaf],{x:80,y:35});assert.equal(preview.changes.length,1);assert.equal(preview.changes[0].id,frame);assert.equal(preview.changes[0].expectedRevision,1);near(preview.scene.get(leaf),{x:before.x+80,y:before.y+35});near(base.scene.get(leaf),before);
 const hold=f.hold(),pending=c.apply(preview.changes);assert.equal(c.snapshot().status,"pending");near(c.snapshot().scene.get(leaf),{x:before.x+80,y:before.y+35});assert.equal(await c.apply(preview.changes),false);hold.resolve();assert.equal(await pending,true);assert.equal(c.snapshot().status,"ready");assert.equal(c.snapshot().board.revision,6);assert.equal(c.snapshot().objects.find(o=>o.id===leaf).revision,1,"ancestor move must not update every descendant version");near(c.snapshot().scene.get(leaf),{x:before.x+80,y:before.y+35});
 const beforeChild=c.snapshot().scene.get(leaf),local=c.previewMove([leaf],{x:11,y:-5});near(local.scene.get(leaf),{x:beforeChild.x+11,y:beforeChild.y-5});assert.notEqual(local.changes[0].geometry.x, c.snapshot().objects.find(o=>o.id===leaf).geometry.x+11,"rotated parent delta converted to local");
 const resize=c.previewResize(frame,{x:-20,y:10});assert.equal(resize.changes[0].geometry.width,c.snapshot().objects.find(o=>o.id===frame).geometry.width+10);assert.equal(resize.changes[0].geometry.height,c.snapshot().objects.find(o=>o.id===frame).geometry.height+20);near(resize.scene.get(leaf),beforeChild);assert.deepEqual(c.transformTargets([frame,group,leaf]),[frame]);
});

test("conflict rollback, no new edits while stale; same operation retry after lost/corrupt acknowledgement",async()=>{
 const f=fixture();await f.client.load();const c=f.client,before=c.snapshot().scene.get(shape),change=c.previewMove([shape],{x:40,y:20}).changes;
 f.setMode("conflict");assert.equal(await c.apply(change),false);assert.equal(c.snapshot().status,"conflict");near(c.snapshot().scene.get(shape),before);assert.equal(await c.apply(change),false);
 f.setMode("");assert.equal(await c.load(),true);const addition=c.createAt("shape",{x:700,y:800});f.setMode("lose");assert.equal(await c.apply([addition]),false);assert.equal(c.snapshot().status,"uncertain");assert.equal(c.snapshot().scene.get(addition.id),undefined);assert.equal(f.count(),5);const original=f.requests.at(-1).req;
 assert.equal(await c.retry(),true);assert.deepEqual(f.requests.at(-1).req,original);assert.equal(f.count(),5,"lost ACK must not create twice");assert.ok(c.snapshot().scene.get(addition.id));
 const update=c.previewMove([addition.id],{x:15,y:9}).changes;f.setMode("corrupt");assert.equal(await c.apply(update),false);assert.equal(c.snapshot().status,"uncertain");assert.equal(await c.retry(),true);assert.equal(c.snapshot().objects.find(o=>o.id===addition.id).revision,2);
 f.setMode("gap");assert.equal(await c.apply(c.previewMove([shape],{x:1,y:1}).changes),true);assert.equal(c.snapshot().status,"refresh-required");assert.equal(c.canEdit,false);f.setMode("");assert.equal(await c.load(),true);
});

test("denial and scope revocation clear model and discard delayed acknowledgement",async()=>{
 const f=fixture();await f.client.load();const c=f.client;const change=c.previewMove([shape],{x:20,y:1}).changes;f.setMode("deny");assert.equal(await c.apply(change),false);assert.equal(c.snapshot().status,"revoked");assert.equal(c.snapshot().scene,undefined);assert.deepEqual(c.snapshot().objects,[]);assert.equal(await c.retry(),false);
 const late=fixture();await late.client.load();const move=late.client.previewMove([shape],{x:1,y:2}).changes,hold=late.hold(),promise=late.client.apply(move);assert.equal(late.client.snapshot().status,"pending");late.client.revoke();assert.ok(late.requests[0].signal.aborted);hold.resolve();assert.equal(await promise,false);assert.equal(late.client.snapshot().status,"revoked");assert.equal(late.client.snapshot().board,undefined);assert.equal(late.client.snapshot().scene,undefined);assert.equal(await late.client.load(),false);
});


test("bounded own geometry undo/redo uses fresh versioned compensations; lost ACK retries once",async()=>{
 const f=fixture(),c=f.client;await c.load();const original=f.stored(shape).geometry,first=c.previewMove([shape],{x:10,y:15}).changes;assert.equal(await c.apply(first),true);assert.equal(c.canUndo,true);assert.equal(c.canRedo,false);
 assert.equal(await c.apply(c.previewResize(shape,{x:20,y:10}).changes),true);const resized=f.stored(shape).geometry;f.setMode("lose");assert.equal(await c.undo(),false);assert.equal(c.canUndo,false);assert.equal(c.canRedo,false);assert.equal(c.canRetry,true);const request=f.requests.at(-1).req;assert.equal(request.operations[0].expectedRevision,3);assert.equal(await c.retry(),true);assert.deepEqual(f.requests.at(-1).req,request);assert.deepEqual(f.stored(shape).geometry,first[0].geometry);assert.equal(f.stored(shape).revision,4);
 assert.equal(await c.undo(),true);assert.deepEqual(f.stored(shape).geometry,original);assert.equal(c.canUndo,false);assert.equal(await c.redo(),true);assert.equal(await c.redo(),true);assert.deepEqual(f.stored(shape).geometry,resized);assert.equal(f.stored(shape).revision,7);
 assert.equal(await c.undo(),true);assert.equal(await c.apply(c.previewMove([shape],{x:1,y:1}).changes),true);assert.equal(c.canRedo,false);assert.equal(await c.apply([c.createAt("sticky",{x:0,y:0})]),true);assert.equal(c.canUndo,false,"unsupported creation is a history barrier");
 for(let i=0;i<35;i++)assert.equal(await c.apply(c.previewMove([shape],{x:1,y:0}).changes),true);let n=0;while(c.canUndo){assert.equal(await c.undo(),true);n++;}assert.equal(n,32);
});

test("peer changes, stale history, refresh and revoke cannot overwrite peer geometry or resurrect history",async()=>{
 const f=fixture(),c=f.client;await c.load();assert.equal(await c.apply(c.previewMove([shape,leaf],{x:10,y:10}).changes),true);const leafBefore=f.stored(leaf);f.peerMove(shape,900);assert.equal(await c.undo(),false);assert.equal(c.snapshot().status,"conflict");assert.equal(f.stored(shape).geometry.x,900);assert.deepEqual(f.stored(leaf),leafBefore,"batched inverse has no partial writes");assert.equal(c.canUndo,false);await c.load();assert.equal(c.canUndo,false);assert.equal(await c.undo(),false);
 assert.equal(await c.apply(c.previewMove([shape],{x:5,y:0}).changes),true);f.peerMove(leaf,777);assert.equal(await c.undo(),true);assert.equal(c.snapshot().status,"refresh-required");assert.equal(c.canRedo,false);assert.equal(f.stored(leaf).geometry.x,777);await c.load();assert.equal(c.canRedo,false);
 assert.equal(await c.apply(c.previewMove([shape],{x:5,y:0}).changes),true);const hold=f.hold(),pending=c.undo();c.revoke();hold.resolve();assert.equal(await pending,false);assert.equal(c.canUndo,false);assert.equal(c.canRedo,false);assert.equal(await c.retry(),false);
});
