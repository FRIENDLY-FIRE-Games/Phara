import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
import {fileURLToPath} from "node:url";
const compiled=await build({entryPoints:[fileURLToPath(new URL("./src/visual-board/live-fixture.ts",import.meta.url))],bundle:true,format:"esm",platform:"node",write:false});
const {syntheticLiveFixture,liveIDs}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const wait=ms=>new Promise(r=>setTimeout(r,ms));const until=async(fn)=>{const end=Date.now()+3500;while(!fn()){if(Date.now()>end)throw Error("timed out waiting for synthetic live state");await wait(20);}};
test("two scoped live peers: presence, ancestor lease conflict, exact lost receipt and resize",async()=>{
 const f=syntheticLiveFixture(),a=f.client(7),b=f.client(8);try{assert.equal(await a.connect(),true);assert.equal(await b.connect(),true);b.setPresence({x:44,y:53},[liveIDs.child]);await until(()=>a.snapshot().peers.some(p=>p.accountId===8&&p.cursor?.x===44&&p.selected.includes(liveIDs.child)));
 assert.equal(await b.beginTransform([liveIDs.child]),true);assert.equal(await a.beginTransform([liveIDs.frame]),false);assert.equal(f.commits(),0);b.cancelTransform();await until(()=>f.calls.some(c=>c.accountId===8&&c.command.action==="release"));
 assert.equal(await a.beginTransform([liveIDs.frame,liveIDs.child]),true);assert.equal(a.snapshot().lease,"held");const before=a.board.snapshot().scene.get(liveIDs.child);f.loseNextAck();assert.equal(await a.commit(a.board.previewMove([liveIDs.frame,liveIDs.child],{x:80,y:35}).changes),false);assert.equal(a.board.snapshot().status,"uncertain");assert.equal(f.commits(),1);assert.equal(await a.retry(),true);assert.equal(f.commits(),1);const after=a.board.snapshot().scene.get(liveIDs.child);assert.equal(after.x,before.x+80);assert.equal(after.y,before.y+35);const writes=f.calls.filter(c=>c.command.action==="apply");assert.equal(writes.length,2);assert.deepEqual(writes[0].command.operation,writes[1].command.operation);assert.equal(writes[1].command.fence,0);
 assert.equal(await a.beginTransform([liveIDs.frame]),true);const old=a.board.snapshot().scene.get(liveIDs.frame);assert.equal(await a.commit(a.board.previewResize(liveIDs.frame,{x:25,y:15}).changes),true);assert.equal(a.board.snapshot().scene.get(liveIDs.frame).width,old.width+25);assert.equal(a.board.snapshot().scene.get(liveIDs.frame).height,old.height+15);assert.equal(a.board.snapshot().scene.get(liveIDs.child).x,after.x);assert.equal(f.commits(),2);
 f.revoke(7);await until(()=>a.snapshot().status==="revoked");assert.deepEqual(a.snapshot().peers,[]);assert.equal(a.board.snapshot().scene,undefined);assert.equal(await a.retry(),false);
 }finally{a.revoke();b.revoke();}
});
test("cancelling an acquiring transform never commits or leaves a usable local fence",async()=>{
 const f=syntheticLiveFixture(),a=f.client(9);try{await a.connect();const grant=a.beginTransform([liveIDs.shape]);a.cancelTransform();assert.equal(await grant,false);await until(()=>a.snapshot().lease==="none"&&f.calls.some(c=>c.command.action==="release"));assert.equal(a.hasLease,false);assert.equal(f.commits(),0);assert.equal(await a.commit(a.board.previewMove([liveIDs.shape],{x:10,y:0}).changes),false);}finally{a.revoke();}
});

test("revocation while grant response is held ignores delayed server grant",async()=>{
 const f=syntheticLiveFixture(),a=f.client(10);try{await a.connect();const release=f.holdNextAcquire(),pending=a.beginTransform([liveIDs.shape]);await until(()=>f.calls.some(c=>c.command.action==="acquire"));a.revoke();release();assert.equal(await pending,false);assert.equal(a.snapshot().status,"revoked");assert.equal(a.hasLease,false);assert.equal(a.board.snapshot().scene,undefined);assert.equal(f.commits(),0);}finally{a.revoke();}
});

test("shared facilitator timer bounded current owner, peer projection, stop and revoke",async()=>{const f=syntheticLiveFixture(),a=f.client(7),b=f.client(8);try{await a.connect();await b.connect();assert.equal(await a.startTimer(1),false);assert.equal(await a.startTimer(1801),false);assert.equal(await a.startTimer(60),true);await until(()=>b.snapshot().timer?.ownerParticipant===a.snapshot().participant);assert.equal(await b.startTimer(60),false);assert.equal(await b.stopTimer(),false);assert.ok(b.snapshot().timer.remainingMs<=60000);assert.equal(await a.stopTimer(),true);await until(()=>!b.snapshot().timer);assert.equal(await b.startTimer(60),true);await until(()=>a.snapshot().timer?.ownerParticipant===b.snapshot().participant);f.revoke(8);await until(()=>b.snapshot().status==="revoked"&&!a.snapshot().timer);assert.equal(f.commits(),0);}finally{a.revoke();b.revoke();}});
