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
const id=n=>"10000000-0000-4000-8000-"+n.toString(16).padStart(12,"0"),board=id(1);
const make=(n,kind,x,y,width,height,parentId)=>({id:id(n),boardId:board,kind,parentId,geometry:{x,y,width,height,rotation:0}});
const scene=new SceneIndex(board,[make(2,"frame",-180,-100,300,200),make(3,"frame",30,30,150,120,id(2)),make(4,"sticky",20,20,90,50,id(3)),...Array.from({length:9997},(_,i)=>make(i+10,"shape",1000+i%100*200,1000+Math.floor(i/100)*200,40,30))]);
const hostile='<img src="https://not-allowed.invalid/x" onerror="window.__boardPwned=1">';
const labels=new Map([[id(2),"Outer frame"],[id(3),"Nested frame"],[id(4),hostile]]);
const mounted=mountCanvasPrototype(document.querySelector("#fixture"),scene,{initialCamera:camera(),labels});
window.fixture={mounted,hostile,leaf:id(4),point(n){const o=scene.get(id(n)),s=mounted.snapshot();return worldToScreen(s.camera,s.viewport,{x:o.x+o.width/2,y:o.y+o.height/2});}};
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
 const hostile=await page.evaluate(()=>window.fixture.hostile);const literal=page.getByRole("button",{name:hostile,exact:true});assert.equal(await literal.getAttribute("aria-pressed"),"true");assert.equal(await literal.textContent(),hostile);
 assert.equal(await page.locator(".visual-board-prototype img,.visual-board-prototype script").count(),0);assert.equal(await page.evaluate(()=>window.__boardPwned),undefined);
 assert.equal(await page.getByRole("button",{name:"Outer frame",exact:true}).count(),1);assert.equal(await page.getByRole("button",{name:"Nested frame",exact:true}).count(),1);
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
 // Dispose with an actual capture still active. The detached surface must no
 // longer capture, and observer/listeners/root must be removed.
 await page.mouse.move(x,y);await page.mouse.down({button:"middle"});await page.mouse.move(x+10,y);const unmountId=(await snap()).pan;assert.ok(Number.isInteger(unmountId));
 const released=await canvas.evaluate((el,p)=>{window.fixture.mounted.dispose();return !el.isConnected&&!el.hasPointerCapture(p);},unmountId);assert.ok(released);await page.mouse.up({button:"middle"});assert.equal(await page.locator(".visual-board-prototype").count(),0);
 assert.deepEqual(blocked,[]);assert.deepEqual(errors,[]);console.log("Visual board synthetic Canvas2D interaction/culling/accessibility/capture PASS");await context.close();
}finally{await browser.close();}
