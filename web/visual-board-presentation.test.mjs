import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
import {fileURLToPath} from "node:url";
const compiled=await build({stdin:{contents:`export * from './presentation.js';export * from './presentation-projection.js';export * from './workflow-template-chooser.js';export * from './team-template-picker.js';export * from './team-template-capture.js';export * from './structural-client.js';export {camera,worldToScreen} from './geometry.js';`,resolveDir:fileURLToPath(new URL("./src/visual-board/",import.meta.url)),loader:"ts"},bundle:true,format:"esm",platform:"node",write:false});
const {PresentationScene,PresentationProjection,WorkflowTemplateChooser,TeamTemplatePicker,TeamTemplateCapture,StructuralBoardClient,BoardFailure,validLabel,camera,worldToScreen}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const id=n=>`10000000-0000-4000-8000-${n.toString(16).padStart(12,"0")}`,board=id(1);
const obj=(n,kind,x,y,parentId,rotation=0)=>({id:id(n),boardId:board,kind,parentId,geometry:{x,y,width:40,height:30,rotation}});
const objects=[obj(2,"frame",0,0,undefined,90),obj(3,"sticky",10,10,id(2)),obj(4,"shape",180,60),obj(5,"reference",0,200)];
const anchor=(n,side)=>({anchor:{objectId:id(n),side}}),line={id:id(6),from:anchor(3,"right"),to:anchor(4,"left"),color:"sky",arrow:true};
const raw={labels:[{objectId:id(3),label:"<img src=x>\nHello",color:"sand"}],lines:[line]};
const near=(a,b)=>{assert.ok(Math.abs(a.x-b.x)<1e-8);assert.ok(Math.abs(a.y-b.y)<1e-8);};
test("nested rotated anchors reflow with parent; line hit is segment not bounding box",()=>{
 const s=new PresentationScene(board,objects,raw),v={width:800,height:480},c=camera();near(s.lines[0].from,{x:-25,y:50});near(s.lines[0].to,{x:180,y:75});
 const mid={x:77.5,y:62.5};assert.equal(s.hit(c,v,worldToScreen(c,v,mid)),line.id);assert.equal(s.hit(c,v,worldToScreen(c,v,{x:78,y:50})),undefined);
 const moved=s.reflow([{...objects[0],geometry:{...objects[0].geometry,x:40}},...objects.slice(1)]);near(moved.lines[0].from,{x:15,y:50});near(moved.lines[0].to,s.lines[0].to);
 assert.equal(s.visibleLines({minX:70,maxX:80,minY:60,maxY:70}).length,1);assert.equal(s.visibleLines({minX:300,maxX:310,minY:300,maxY:310}).length,0);
});
test("strict typed labels, palette and endpoints; no foreign or recursive references",()=>{
 const bad=[{...line,from:anchor(5,"right")},{...line,from:anchor(6,"right")},{...line,to:anchor(3,"left")},{...line,to:anchor(4,"center")},{...line,to:{point:{x:Infinity,y:0}}},{...line,to:{...line.to,point:{x:0,y:0}}},{...line,id:id(2)},{...line,color:"url(x)"},{...line,sourceId:7}];
 for(const l of bad)assert.throws(()=>new PresentationScene(board,objects,{...raw,lines:[l]}));
 assert.throws(()=>new PresentationScene(board,objects.slice(0,2),raw));assert.throws(()=>new PresentationScene(board,objects,{...raw,labels:[{...raw.labels[0],html:"<script>"}]}));
 assert.equal(validLabel("😀".repeat(500)),true);assert.equal(validLabel("😀".repeat(501)),false);assert.equal(validLabel("\ud800"),false);assert.equal(validLabel("\u0000"),false);
 const scene=new PresentationScene(board,objects,raw),edited=scene.withLabel({...raw.labels[0],label:"literal <b>safe</b>",color:"mint"});assert.equal(edited.style(id(3)).label,"literal <b>safe</b>");assert.equal(scene.style(id(3)).color,"sand");
 const reverse={...line,id:id(7),from:line.to,to:line.from};assert.equal(new PresentationScene(board,objects,{...raw,lines:[line,reverse]}).lines.length,2);
 const free=scene.withLine({...line,to:{point:{x:200,y:90}}});near(free.lines[0].to,{x:200,y:90});
});

