// Actual Canvas2D prototype, compiled against the pure model, synthetic data
// only. Explicit fixture opt-in; intercept every request (no real server).
// Run on a reviewed hosted browser with web/deploy-load dependencies installed.
import assert from "node:assert/strict";
import {createRequire} from "node:module";
import {readFile} from "node:fs/promises";
import {fileURLToPath} from "node:url";
import {chromium} from "playwright-core";
if(process.env.PHARA_LOCAL_SYNTHETIC!=="1")throw Error("Explicit isolated fixture required");
const requireWeb=createRequire(new URL("../../web/package.json",import.meta.url));
const {build}=requireWeb("esbuild");
const css=(await readFile(new URL("../../web/src/app.css",import.meta.url),"utf8"))+"\n"+(await readFile(new URL("../../web/src/visual-board/canvas-prototype.css",import.meta.url),"utf8"));
const fixture=await build({stdin:{contents:`
import {SceneIndex,camera,worldToScreen} from "./visual-board/geometry.js";
import {mountCanvasPrototype} from "./visual-board/canvas-prototype.js";
import {syntheticToolFixture} from "./visual-board/tool-fixture.js";
import {DraftTextAuthority,BoardTextClient} from "./visual-board/collaborative-text.js";
import {mountBoardTextEditor} from "./visual-board/collaborative-text-editor.js";
import {syntheticLiveFixture,liveIDs} from "./visual-board/live-fixture.js";
import {PresentationScene} from "./visual-board/presentation.js";
import {mountPresentationFixture} from "./visual-board/presentation-prototype.js";
import {StructuralBoardClient,BoardFailure} from "./visual-board/structural-client.js";
const id=n=>"10000000-0000-4000-8000-"+n.toString(16).padStart(12,"0"),board=id(1);
const make=(n,kind,x,y,width,height,parentId)=>({id:id(n),boardId:board,kind,parentId,geometry:{x,y,width,height,rotation:0}});
const scene=new SceneIndex(board,[make(2,"frame",-180,-100,300,200),make(3,"frame",30,30,150,120,id(2)),make(4,"sticky",20,20,90,50,id(3)),...Array.from({length:9997},(_,i)=>make(i+10,"shape",1000+i%100*200,1000+Math.floor(i/100)*200,40,30))]);
const hostile='<img src="https://not-allowed.invalid/x" onerror="window.__boardPwned=1">';
const labels=new Map([[id(2),"Outer frame"],[id(3),"Nested frame"],[id(4),hostile]]);
const mounted=mountCanvasPrototype(document.querySelector("#fixture"),scene,{initialCamera:camera(),labels});
window.fixture={mounted,hostile,leaf:id(4),point(n){const o=scene.get(id(n)),s=mounted.snapshot();return worldToScreen(s.camera,s.viewport,{x:o.x+o.width/2,y:o.y+o.height/2});}};
window.fixture.startTools=async()=>{
 const fixture=syntheticToolFixture(),tools=fixture.tools;if(!await tools.refresh())throw Error("synthetic tools load failed");const mounted=mountCanvasPrototype(document.querySelector("#fixture"),tools.board.snapshot().scene,{tools,initialCamera:camera()});
 window.toolFixture={fixture,tools,mounted,screen(x,y){const s=mounted.snapshot();return worldToScreen(s.camera,s.viewport,{x,y});},point(id){const o=tools.board.snapshot().scene.get(id),s=mounted.snapshot();return worldToScreen(s.camera,s.viewport,{x:o.x+o.width/2*Math.cos(o.angle)-o.height/2*Math.sin(o.angle),y:o.y+o.width/2*Math.sin(o.angle)+o.height/2*Math.cos(o.angle)});},linePoint(id){const p=tools.snapshot().presentation,l=p.lines.find(l=>l.line.id===id),s=mounted.snapshot();for(let i=1;i<20;i++){const t=i/20,at=worldToScreen(s.camera,s.viewport,{x:l.from.x+(l.to.x-l.from.x)*t,y:l.from.y+(l.to.y-l.from.y)*t});if(p.hit(s.camera,s.viewport,at)===id)return at;}throw Error("no exposed connector segment");}};
};
window.fixture.startText=async()=>{
 const textBoard=id(9800),object=id(9801),scope=accountId=>({server:"https://visual-board-fixture.test",accountId,spaceId:9,boardId:textBoard,generation:1,objectId:object,kind:"sticky"});let sequence=9810,hold=true,waiters=[];const allowed=new Set([7,8]),authority=new DraftTextAuthority(scope(7),"start ",s=>({view:allowed.has(s.accountId),edit:allowed.has(s.accountId)}),()=>id(sequence++));
 const transport={open:(...args)=>authority.open(...args),read:(...args)=>authority.read(...args),close:(...args)=>authority.close(...args),async submit(...args){if(hold)await new Promise(r=>waiters.push(r));return authority.submit(...args);}};
 const a=new BoardTextClient(scope(7),transport,()=>id(sequence++)),b=new BoardTextClient(scope(8),transport,()=>id(sequence++));if(!await a.connect()||!await b.connect())throw Error("synthetic text join failed");
 const textScene=new SceneIndex(textBoard,[{...make(9801,"sticky",-140,-70,220,140),boardId:textBoard}]);const mounted=mountCanvasPrototype(document.querySelector("#fixture"),textScene,{text:a,initialCamera:camera()});
 const peerHost=document.createElement("div");peerHost.id="text-peer-fixture";Object.assign(peerHost.style,{position:"fixed",left:"8px",bottom:"8px",width:"300px",height:"150px",zIndex:"20"});document.body.append(peerHost);const peerEditor=mountBoardTextEditor(peerHost,b);peerEditor.setVisible(true);
 window.textFixture={a,b,mounted,object,release(){hold=false;for(const done of waiters)done();waiters=[];},revoke(){allowed.delete(7);authority.revokeAccount(7);},point(){const s=mounted.snapshot();return worldToScreen(s.camera,s.viewport,{x:-100,y:-40});},dispose(){mounted.dispose();peerEditor.dispose();b.close();authority.destroy();peerHost.remove();}};
};
window.fixture.startLive=async()=>{
 const fixture=syntheticLiveFixture(),a=fixture.client(7),b=fixture.client(8);if(!await a.connect()||!await b.connect())throw Error("synthetic live join failed");
 const mounted=mountCanvasPrototype(document.querySelector("#fixture"),a.board.snapshot().scene,{live:a,initialCamera:camera()});
 window.liveFixture={fixture,a,b,mounted,ids:liveIDs,point(id,corner=false){const o=a.board.snapshot().scene.get(id),s=mounted.snapshot();return worldToScreen(s.camera,s.viewport,corner?{x:o.x+o.width*Math.cos(o.angle)-o.height*Math.sin(o.angle),y:o.y+o.width*Math.sin(o.angle)+o.height*Math.cos(o.angle)}:{x:o.x+5,y:o.y+5});},cursorPoint(){const s=mounted.snapshot();return worldToScreen(s.camera,s.viewport,{x:20,y:-180});}};
 b.setPresence({x:20,y:-180},[liveIDs.child]);
};
window.fixture.startPresentation=()=>{
 const a=id(900),b=id(901),line=id(902),host=document.querySelector("#fixture"),objects=[make(900,"sticky",-200,-40,100,80),make(901,"shape",100,-40,100,80)];
 const model=new PresentationScene(board,objects,{labels:[{objectId:a,label:hostile,color:"sand"},{objectId:b,label:"Shape",color:"mint"}],lines:[{id:line,from:{anchor:{objectId:a,side:"right"}},to:{anchor:{objectId:b,side:"left"}},color:"sky",arrow:true}]});
 window.presentation={mounted:mountPresentationFixture(host,model),a,b,line};
};
window.fixture.startStructural=async()=>{
 const scope={server:"synthetic-structural",accountId:7,spaceId:9};let meta={id:board,spaceId:9,schema:1,generation:1,revision:1},mode="",release,signal,nextId=500;
 const baseFrame=id(101),baseChild=id(102),baseShape=id(103);
 let objects=[{...make(101,"frame",-240,-140,180,160),revision:1},{...make(102,"sticky",24,25,90,50,baseFrame),revision:1},{...make(103,"shape",220,100,60,40),revision:1}];
 const requests=[],reads=[];
 const checkScope=s=>{if(s.server!==scope.server||s.accountId!==7||s.spaceId!==9)throw Error("wrong synthetic scope");};
 const transport={async read(s,req,abort){checkScope(s);reads.push(req);if(abort.aborted)throw new BoardFailure("network");if(req.board&&(req.board!==board||req.generation!==meta.generation||req.revision!==meta.revision))throw new BoardFailure("conflict");const sorted=objects.filter(o=>!req.after||o.id>req.after).sort((a,b)=>a.id.localeCompare(b.id)),page=sorted.slice(0,req.limit);return {board:{...meta},access:{canComment:true,canEdit:true},objects:structuredClone(page),...(sorted.length>page.length?{nextAfter:page.at(-1).id}:{})};},
 async apply(s,req,abort){checkScope(s);requests.push(structuredClone(req));signal=abort;if(mode==="hold")await new Promise(resolve=>release=resolve);if(mode==="conflict")throw new BoardFailure("conflict");if(mode==="deny")throw new BoardFailure("denied");if(abort.aborted)throw new BoardFailure("network");for(const c of req.operations){const old=objects.find(o=>o.id===c.id);if(c.action==="create"?old!==undefined:old?.revision!==c.expectedRevision)throw new BoardFailure("conflict");objects=objects.filter(o=>o.id!==c.id);objects.push({id:c.id,boardId:board,kind:c.kind,parentId:c.parentId??undefined,geometry:{...c.geometry},revision:c.expectedRevision+1});}meta.revision++;return {opId:req.opId,generation:req.generation,seq:meta.revision,targets:req.operations.map(c=>({id:c.id,revision:c.expectedRevision+1,action:c.action==="create"?"created":"updated"}))};}};
 const client=new StructuralBoardClient(scope,transport,()=>id(nextId++),2);if(!await client.load())throw Error("synthetic snapshot failed");
 const structural=mountCanvasPrototype(document.querySelector("#fixture"),client.snapshot().scene,{client,initialCamera:camera()});
 // Subscribe after mounting: sample the actual DOM in the same notification
 // turn, before requestAnimationFrame can repair stale controls.
 const controls=[],controlState=()=>Array.from(document.querySelectorAll(".visual-board-toolbar button[aria-label^=Create]"),b=>b.disabled);
 client.subscribe(view=>controls.push({status:view.status,disabled:controlState()}));
 window.structural={client,mounted:structural,baseFrame,baseChild,baseShape,requests,reads,controls,controlState,mode(value){mode=value;},release(){mode="";release?.();},aborted:()=>signal?.aborted??false,object(id){return client.snapshot().scene?.get(id);},point(id,dx=5,dy=5){const o=client.snapshot().scene.get(id),s=structural.snapshot();return worldToScreen(s.camera,s.viewport,{x:o.x+dx,y:o.y+dy});}};
};
`,resolveDir:fileURLToPath(new URL("../../web/src/",import.meta.url)),sourcefile:"board-canvas-fixture.ts",loader:"ts"},bundle:true,format:"iife",write:false,platform:"browser"});
const html=`<!doctype html><meta charset="utf-8"><style>${css}\n#fixture{height:650px;margin:20px;}</style><main id="fixture"></main><script src="/fixture.js"></script>`;
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true,args:["--disable-background-networking","--disable-component-update","--disable-sync","--no-proxy-server"]});
try{
 const context=await browser.newContext({viewport:{width:1100,height:740},serviceWorkers:"block"});const blocked=[];
 await context.routeWebSocket("**/*",route=>{blocked.push("websocket");return route.close({code:1008,reason:"Synthetic fixture only"});});
 await context.route("**/*",route=>{const u=new URL(route.request().url());if(u.origin!=="https://visual-board-fixture.test"){blocked.push(u.origin);return route.abort();}if(u.pathname==="/fixture.js")return route.fulfill({contentType:"text/javascript",body:fixture.outputFiles[0].text});if(u.pathname==="/")return route.fulfill({contentType:"text/html",headers:{"content-security-policy":"default-src 'none'; script-src 'self'; style-src 'unsafe-inline'; connect-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"},body:html});return route.abort();});
 const page=await context.newPage();page.setDefaultTimeout(5000);const errors=[];page.on("pageerror",e=>errors.push(e.message));
 await page.goto("https://visual-board-fixture.test/");
 const canvas=page.locator(".visual-board-surface"),mini=page.locator(".visual-board-minimap");
 const snap=()=>page.evaluate(()=>window.fixture.mounted.snapshot());
 const waitPaint=()=>page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))));
 const clickWorld=async(n)=>{const p=await page.evaluate(n=>window.fixture.point(n),n),box=await canvas.boundingBox();await page.mouse.click(box.x+p.x,box.y+p.y);await waitPaint();};
 await page.waitForFunction(()=>window.fixture?.mounted.snapshot().stats.drawn>=3);
 let state=await snap();assert.equal(state.stats.drawn,3);assert.ok(state.stats.tested<300);assert.ok(state.stats.visited<400);
 assert.equal(await canvas.getAttribute("tabindex"),"0");assert.equal(await mini.getAttribute("aria-hidden"),"true");
 assert.ok(await canvas.evaluate(el=>{const d=el.getContext("2d").getImageData(0,0,el.width,el.height).data;return d.some((n,i)=>i%4!==3&&n!==d[i%4]);}),"canvas should contain drawn pixels");
 const miniPixels=()=>mini.evaluate(el=>Array.from(el.getContext("2d").getImageData(0,0,el.width,el.height).data).reduce((a,v,i)=>(a+v*(i%997))%2147483647,0));
 const priorMini=await miniPixels();
 await clickWorld(4);state=await snap();assert.deepEqual(state.selected,[await page.evaluate(()=>window.fixture.leaf)]);
 const panel=page.locator(".visual-board-object-panel");await panel.locator("summary").click();await waitPaint();
 const hostile=await page.evaluate(()=>window.fixture.hostile);const literal=page.getByRole("treeitem",{name:hostile,exact:true});assert.equal(await literal.getAttribute("aria-selected"),"true");assert.equal(await literal.textContent(),hostile);
 assert.equal(await page.locator(".visual-board-prototype img,.visual-board-prototype script").count(),0);assert.equal(await page.evaluate(()=>window.__boardPwned),undefined);
 assert.equal(await page.getByRole("treeitem",{name:"Outer frame",exact:true}).count(),1);assert.equal(await page.getByRole("treeitem",{name:"Nested frame",exact:true}).count(),1);
 await panel.locator("summary").click();await canvas.focus();
 const box=await canvas.boundingBox(),x=box.x+box.width*.55,y=box.y+box.height*.48;
 const before=(await snap()).camera;await page.mouse.move(x,y);await page.mouse.down({button:"middle"});await page.mouse.move(x+92,y+24,{steps:4});
 state=await snap();const middleId=state.pan;assert.ok(Number.isInteger(middleId));assert.ok(await canvas.evaluate((el,p)=>el.hasPointerCapture(p),middleId));
 assert.ok(state.camera.center.x<before.center.x-80);assert.ok(state.camera.center.y<before.center.y-15);
 // Captured pointer can leave the canvas; release there without sticky pan.
 await page.mouse.move(2,2);await page.mouse.up({button:"middle"});await waitPaint();assert.equal((await snap()).pan,undefined);assert.equal(await canvas.evaluate((el,p)=>el.hasPointerCapture(p),middleId),false);
 assert.notEqual(await miniPixels(),priorMini,"minimap should show moved viewport");
 // Restore fit/zoom, then exercise Space+LMB and pointercancel release.
 await page.getByRole("button",{name:"Показать всю доску"}).click();await waitPaint();
 const fitState=await snap();assert.equal(fitState.stats.drawn,10000,"fit all renders every visible object");
 await panel.locator("summary").click();await waitPaint();assert.ok(await panel.locator("button").count()<=80,"accessibility list must stay bounded");await panel.locator("summary").click();
 await canvas.focus();await page.keyboard.down("Space");await page.mouse.move(x,y);await page.mouse.down();await page.mouse.move(x+50,y,{steps:2});
 const spaceId=(await snap()).pan;assert.ok(Number.isInteger(spaceId));assert.ok(await canvas.evaluate((el,p)=>el.hasPointerCapture(p),spaceId));
 await page.keyboard.up("Space");await canvas.evaluate((el,p)=>el.dispatchEvent(new PointerEvent("pointercancel",{pointerId:p})),spaceId);await page.mouse.up();assert.equal((await snap()).pan,undefined);assert.equal(await canvas.evaluate((el,p)=>el.hasPointerCapture(p),spaceId),false);
 // Browser pointer coordinates can be quantized before WheelEvent delivery.
 // At fit-all zoom even a fractional CSS-pixel difference is several world
 // units. Capture the REAL trusted event and its synchronous canvas rect,
 // before the component handler updates camera; don't assert against the
 // earlier fractional command or stale bounding box. Keep stricter precision.
 await page.mouse.move(x,y);await canvas.evaluate(el=>{
   window.fixture.wheelProof=undefined;
   el.addEventListener("wheel",event=>{const rect=el.getBoundingClientRect();window.fixture.wheelProof={trusted:event.isTrusted,clientX:event.clientX,clientY:event.clientY,point:{x:event.clientX-rect.left,y:event.clientY-rect.top},viewport:{width:rect.width,height:rect.height},camera:window.fixture.mounted.snapshot().camera,deltaY:event.deltaY};},{capture:true,once:true});
 });
 await page.mouse.wheel(0,-240);await page.waitForFunction(()=>window.fixture.wheelProof&&window.fixture.mounted.snapshot().camera.scale>window.fixture.wheelProof.camera.scale);await waitPaint();
 const zoomed=await snap(),proof=await page.evaluate(()=>window.fixture.wheelProof);assert.ok(proof.trusted&&proof.deltaY<0);assert.ok(zoomed.camera.scale>proof.camera.scale);
 assert.ok(Math.abs(zoomed.viewport.width-proof.viewport.width)<1e-6&&Math.abs(zoomed.viewport.height-proof.viewport.height)<1e-6,"canvas resized after wheel event");
 const anchored=c=>({x:c.center.x+(proof.point.x-proof.viewport.width/2)/c.scale,y:c.center.y+(proof.point.y-proof.viewport.height/2)/c.scale});
 const anchor=anchored(proof.camera),actual=anchored(zoomed.camera),errorX=Math.abs(actual.x-anchor.x),errorY=Math.abs(actual.y-anchor.y);
 assert.ok(errorX<1e-6&&errorY<1e-6,`actual wheel anchor drift ${errorX},${errorY}; command ${x},${y}; event ${proof.clientX},${proof.clientY}; scales ${proof.camera.scale}->${zoomed.camera.scale}`);
 console.log(`Trusted wheel anchor PASS (error ${errorX.toExponential(2)}, ${errorY.toExponential(2)} world units)`);
 await canvas.focus();const startX=zoomed.camera.center.x;await page.keyboard.press("ArrowRight");await waitPaint();assert.ok((await snap()).camera.center.x>startX);
 await page.keyboard.press("Escape");await waitPaint();assert.deepEqual((await snap()).selected,[]);
 // Full nested tree is independent of viewport, bounded to one page and
 // accessible by roving tree focus/expand/collapse. Center and F zoom selection.
 await panel.locator("summary").click();await waitPaint();const outer=page.getByRole("treeitem",{name:"Outer frame",exact:true}),nested=page.getByRole("treeitem",{name:"Nested frame",exact:true});
 assert.equal(await outer.getAttribute("aria-level"),"1");assert.equal(await nested.getAttribute("aria-level"),"2");assert.equal(await literal.getAttribute("aria-level"),"3");
 await literal.focus();await page.keyboard.press("ArrowLeft");assert.equal(await nested.evaluate(el=>document.activeElement===el),true);await page.keyboard.press("ArrowLeft");assert.equal(await nested.getAttribute("aria-expanded"),"false");assert.equal(await literal.count(),0);await page.keyboard.press("ArrowRight");assert.equal(await nested.getAttribute("aria-expanded"),"true");await page.keyboard.press("ArrowRight");assert.equal(await literal.evaluate(el=>document.activeElement===el),true);await page.keyboard.press("Enter");await waitPaint();assert.deepEqual((await snap()).selected,[await page.evaluate(()=>window.fixture.leaf)]);
 await page.getByRole("button",{name:"Collapse all frames"}).click();assert.equal(await outer.getAttribute("aria-expanded"),"false");assert.equal(await nested.count(),0);await page.getByRole("button",{name:"Expand all frames"}).click();assert.equal(await nested.count(),1);assert.ok(await panel.getByRole("treeitem").count()<=64);
 await page.getByRole("button",{name:"Next tree page"}).click();assert.equal((await snap()).tree.offset,64);assert.ok(await panel.getByRole("treeitem").count()<=64);await page.keyboard.press("End");assert.equal((await snap()).tree.total,10000);assert.ok(await panel.getByRole("treeitem").count()<=64);await page.keyboard.press("Home");assert.equal((await snap()).tree.offset,0);await nested.click();await waitPaint();const centered=await snap();assert.ok(Math.abs(centered.camera.center.x-(-75))<1e-6&&Math.abs(centered.camera.center.y-(-10))<1e-6,"tree selection centers nested frame");
 assert.equal(await page.getByRole("button",{name:"Fit selection"}).isDisabled(),false);await canvas.focus();await page.keyboard.press("f");await waitPaint();const fittedSelection=await snap();assert.ok(fittedSelection.camera.scale>centered.camera.scale);await page.getByRole("button",{name:"Fit selection"}).click();await waitPaint();assert.equal((await snap()).camera.scale,fittedSelection.camera.scale);
 await panel.locator("summary").click();const minimapControl=page.getByRole("button",{name:"Navigate minimap"});const minimapBox=await mini.boundingBox();await page.mouse.click(minimapBox.x+minimapBox.width*.8,minimapBox.y+minimapBox.height*.75);await waitPaint();const miniMoved=await snap();assert.ok(miniMoved.camera.center.x>1000&&miniMoved.camera.center.y>1000);assert.equal(miniMoved.camera.scale,fittedSelection.camera.scale);
 await minimapControl.focus();await page.keyboard.press("ArrowRight");await waitPaint();assert.ok((await snap()).camera.center.x>miniMoved.camera.center.x);
 // Persistent hand tool uses captured LMB, V restores selection mode; existing
 // middle/Space drags and actual wheel anchor assertions remain intact.
 await canvas.focus();await page.keyboard.press("h");assert.equal((await snap()).hand,true);const handBefore=await snap();await page.mouse.move(x,y);await page.mouse.down();await page.mouse.move(x+48,y+24,{steps:2});assert.ok(Number.isInteger((await snap()).pan));await page.mouse.up();await waitPaint();const handAfter=await snap();assert.ok(Math.abs((handBefore.camera.center.x-handAfter.camera.center.x)*handBefore.camera.scale-48)<1);await page.keyboard.press("v");assert.equal((await snap()).hand,false);
 console.log("Visual board nested tree/accessibility/minimap navigation/hand tool PASS");
 // Dispose with an actual capture still active. The detached surface must no
 // longer capture, and observer/listeners/root must be removed.
 await page.mouse.move(x,y);await page.mouse.down({button:"middle"});await page.mouse.move(x+10,y);const unmountId=(await snap()).pan;assert.ok(Number.isInteger(unmountId));
 const released=await canvas.evaluate((el,p)=>{window.fixture.mounted.dispose();return !el.isConnected&&!el.hasPointerCapture(p);},unmountId);assert.ok(released);await page.mouse.up({button:"middle"});assert.equal(await page.locator(".visual-board-prototype").count(),0);
 console.log("Visual board synthetic Canvas2D interaction/culling/accessibility/capture PASS");
 // A separate small scene exercises the typed client and actual Canvas2D
 // interaction without any production route, network or real account data.
 await page.evaluate(()=>window.fixture.startStructural());
 const editing=page.locator(".visual-board-surface");await page.waitForFunction(()=>window.structural?.mounted.snapshot().stats.drawn===3);
 assert.equal(await page.evaluate(()=>window.structural.reads.length),2,"snapshot must page before indexing");
 const editPoint=async(id)=>{const p=await page.evaluate(id=>window.structural.point(id),id),r=await editing.boundingBox();return {x:r.x+p.x,y:r.y+p.y};};
 const baseFrame=await page.evaluate(()=>window.structural.baseFrame),baseChild=await page.evaluate(()=>window.structural.baseChild),baseShape=await page.evaluate(()=>window.structural.baseShape);
 const startChild=await page.evaluate(id=>window.structural.object(id),baseChild);
 await page.evaluate(()=>window.structural.mode("hold"));let p=await editPoint(baseFrame);await page.mouse.move(p.x,p.y);await page.mouse.down();await page.mouse.move(p.x+80,p.y+35,{steps:4});await waitPaint();
 assert.ok(Number.isInteger(await page.evaluate(()=>window.structural.mounted.snapshot().drag)),"selected frame drag captured");assert.equal(await page.evaluate(()=>window.structural.requests.length),0,"preview cannot write before pointerup");
 await page.mouse.up();await page.waitForFunction(()=>window.structural.client.snapshot().status==="pending");
 assert.deepEqual(await page.evaluate(()=>window.structural.controls.at(-1)),{status:"pending",disabled:[true,true,true]});
 const optimistic=await page.evaluate(id=>window.structural.object(id),baseChild);assert.ok(Math.abs(optimistic.x-startChild.x-80)<1&&Math.abs(optimistic.y-startChild.y-35)<1);
 const command=await page.evaluate(()=>window.structural.requests[0]);assert.equal(command.operations.length,1);assert.equal(command.operations[0].id,baseFrame);assert.equal(command.operations[0].expectedRevision,1);assert.equal(command.baseSeq,1);
 await page.evaluate(()=>window.structural.release());await page.waitForFunction(()=>window.structural.client.snapshot().status==="ready");assert.equal(await page.evaluate(()=>window.structural.client.snapshot().board.revision),2);
 const childVersion=await page.evaluate(id=>window.structural.client.snapshot().objects.find(o=>o.id===id).revision,baseChild);assert.equal(childVersion,1,"moving parent must not mutate child version");
 // Cancel an actual captured object drag; no structural request should fire.
 p=await editPoint(baseShape);await page.mouse.move(p.x,p.y);await page.mouse.down();await page.mouse.move(p.x+20,p.y+10);const cancelId=await page.evaluate(()=>window.structural.mounted.snapshot().drag);assert.ok(Number.isInteger(cancelId));
 await editing.evaluate((el,p)=>el.dispatchEvent(new PointerEvent("pointercancel",{pointerId:p})),cancelId);await page.mouse.up();assert.equal(await page.evaluate(()=>window.structural.requests.length),1);assert.equal(await editing.evaluate((el,p)=>el.hasPointerCapture(p),cancelId),false);
 // Create frame, then sticky nested under its selected frame, then root shape.
 for(const name of ["Create frame","Create sticky","Create shape"]){await page.getByRole("button",{name,exact:true}).click();await page.waitForFunction(()=>window.structural.client.snapshot().status==="ready");await waitPaint();}
 const creations=await page.evaluate(()=>window.structural.requests.slice(1));assert.deepEqual(creations.map(r=>r.operations[0].kind),["frame","sticky","shape"]);assert.equal(creations[1].operations[0].parentId,creations[0].operations[0].id);assert.equal(creations[2].operations[0].parentId,undefined);assert.equal(await page.evaluate(()=>window.structural.client.snapshot().objects.length),6);
 // Actual geometry undo button and keyboard redo; creation is a history barrier.
 assert.equal(await page.getByRole("button",{name:"Undo geometry edit"}).isDisabled(),true);
 const preHistory=await page.evaluate(id=>window.structural.object(id),baseShape);p=await editPoint(baseShape);await page.mouse.move(p.x,p.y);await page.mouse.down();await page.mouse.move(p.x+30,p.y+15);await page.mouse.up();await page.waitForFunction(()=>window.structural.client.canUndo);
 const postHistory=await page.evaluate(id=>window.structural.object(id),baseShape);assert.ok(Math.abs(postHistory.x-preHistory.x-30)<1);await page.getByRole("button",{name:"Undo geometry edit"}).click();await page.waitForFunction(()=>window.structural.client.canRedo);const undone=await page.evaluate(id=>window.structural.object(id),baseShape);assert.equal(undone.x,preHistory.x);assert.equal(undone.y,preHistory.y);
 await editing.focus();await page.keyboard.press("Control+Shift+z");await page.waitForFunction(()=>window.structural.client.canUndo&&!window.structural.client.canRedo);const redone=await page.evaluate(id=>window.structural.object(id),baseShape);assert.equal(redone.x,postHistory.x);assert.equal(redone.y,postHistory.y);
 // Definite conflict restores the prior geometry and disables edits until refresh.
 const beforeConflict=await page.evaluate(id=>window.structural.object(id),baseShape);await page.evaluate(()=>window.structural.mode("conflict"));p=await editPoint(baseShape);await page.mouse.move(p.x,p.y);await page.mouse.down();await page.mouse.move(p.x+40,p.y+20);await page.mouse.up();await page.waitForFunction(()=>window.structural.client.snapshot().status==="conflict");
 assert.deepEqual(await page.evaluate(()=>window.structural.controls.at(-1)),{status:"conflict",disabled:[true,true,true]});
 const rolledBack=await page.evaluate(id=>window.structural.object(id),baseShape);assert.equal(rolledBack.x,beforeConflict.x);assert.equal(rolledBack.y,beforeConflict.y);assert.equal(await page.getByRole("button",{name:"Create shape"}).isDisabled(),true);
 await page.evaluate(()=>window.structural.mode(""));await page.getByRole("button",{name:"Refresh board"}).click();await page.waitForFunction(()=>window.structural.client.snapshot().status==="ready");
 assert.deepEqual(await page.evaluate(()=>window.structural.controls.at(-1)),{status:"ready",disabled:[false,false,false]});
 // Revoke while an optimistic creation is awaiting its acknowledgement.
 await page.evaluate(()=>window.structural.mode("hold"));await page.getByRole("button",{name:"Create shape"}).click();await page.waitForFunction(()=>window.structural.client.snapshot().status==="pending");
 await page.evaluate(()=>{window.structural.client.revoke();window.structural.release();});await waitPaint();assert.equal(await page.evaluate(()=>window.structural.aborted()),true);assert.equal(await page.evaluate(()=>window.structural.client.snapshot().status),"revoked");assert.equal(await page.evaluate(()=>window.structural.client.snapshot().objects.length),0);assert.equal(await page.evaluate(()=>window.structural.mounted.snapshot().stats.drawn),0);
 assert.deepEqual(await page.evaluate(()=>window.structural.controls.at(-1)),{status:"revoked",disabled:[true,true,true]});
 await page.evaluate(()=>window.structural.mounted.dispose());assert.equal(await page.locator(".visual-board-prototype").count(),0);
 console.log("Visual board synthetic structural client paging/create/frame drag/receipt/rollback/revoke PASS");
 await page.evaluate(()=>window.fixture.startPresentation());
 const presentation=page.locator(".visual-board-presentation-fixture");
 const presentationCanvas=presentation.locator("canvas");const position=async(x,y)=>{const box=await presentationCanvas.boundingBox();await page.mouse.click(box.x+x*box.width/800,box.y+y*box.height/480);};
 await position(250,240);const a=await page.evaluate(()=>window.presentation.a);assert.equal(await page.evaluate(()=>window.presentation.mounted.snapshot().selected),a);
 const label=page.getByRole("textbox",{name:"Object label"});assert.equal(await label.inputValue(),hostile);await label.fill("<b>literal</b>");await page.getByRole("combobox",{name:"Object color"}).selectOption("rose");await page.getByRole("button",{name:"Apply presentation"}).click();
 assert.deepEqual(await page.evaluate(()=>window.presentation.mounted.snapshot().data.labels.find(l=>l.objectId===window.presentation.a)),{objectId:a,label:"<b>literal</b>",color:"rose"});
 const linePixel=()=>presentationCanvas.evaluate(el=>Array.from(el.getContext("2d").getImageData(400,240,1,1).data));
 assert.deepEqual(await linePixel(),[165,217,255,255],"actual sky connector pixel");
 await position(400,240);assert.equal(await page.evaluate(()=>window.presentation.mounted.snapshot().selected),await page.evaluate(()=>window.presentation.line));assert.equal(await label.isDisabled(),true);
 await page.getByRole("combobox",{name:"Object color"}).selectOption("sand");await page.getByRole("button",{name:"Apply presentation"}).click();assert.equal(await page.evaluate(()=>window.presentation.mounted.snapshot().data.lines[0].color),"sand");assert.deepEqual(await linePixel(),[255,229,156,255],"actual edited connector pixel");
 assert.equal(await presentation.locator("img,script,b").count(),0);assert.equal(await page.evaluate(()=>window.__boardPwned),undefined);
 await page.evaluate(()=>window.presentation.mounted.dispose());assert.equal(await presentation.count(),0);
 console.log("Visual board synthetic presentation literal label/color/connector selection PASS");
 await page.evaluate(()=>window.fixture.startLive());const liveCanvas=page.locator(".visual-board-surface");await page.waitForFunction(()=>window.liveFixture.mounted.snapshot().stats.drawn===3&&window.liveFixture.a.snapshot().peers.some(p=>p.accountId===8&&p.cursor?.x===20));await waitPaint();
 const cursorPoint=await page.evaluate(()=>window.liveFixture.cursorPoint());assert.ok(await liveCanvas.evaluate((el,p)=>{const rect=el.getBoundingClientRect(),data=el.getContext("2d").getImageData(Math.floor(p.x*el.width/rect.width),Math.floor(p.y*el.height/rect.height),20,20).data;return Array.from({length:data.length/4},(_,i)=>data.slice(i*4,i*4+3)).some(c=>c[0]===202&&c[1]===164&&c[2]===255);},cursorPoint),"actual peer cursor pixels");
 const livePoint=async(id,corner=false)=>{const p=await page.evaluate(({id,corner})=>window.liveFixture.point(id,corner),{id,corner}),r=await liveCanvas.boundingBox();return {x:r.x+p.x,y:r.y+p.y};};
 const liveFrame=await page.evaluate(()=>window.liveFixture.ids.frame),liveChild=await page.evaluate(()=>window.liveFixture.ids.child);
 assert.equal(await page.evaluate(()=>window.liveFixture.b.beginTransform([window.liveFixture.ids.child])),true);
 let q=await livePoint(liveFrame);await page.mouse.move(q.x,q.y);await page.mouse.down();await page.waitForFunction(()=>window.liveFixture.mounted.snapshot().drag===undefined&&window.liveFixture.a.snapshot().lease==="none");await page.mouse.up();assert.equal(await page.evaluate(()=>window.liveFixture.fixture.commits()),0);
 await page.evaluate(()=>window.liveFixture.b.cancelTransform());await page.waitForFunction(()=>window.liveFixture.fixture.calls.some(c=>c.accountId===8&&c.command.action==="release"));
 const startLiveChild=await page.evaluate(()=>window.liveFixture.a.board.snapshot().scene.get(window.liveFixture.ids.child));await page.evaluate(()=>window.liveFixture.fixture.loseNextAck());q=await livePoint(liveFrame);await page.mouse.move(q.x,q.y);await page.mouse.down();await page.waitForFunction(()=>window.liveFixture.a.snapshot().lease==="held");await page.mouse.move(q.x+70,q.y+30,{steps:4});await page.mouse.up();await page.waitForFunction(()=>window.liveFixture.a.board.snapshot().status==="uncertain");assert.equal(await page.evaluate(()=>window.liveFixture.fixture.commits()),1);
 await page.getByRole("button",{name:"Retry board operation"}).click();await page.waitForFunction(()=>window.liveFixture.a.board.snapshot().status==="ready");await waitPaint();assert.equal(await page.evaluate(()=>window.liveFixture.fixture.commits()),1);const movedLiveChild=await page.evaluate(()=>window.liveFixture.a.board.snapshot().scene.get(window.liveFixture.ids.child));assert.ok(Math.abs(movedLiveChild.x-startLiveChild.x-70)<1&&Math.abs(movedLiveChild.y-startLiveChild.y-30)<1);
 const liveWrites=await page.evaluate(()=>window.liveFixture.fixture.calls.filter(c=>c.command.action==="apply").map(c=>c.command));assert.equal(liveWrites.length,2);assert.ok(liveWrites[0].fence>0);assert.equal(liveWrites[1].fence,0);assert.deepEqual(liveWrites[0].operation,liveWrites[1].operation);
 const oldSize=await page.evaluate(()=>window.liveFixture.a.board.snapshot().scene.get(window.liveFixture.ids.frame));q=await livePoint(liveFrame,true);await page.mouse.move(q.x,q.y);await page.mouse.down();await page.waitForFunction(()=>window.liveFixture.a.snapshot().lease==="held");await page.mouse.move(q.x+30,q.y+20,{steps:3});await page.mouse.up();await page.waitForFunction(()=>window.liveFixture.fixture.commits()===2&&window.liveFixture.a.board.snapshot().status==="ready"&&window.liveFixture.a.snapshot().lease==="none");await waitPaint();const size=await page.evaluate(()=>window.liveFixture.a.board.snapshot().scene.get(window.liveFixture.ids.frame));assert.ok(Math.abs(size.width-oldSize.width-30)<1&&Math.abs(size.height-oldSize.height-20)<1);assert.equal(await page.evaluate(()=>window.liveFixture.a.board.snapshot().scene.get(window.liveFixture.ids.child).x),movedLiveChild.x);
 q=await livePoint(liveFrame);await page.mouse.move(q.x,q.y);await page.mouse.down();await page.waitForFunction(()=>window.liveFixture.a.snapshot().lease==="held");const pointer=await page.evaluate(()=>window.liveFixture.mounted.snapshot().drag);await page.evaluate(()=>window.liveFixture.fixture.revoke(7));await page.waitForFunction(()=>window.liveFixture.a.snapshot().status==="revoked");await waitPaint();assert.equal(await liveCanvas.evaluate((el,p)=>el.hasPointerCapture(p),pointer),false);await page.mouse.up();assert.equal(await page.evaluate(()=>window.liveFixture.fixture.commits()),2);assert.equal(await page.evaluate(()=>window.liveFixture.mounted.snapshot().stats.drawn),0);assert.deepEqual(await page.evaluate(()=>window.liveFixture.a.snapshot().peers),[]);
 await page.evaluate(()=>{window.liveFixture.mounted.dispose();window.liveFixture.b.revoke();});assert.equal(await page.locator(".visual-board-prototype").count(),0);
 console.log("Visual board synthetic live peer cursor/lease move/resize/retry/revoke PASS");
 // Actual plain-text UI on a selected sticky with a second independently
 // authorized synthetic peer. Hold both outgoing updates before merging.
 await page.evaluate(()=>window.fixture.startText());const textCanvas=page.locator(".visual-board-surface");await page.waitForFunction(()=>window.textFixture.mounted.snapshot().stats.drawn===1);const textPoint=await page.evaluate(()=>window.textFixture.point()),textBox=await textCanvas.boundingBox();await page.mouse.click(textBox.x+textPoint.x,textBox.y+textPoint.y);const editorA=page.locator(".visual-board-prototype .visual-board-text-editor"),editorB=page.locator("#text-peer-fixture .visual-board-text-editor"),fieldA=editorA.getByRole("textbox",{name:"Board object text"}),fieldB=editorB.getByRole("textbox",{name:"Board object text"});await fieldA.waitFor({state:"visible"});assert.equal(await fieldA.inputValue(),"start ");assert.equal(await fieldB.inputValue(),"start ");
 await fieldA.fill("start Alpha");await fieldB.fill("start Beta");await page.waitForFunction(()=>window.textFixture.a.snapshot().pending===1&&window.textFixture.b.snapshot().pending===1);await page.evaluate(()=>window.textFixture.release());await page.waitForFunction(()=>{const a=window.textFixture.a.snapshot(),b=window.textFixture.b.snapshot();return !a.pending&&!b.pending&&a.value===b.value&&a.value.includes("Alpha")&&a.value.includes("Beta");});assert.equal(await fieldA.inputValue(),await fieldB.inputValue());
 await editorA.getByRole("button",{name:"Undo my edit"}).click();await page.waitForFunction(()=>window.textFixture.a.snapshot().value==="start Beta"&&window.textFixture.b.snapshot().value==="start Beta");assert.equal(await fieldA.inputValue(),"start Beta");assert.equal(await fieldB.inputValue(),"start Beta");await fieldB.fill("start Beta "+hostile);await page.waitForFunction(()=>window.textFixture.a.snapshot().value.includes("<img")&&window.textFixture.a.snapshot().value===window.textFixture.b.snapshot().value);assert.equal(await page.locator(".visual-board-text-editor img,.visual-board-text-editor script").count(),0);assert.equal(await page.evaluate(()=>window.__boardPwned),undefined);
 await page.evaluate(()=>window.textFixture.revoke());await page.waitForFunction(()=>window.textFixture.a.snapshot().status==="revoked");assert.equal(await editorA.isHidden(),true);
 // The revoked textarea intentionally leaves the accessibility tree. Inspect its
 // still-mounted DOM directly to prove the private value was actually erased,
 // not merely hidden, while the independent authorized peer stays available.
 const revokedField=editorA.locator("textarea[aria-label='Board object text']");assert.equal(await revokedField.count(),1);assert.equal(await revokedField.isDisabled(),true);assert.equal(await revokedField.inputValue(),"");assert.equal(await fieldA.count(),0);assert.equal(await editorB.isVisible(),true);await page.evaluate(()=>window.textFixture.dispose());assert.equal(await page.locator(".visual-board-text-editor").count(),0);
 console.log("Visual board synthetic collaborative Y.Text two-peer UI/own undo/literal/revoke PASS");
 await page.evaluate(()=>window.fixture.startTools());const toolsCanvas=page.locator(".visual-board-surface");await waitPaint();const toolClick=async(p)=>{const box=await toolsCanvas.boundingBox();await page.mouse.click(box.x+p.x,box.y+p.y);};const ready=()=>page.waitForFunction(()=>window.toolFixture.tools.snapshot().status==="ready"&&window.toolFixture.tools.canEdit);const created=async(name,x,y,kind)=>{const count=await page.evaluate(()=>window.toolFixture.tools.board.snapshot().objects.length);await page.getByRole("button",{name,exact:true}).click();await toolClick(await page.evaluate(({x,y})=>window.toolFixture.screen(x,y),{x,y}));await page.waitForFunction(n=>window.toolFixture.tools.board.snapshot().objects.length===n+1,count);await ready();await waitPaint();const o=await page.evaluate(()=>window.toolFixture.tools.board.snapshot().objects.at(-1));assert.equal(o.kind,kind);return o.id;};
 const frameTool=await created("Frame tool",-200,-110,"frame"),stickyTool=await created("Sticky tool",-180,-95,"sticky"),textTool=await created("Text tool",110,-110,"text"),shapeTool=await created("Rectangle tool",220,110,"shape");assert.equal(await page.evaluate(id=>window.toolFixture.tools.board.snapshot().scene.get(id).parentId,stickyTool),frameTool);
 const selectToolObject=async(id)=>{await toolClick(await page.evaluate(id=>window.toolFixture.point(id),id));await waitPaint();};await selectToolObject(textTool);await page.keyboard.down("Shift");await selectToolObject(shapeTool);await page.keyboard.up("Shift");assert.equal((await page.evaluate(()=>window.toolFixture.mounted.snapshot().selected)).length,2);await page.getByRole("button",{name:"Group selection"}).click();await page.waitForFunction(()=>window.toolFixture.tools.board.snapshot().objects.some(o=>o.kind==="group"));await ready();await waitPaint();const groupTool=await page.evaluate(()=>window.toolFixture.tools.board.snapshot().objects.find(o=>o.kind==="group").id);assert.equal(await page.evaluate(id=>window.toolFixture.tools.board.snapshot().scene.get(id).parentId,shapeTool),groupTool);
 await selectToolObject(shapeTool);await page.getByRole("spinbutton",{name:"Object width"}).fill("110");await page.getByRole("spinbutton",{name:"Object height"}).fill("70");await page.getByRole("spinbutton",{name:"Object rotation"}).fill("30");await page.getByRole("button",{name:"Apply geometry"}).click();await page.waitForFunction(id=>window.toolFixture.tools.board.snapshot().objects.find(o=>o.id===id).geometry.rotation===30,shapeTool);await ready();
 await selectToolObject(stickyTool);await page.getByRole("combobox",{name:"Object color"}).selectOption("rose");await page.waitForFunction(id=>window.toolFixture.tools.snapshot().presentation?.style(id)?.color==="rose",stickyTool);await ready();await page.getByRole("button",{name:"Connector tool"}).click();await selectToolObject(stickyTool);await selectToolObject(shapeTool);await page.waitForFunction(()=>window.toolFixture.tools.snapshot().page?.lines.length===1);await ready();await waitPaint();const newLine=await page.evaluate(()=>window.toolFixture.tools.snapshot().page.lines[0]);assert.equal(newLine.from.anchor.objectId,stickyTool);assert.equal(newLine.to.anchor.objectId,shapeTool);
 await page.getByRole("combobox",{name:"Object color"}).selectOption("mint");await page.waitForFunction(()=>window.toolFixture.tools.snapshot().page?.lines[0].color==="mint");await ready();
 // Explicit SVG download from committed native-only board and frame scope.
 const [svgDownload]=await Promise.all([page.waitForEvent("download"),page.getByRole("button",{name:"Export board SVG",exact:true}).click()]);assert.equal(svgDownload.suggestedFilename(),"board.svg");const exported=await readFile(await svgDownload.path(),"utf8");assert.ok(exported.includes("<svg ")&&exported.includes("#adf0cc"));assert.equal(exported.includes(newLine.id),false);assert.equal(exported.includes("<script"),false);
 await toolClick(await page.evaluate(id=>{const o=window.toolFixture.tools.board.snapshot().scene.get(id);return window.toolFixture.screen(o.x+5,o.y+5);},frameTool));await waitPaint();assert.deepEqual(await page.evaluate(()=>window.toolFixture.mounted.snapshot().selected),[frameTool]);const [frameDownload]=await Promise.all([page.waitForEvent("download"),page.getByRole("button",{name:"Export selected frame SVG",exact:true}).click()]);assert.equal(frameDownload.suggestedFilename(),"board-frame.svg");const serializedFrame=await readFile(await frameDownload.path(),"utf8");assert.equal(serializedFrame.includes(">shape<"),false);assert.equal(serializedFrame.includes("<path "),false);assert.equal(serializedFrame.includes("#ffc2d2"),true);assert.equal(await page.evaluate(data=>{const doc=new DOMParser().parseFromString(data,"image/svg+xml");return doc.querySelectorAll("parsererror,script,foreignObject,image,a,[href]").length;},exported),0);
 await selectToolObject(stickyTool);const beforeDelete=await page.evaluate(()=>window.toolFixture.fixture.commits());await page.getByRole("button",{name:"Delete selection"}).click();await page.waitForFunction(()=>window.toolFixture.tools.snapshot().message?.includes("Delete attached connectors"));assert.equal(await page.evaluate(()=>window.toolFixture.fixture.commits()),beforeDelete);
 await toolClick(await page.evaluate(id=>window.toolFixture.linePoint(id),newLine.id));await waitPaint();assert.equal(await page.evaluate(()=>window.toolFixture.mounted.snapshot().selectedLine),newLine.id);await page.getByRole("button",{name:"Delete selection"}).click();await page.waitForFunction(()=>window.toolFixture.tools.snapshot().page?.lines.length===0);await ready();await selectToolObject(stickyTool);await page.getByRole("button",{name:"Delete selection"}).click();await page.waitForFunction(id=>!window.toolFixture.tools.board.snapshot().scene?.get(id),stickyTool);await ready();assert.equal(await page.evaluate(()=>window.toolFixture.tools.snapshot().page.labels.length),0);
 await selectToolObject(shapeTool);const beforeDuplicate=await page.evaluate(()=>window.toolFixture.tools.board.snapshot().objects.length);await page.getByRole("button",{name:"Duplicate selection"}).click();await page.waitForFunction(n=>window.toolFixture.tools.board.snapshot().objects.length===n+1,beforeDuplicate);await ready();const duplicate=await page.evaluate(()=>window.toolFixture.tools.board.snapshot().objects.at(-1));assert.equal(duplicate.parentId,groupTool);assert.equal(duplicate.geometry.width,110);assert.equal(duplicate.geometry.rotation,30);await page.evaluate(()=>window.toolFixture.mounted.dispose());assert.equal(await page.locator(".visual-board-prototype").count(),0);
 assert.deepEqual(blocked,[]);assert.deepEqual(errors,[]);console.log("Visual board synthetic tool palette creation/group/connector/properties/delete/duplicate PASS");await context.close();
}finally{await browser.close();}