test("paged presentation admits only exact current geometry and complete validated native projection",async()=>{
 const meta={id:board,spaceId:1,schema:1,generation:1,revision:3},scope={server:"https://fixture.invalid",spaceId:1,accountId:7},client=new StructuralBoardClient(scope,{async read(){return {board:meta,access:{canComment:true,canEdit:false},objects:objects.map(o=>({...o,revision:1}))};},apply(){throw Error("no writes");}},()=>id(901));
 await client.load();const requests=[];let bad=false,hold,wait=false;
 const projection=new PresentationProjection(client,async(s,q)=>{assert.deepEqual(s,scope);requests.push(q);if(wait)await new Promise(r=>hold=r);return {board:bad?{...meta,revision:4}:meta,kind:q.kind,labels:q.kind==="labels"?raw.labels:[],lines:q.kind==="lines"?[{...line,revision:1}]:[]};},1);
 assert.equal(await projection.refresh(),true);assert.equal(projection.snapshot().style(id(3)).label,raw.labels[0].label);assert.equal(projection.snapshot().data.lines[0].id,line.id);assert.equal(requests.length,2);
 bad=true;assert.equal(await projection.refresh(),false);assert.equal(projection.snapshot(),undefined);bad=false;
 assert.equal(await projection.refresh(),true);await client.load();assert.equal(projection.snapshot(),undefined);
 wait=true;const pending=projection.refresh();client.revoke();hold();assert.equal(await pending,false);assert.equal(projection.snapshot(),undefined);projection.close();
});
test("projection rejects foreign anchors, duplicate cursor and denied authority without stale publish",async()=>{
 const meta={id:board,spaceId:1,schema:1,generation:1,revision:3},scope={server:"https://fixture.invalid",spaceId:1,accountId:7};let mode="foreign";
 const client=new StructuralBoardClient(scope,{async read(){return {board:meta,access:{canComment:true,canEdit:false},objects:objects.map(o=>({...o,revision:1}))};},apply(){throw Error("no writes");}},()=>id(902));await client.load();
 const projection=new PresentationProjection(client,async(s,q)=>{if(mode==="deny")throw new BoardFailure("denied");return {board:meta,kind:q.kind,labels:q.kind==="labels"?raw.labels:[],lines:q.kind==="lines"?[{...line,to:anchor(999,"left"),revision:1}]:[],...(mode==="cursor"&&q.kind==="labels"?{nextAfter:raw.labels[0].objectId}:{})};},1);
 assert.equal(await projection.refresh(),false);assert.equal(projection.snapshot(),undefined);
 mode="cursor";assert.equal(await projection.refresh(),false);assert.equal(projection.snapshot(),undefined);
 mode="deny";assert.equal(await projection.refresh(),false);assert.equal(client.snapshot().status,"revoked");assert.equal(projection.snapshot(),undefined);projection.close();
});

function workflowFixture(){
 let meta={id:board,spaceId:1,schema:1,generation:1,revision:0},native=[],labels=[],lines=[],n=1000,receipt,mode="lose",readFailure=false,hold,writeCalls=[];
 const scope={server:"https://fixture.invalid",spaceId:1,accountId:7},client=new StructuralBoardClient(scope,{async read(){return {board:meta,access:{canComment:true,canEdit:true},objects:structuredClone(native)};},apply(){throw Error("ordinary structural writes unavailable");}},()=>id(n++));
 const projection=new PresentationProjection(client,async(s,q)=>{if(readFailure)throw new BoardFailure("network");return {board:meta,kind:q.kind,labels:q.kind==="labels"?labels:[],lines:q.kind==="lines"?lines:[]};});
 const chooser=new WorkflowTemplateChooser(client,projection,async(s,q)=>{writeCalls.push(structuredClone(q));if(mode==="deny")throw new BoardFailure("denied");if(mode==="conflict")throw new BoardFailure("conflict");if(mode==="hold")await new Promise(r=>hold=r);if(receipt){assert.deepEqual(writeCalls[0],q);return receipt;}
  const geometry=(x,y,width,height)=>({x,y,width,height,rotation:0});native=[{id:q.frameId,boardId:board,kind:"frame",revision:1,geometry:geometry(q.x,q.y,600,240)},{id:q.firstId,boardId:board,parentId:q.frameId,kind:"shape",revision:1,geometry:geometry(40,80,200,100)},{id:q.secondId,boardId:board,parentId:q.frameId,kind:"shape",revision:1,geometry:geometry(360,80,200,100)}];labels=[{objectId:q.frameId,label:"Simple workflow",color:"slate"},{objectId:q.firstId,label:"Start",color:"sky"},{objectId:q.secondId,label:"Finish",color:"mint"}];lines=[{id:q.arrowId,color:"slate",arrow:true,revision:1,from:{anchor:{objectId:q.firstId,side:"right"}},to:{anchor:{objectId:q.secondId,side:"left"}}}];meta={...meta,revision:1};receipt={opId:q.opId,generation:1,seq:1,targets:[q.frameId,q.firstId,q.secondId,q.arrowId].map(id=>({id,revision:1,action:"created"}))};if(mode==="lose")throw new BoardFailure("network");if(mode==="corrupt")return {...receipt,targets:receipt.targets.slice(0,3)};return receipt;
 },()=>id(n++));return {chooser,client,projection,writeCalls,mode(m){mode=m;},failRead(){readFailure=true;},release(){hold();}};
}
test("rich template preview/cancel, mixed receipt exact retry then verified fresh geometry and presentation",async()=>{
 const f=workflowFixture(),c=f.chooser;assert.equal(await c.refresh(),true);assert.equal(c.preview({x:600,y:420}),true);assert.equal(c.snapshot().preview.data.labels.length,3);c.cancel();assert.equal(f.writeCalls.length,0);
 assert.equal(c.preview({x:600,y:420}),true);assert.equal(await c.confirm(),false);assert.equal(c.snapshot().status,"uncertain");assert.equal(c.canPreview,false);assert.equal(c.canRefresh,false);assert.equal(f.client.snapshot().objects.length,0);assert.equal(await c.retry(),true);assert.deepEqual(f.writeCalls[0],f.writeCalls[1]);assert.equal(f.client.snapshot().board.revision,1);assert.equal(f.projection.snapshot().data.labels.length,3);assert.equal(c.snapshot().status,"accepted");c.close();
});
test("rich template invalid ACK retries original only, known ACK plus failed read cannot retry write, revoke/stale guard",async()=>{
 const f=workflowFixture(),c=f.chooser;f.mode("corrupt");await c.refresh();c.preview({x:0,y:0});assert.equal(await c.confirm(),false);assert.equal(c.snapshot().status,"uncertain");assert.equal(await c.retry(),true);assert.equal(f.writeCalls.length,2);c.close();
 const g=workflowFixture();g.mode("ok");await g.chooser.refresh();g.chooser.preview({x:0,y:0});g.failRead();assert.equal(await g.chooser.confirm(),false);assert.equal(g.chooser.snapshot().status,"unavailable");assert.equal(await g.chooser.retry(),false);assert.equal(g.writeCalls.length,1);g.chooser.close();
 const h=workflowFixture();h.mode("hold");await h.chooser.refresh();h.chooser.preview({x:0,y:0});const pending=h.chooser.confirm();h.client.revoke();h.release();assert.equal(await pending,false);assert.equal(h.chooser.snapshot().status,"revoked");assert.equal(h.projection.snapshot(),undefined);h.chooser.close();
 const k=workflowFixture();await k.chooser.refresh();k.chooser.preview({x:0,y:0});await k.client.load();assert.equal(await k.chooser.confirm(),false);assert.equal(k.writeCalls.length,0);k.chooser.close();
});

function teamPickerFixture(){
 const sourceMeta={id:id(101),spaceId:1,schema:1,generation:1,revision:2};let destMeta={id:id(102),spaceId:2,schema:1,generation:1,revision:0},objects=[],labels=[],lines=[],n=2000,ack,mode="lose",held;
 const scope={server:"https://fixture.invalid",accountId:7};const source=new StructuralBoardClient({...scope,spaceId:1},{async read(){return {board:sourceMeta,objects:[],access:{canComment:true,canEdit:false}};},apply(){throw Error("read only");}},()=>id(n++)),destination=new StructuralBoardClient({...scope,spaceId:2},{async read(){return {board:destMeta,objects:structuredClone(objects),access:{canComment:true,canEdit:true}};},apply(){throw Error("read only");}},()=>id(n++)),projection=new PresentationProjection(destination,async(s,q)=>({board:destMeta,kind:q.kind,labels:q.kind==="labels"?labels:[],lines:q.kind==="lines"?lines:[]}));
 const meta={id:id(103),name:"Shared native frame",includeText:true,omitted:false},hash="a".repeat(64),geometry=(x,y,width,height)=>({x,y,width,height,rotation:0}),layout={objects:[{slot:1,parent:0,kind:"frame",geometry:geometry(0,0,180,120)},{slot:2,parent:1,kind:"shape",geometry:geometry(10,20,40,30)}],labels:[{slot:2,label:"Shared",color:"sky"}],lines:[],omitted:false},calls=[];
 const picker=new TeamTemplatePicker(source,destination,projection,1,{async read(s,q){if(mode==="deny")throw new BoardFailure("denied");if(mode==="hold")await new Promise(r=>held=r);return q.templateId?{meta,layoutSha256:mode==="bad"?"b".repeat(64):hash,layout}:{items:[{meta,layoutSha256:hash,canWithdraw:false}]};},async transfer(s,q){calls.push(structuredClone(q));if(ack){assert.deepEqual(q,calls[0]);return ack;}objects=[{id:q.freshIds[0],boardId:destMeta.id,kind:"frame",revision:1,geometry:geometry(q.x,q.y,180,120)},{id:q.freshIds[1],boardId:destMeta.id,parentId:q.freshIds[0],kind:"shape",revision:1,geometry:geometry(10,20,40,30)}];labels=[{objectId:q.freshIds[1],label:"Shared",color:"sky"}];destMeta={...destMeta,revision:1};ack={opId:q.opId,generation:1,seq:1,targets:q.freshIds.map(id=>({id,revision:1,action:"created"}))};if(mode==="lose")throw new BoardFailure("network");return ack;}},()=>id(n++));
 return {picker,source,destination,projection,calls,templateId:meta.id,mode(m){mode=m;},release(){held();}};
}
test("team picker confirms destination sharing, exact lost ACK, actual refreshed model only",async()=>{
 const f=teamPickerFixture(),p=f.picker;assert.equal(await p.refresh(),true);assert.equal(await p.preview(f.templateId,{x:10,y:20}),true);assert.equal(await p.confirm(false),false);p.cancel();assert.equal(f.calls.length,0);assert.equal(await p.preview(f.templateId,{x:10,y:20}),true);assert.equal(await p.confirm(true),false);assert.equal(p.snapshot().status,"uncertain");assert.equal(f.destination.snapshot().objects.length,0);assert.equal(await p.retry(),true);assert.deepEqual(f.calls[0],f.calls[1]);assert.equal(f.calls[0].destinationSpaceId,2);assert.equal(f.projection.snapshot().data.labels[0].label,"Shared");assert.equal(p.snapshot().status,"accepted");p.close();
});
test("team picker clears changed digest, late preview and revoked scope",async()=>{
 const f=teamPickerFixture();await f.picker.refresh();f.mode("bad");assert.equal(await f.picker.preview(f.templateId,{x:0,y:0}),false);assert.equal(f.picker.snapshot().preview,undefined);f.picker.close();
 const g=teamPickerFixture();await g.picker.refresh();g.mode("hold");const pending=g.picker.preview(g.templateId,{x:0,y:0});g.destination.revoke();g.release();assert.equal(await pending,false);assert.equal(g.picker.snapshot().status,"revoked");assert.equal(g.picker.snapshot().preview,undefined);assert.equal(g.calls.length,0);
});

test("selected frame capture defaults text off, reviewed save explicit and exact retry",async()=>{
 const b={id:id(101),spaceId:1,schema:1,generation:1,revision:2},frame=id(102),scope={server:"https://fixture.invalid",spaceId:1,accountId:7},g={x:0,y:0,width:100,height:100,rotation:0};let selected=frame,held,mode="ok";
 const client=new StructuralBoardClient(scope,{async read(){return {board:b,objects:[{id:frame,boardId:b.id,kind:"frame",revision:1,geometry:g}],access:{canComment:true,canEdit:true}};},apply(){throw Error("read only");}},()=>id(201));await client.load();
 const layout=includeText=>({objects:[{slot:1,parent:0,kind:"frame",geometry:g}],labels:[{slot:1,label:includeText?"Literal":"",color:"sky"}],lines:[],omitted:!includeText}),hash=s=>(s?"a":"b").repeat(64),calls=[];let saved;
 const cap=new TeamTemplateCapture(client,1,()=>selected,{async preview(s,q){if(mode==="hold")await new Promise(r=>held=r);return {layout:layout(q.includeText),layoutSha256:hash(q.includeText),includeText:q.includeText,omitted:!q.includeText};},async save(s,q){calls.push(structuredClone(q));if(!saved){saved=q;throw new BoardFailure("network");}assert.deepEqual(saved,q);return {id:q.templateId,name:q.name,includeText:q.includeText,omitted:!q.includeText};},async read(s,q){return {meta:{id:saved.templateId,name:saved.name,includeText:saved.includeText,omitted:!saved.includeText},layout:layout(saved.includeText),layoutSha256:saved.layoutSha256};}},()=>id(203));
 assert.equal(await cap.prepare(),true);assert.equal(cap.snapshot().scene.data.labels[0].label,"");assert.equal(cap.snapshot().omitted,true);assert.equal(await cap.confirm("Shared",false),false);cap.cancel();assert.equal(calls.length,0);
 assert.equal(await cap.prepare(true),true);assert.equal(cap.snapshot().scene.data.labels[0].label,"Literal");cap.cancel();assert.equal(await cap.prepare(false),true);assert.equal(await cap.confirm("Shared",true),false);assert.equal(cap.snapshot().status,"uncertain");assert.equal(await cap.retry(),true);assert.deepEqual(calls[0],calls[1]);assert.equal(calls[0].includeText,false);assert.equal(cap.snapshot().status,"saved");
 mode="hold";const pending=cap.prepare();selected=undefined;cap.selectionChanged();held();assert.equal(await pending,false);assert.equal(cap.snapshot().scene,undefined);cap.close();
});
