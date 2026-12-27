import {test} from "node:test";
import assert from "node:assert/strict";
import {performance} from "node:perf_hooks";
// Node 24 supports this pure erasable TS model directly; no package or renderer.
import {camera,worldToScreen,screenToWorld,panCamera,zoomCamera,wheelZoom,viewportBounds,intersects,fitCamera,buildOverview,SceneIndex,interaction,pointerStart,pointerMove,pointerEnd,selectRectangle,MAX_COORDINATE,MAX_OBJECTS,MAX_DEPTH,MIN_SCALE,MAX_SCALE} from "./src/visual-board/geometry.ts";
const id=n=>`10000000-0000-4000-8000-${n.toString(16).padStart(12,"0")}`;
const board=id(1),viewport={width:1000,height:700};
const object=(n,kind="shape",g={},parentId)=>({id:id(n),boardId:board,kind,parentId,geometry:{x:0,y:0,width:40,height:30,rotation:0,...g}});
const near=(a,b,tolerance=1e-7)=>{assert.ok(Math.abs(a.x-b.x)<=tolerance,`x ${a.x} != ${b.x}`);assert.ok(Math.abs(a.y-b.y)<=tolerance,`y ${a.y} != ${b.y}`);};

test("logical camera round trips large positive/negative world coordinates; wheel zoom is cursor anchored",()=>{
  let c=camera({x:-1900000,y:5000000},.8);
  const world={x:-1900040.25,y:5000000.5};near(screenToWorld(c,viewport,worldToScreen(c,viewport,world)),world);
  const cursor={x:821.5,y:91.25},anchor=screenToWorld(c,viewport,cursor);
  for(const [delta,mode] of [[-120,0],[4,1],[-1,2],[100,0],[-1000,0]]){c=wheelZoom(c,viewport,cursor,delta,mode);near(screenToWorld(c,viewport,cursor),anchor,2e-6);}
  assert.equal(zoomCamera(c,viewport,cursor,100).scale,MAX_SCALE);assert.equal(zoomCamera(c,viewport,cursor,.0001).scale,MIN_SCALE);
  near(panCamera(camera({x:10,y:20},2),{x:80,y:-40}).center,{x:-30,y:40});
  assert.equal(panCamera(camera({x:MAX_COORDINATE,y:0}),{x:-1e8,y:0}).center.x,MAX_COORDINATE);
  assert.throws(()=>camera({x:NaN,y:0}));assert.throws(()=>wheelZoom(c,viewport,cursor,Infinity));assert.throws(()=>viewportBounds(c,viewport,-1));
  assert.throws(()=>worldToScreen(camera({x:0,y:0},MAX_SCALE),viewport,{x:Number.MAX_VALUE,y:0}));assert.throws(()=>screenToWorld(camera({x:0,y:0},MIN_SCALE),viewport,{x:Number.MAX_VALUE,y:0}));
});

test("nested frame rotation/translation, stable traversal and child outside frame culling",()=>{
  const frame=object(2,"frame",{x:1000,y:-800,width:150,height:150,rotation:90});
  const group=object(3,"group",{x:20,y:10,width:60,height:60,rotation:-90},frame.id);
  const leaf=object(4,"sticky",{x:400,y:50,width:10,height:20},group.id); // intentionally outside parent
  const sibling=object(5,"text",{x:20,y:10},frame.id);
  const scene=new SceneIndex(board,[leaf,group,frame,sibling]);
  assert.deepEqual(scene.rootIDs(),[frame.id]);assert.deepEqual(scene.childIDs(frame.id),[group.id,sibling.id]);assert.deepEqual(scene.descendants(frame.id),[group.id,leaf.id,sibling.id]);
  near(scene.get(group.id),{x:990,y:-780});near(scene.get(leaf.id),{x:1390,y:-730});
  const visible=scene.visible(camera({x:1395,y:-720},2),{width:80,height:80},0).items.map(o=>o.id);
  assert.deepEqual(visible,[leaf.id],"off-screen parent must not hide a visible descendant");
  const moved={...frame,geometry:{...frame.geometry,x:1300,y:-1000}};
  const movedScene=new SceneIndex(board,[leaf,group,moved,sibling]);near(movedScene.get(leaf.id),{x:1690,y:-930});near(scene.get(leaf.id),{x:1390,y:-730});
  frame.geometry.x=-9000;near(scene.get(frame.id),{x:1000,y:-800});
});

test("hit test uses topmost order and exact inverse transform instead of bounding-box false hits",()=>{
  const a=object(2,"shape",{x:0,y:0,width:100,height:20,rotation:45});
  const b=object(3,"sticky",{x:0,y:0,width:10,height:10});
  const scene=new SceneIndex(board,[a,b]),c=camera();
  const point=p=>worldToScreen(c,viewport,p);
  assert.equal(scene.hit(c,viewport,point({x:4,y:4})).id,b.id);
  assert.equal(scene.hit(c,viewport,point({x:30,y:35})).id,a.id);
  assert.equal(scene.hit(c,viewport,point({x:65,y:5})),undefined);
  assert.equal(scene.hit(c,viewport,point({x:101,y:101})),undefined);
  assert.equal(scene.hit(c,viewport,point({x:11,y:3}),2).id,b.id);
});

test("MMB and Space+LMB pan, regular LMB selection and Shift toggle use one captured pointer",()=>{
  const a=object(2,"shape",{x:0,y:0}),b=object(3,"sticky",{x:100,y:0});
  const scene=new SceneIndex(board,[a,b]);let state=interaction(camera());
  const event=(world,overrides={})=>({pointerId:1,button:0,point:worldToScreen(state.camera,viewport,world),space:false,shift:false,...overrides});
  state=pointerStart(state,scene,viewport,event({x:10,y:10}));assert.deepEqual(state.selected,[a.id]);assert.equal(state.pan,undefined);
  state=pointerStart(state,scene,viewport,event({x:110,y:10},{shift:true}));assert.deepEqual(state.selected,[a.id,b.id]);
  state=pointerStart(state,scene,viewport,event({x:10,y:10},{shift:true}));assert.deepEqual(state.selected,[b.id]);
  const old=state;assert.equal(pointerStart(state,scene,viewport,event({x:10,y:10},{textEntry:true,space:true})),old);assert.equal(pointerStart(state,scene,viewport,event({x:10,y:10},{button:2})),old);
  let p=event({x:0,y:0},{button:1});state=pointerStart(state,scene,viewport,p);assert.equal(state.pan.pointerId,1);
  assert.equal(pointerMove(state,2,{x:900,y:900}),state);assert.equal(pointerEnd(state,2),state);
  state=pointerMove(state,1,{x:p.point.x+80,y:p.point.y-40});near(state.camera.center,{x:-80,y:40});assert.deepEqual(state.selected,[b.id]);
  state=pointerEnd(state,1);assert.equal(state.pan,undefined);
  p=event({x:0,y:0},{space:true,pointerId:3});state=pointerStart(state,scene,viewport,p);assert.equal(state.pan.pointerId,3);
  state=pointerMove(state,3,{x:p.point.x-20,y:p.point.y+10});state=pointerEnd(state,3);near(state.camera.center,{x:-60,y:30});
  const first=worldToScreen(state.camera,viewport,{x:-1,y:-1}),last=worldToScreen(state.camera,viewport,{x:150,y:31});
  state=selectRectangle(state,scene,viewport,last,first);assert.deepEqual(state.selected,[a.id,b.id]);
  state=pointerStart(state,scene,viewport,event({x:500,y:500}));assert.deepEqual(state.selected,[]);
});

test("invalid scene data, wrong board, cycles, parent kinds, depth, bounds and limits fail closed",()=>{
  const root=object(2,"frame"),leaf=object(3,"text",{},root.id);
  for(const objects of [[root,root],[{...root,boardId:id(99)}],[{...root,parentId:id(99)}],[{...root,parentId:root.id}],[{...root,parentId:id(3)},{...leaf,kind:"frame"}],[{...root,kind:"sticky"},leaf],[{...root,kind:"html"}],[object(2,"shape",{x:NaN})],[object(2,"shape",{width:0})],[object(2,"frame",{x:MAX_COORDINATE-20,width:10}),object(3,"shape",{x:20,width:20},root.id)]])assert.throws(()=>new SceneIndex(board,objects));
  const chain=Array.from({length:MAX_DEPTH+1},(_,i)=>object(i+2,"frame",{},i===0?undefined:id(i+1)));
  assert.equal(new SceneIndex(board,chain.slice(0,MAX_DEPTH)).size,MAX_DEPTH);assert.throws(()=>new SceneIndex(board,chain));
  assert.throws(()=>new SceneIndex(board,Array.from({length:MAX_OBJECTS+1},(_,i)=>object(i+2))));
});

test("10k spatial culling matches full scan with bounded candidate work and does not rebuild during motion",t=>{
  const objects=Array.from({length:MAX_OBJECTS},(_,i)=>object(i+2,"shape",{x:(i%100)*200,y:Math.floor(i/100)*200}));
  const start=performance.now(),scene=new SceneIndex(board,objects),buildMS=performance.now()-start;
  assert.equal(scene.size,MAX_OBJECTS);
  const all=objects.map(o=>scene.get(o.id));let maxTested=0,maxNodes=0,queryMS=0;
  for(let i=0;i<100;i++){
    const c=camera({x:((i*37)%100)*200+15,y:((i*19)%100)*200+15},1),bounds=viewportBounds(c,viewport,16);
    const q0=performance.now(),result=scene.visible(c,viewport);queryMS+=performance.now()-q0;
    assert.deepEqual(result.items.map(o=>o.id),all.filter(o=>intersects(o.bounds,bounds)).map(o=>o.id));
    maxTested=Math.max(maxTested,result.testedObjects);maxNodes=Math.max(maxNodes,result.visitedNodes);
  }
  assert.ok(maxTested<=300,`tested ${maxTested} objects per viewport`);assert.ok(maxNodes<=400,`visited ${maxNodes} nodes per viewport`);
  assert.equal(scene.visible(camera({x:9900,y:9900},MIN_SCALE),viewport,0).items.length,MAX_OBJECTS,"all-visible zoom cannot silently drop objects");
  t.diagnostic(`10k scene build ${buildMS.toFixed(1)} ms, 100 queries ${queryMS.toFixed(1)} ms, max tested objects ${maxTested}, nodes ${maxNodes}; synthetic pure-model timing, not renderer FPS`);
});


test("fit and coarse minimap overview cover nested/outlying content with fixed bounded grid",()=>{
  const root=object(2,"frame",{x:-100,y:-50,width:100,height:100}),child=object(3,"sticky",{x:1000,y:500},root.id);
  const scene=new SceneIndex(board,[child,root]),extent=scene.extent(),fitted=fitCamera(extent,viewport);
  const visible=scene.visible(fitted,viewport,0).items.map(o=>o.id);assert.deepEqual(visible,[root.id,child.id]);
  const map=buildOverview(scene,{width:164,height:100},32,20);assert.equal(map.grid.length,640);assert.equal(map.grid.reduce((a,b)=>a+b,0),2);
  assert.ok(map.bounds.minX<extent.minX&&map.bounds.maxX>extent.maxX&&map.bounds.minY<extent.minY&&map.bounds.maxY>extent.maxY);
  const snapshot=[...map.grid];scene.visible(panCamera(fitted,{x:300,y:-100}),viewport);assert.deepEqual([...map.grid],snapshot,"camera motion must not change snapshot grid");
  assert.equal(buildOverview(new SceneIndex(board,[]),{width:164,height:100},32,20),undefined);assert.deepEqual(fitCamera(undefined,viewport),camera());
  assert.throws(()=>buildOverview(scene,{width:164,height:100},1000,20));
});


test("fit-all wheel anchor is the delivered CSS point, not the fractional input command",()=>{
  const v={width:1060,height:598.4},c=fitCamera({minX:-180,minY:-100,maxX:20840,maxY:20830},v);
  const requested={x:583,y:287.232},delivered={x:583,y:286.39999999999998}; // whole client pixel minus fractional canvas top
  const actualAnchor=screenToWorld(c,v,delivered),next=wheelZoom(c,v,delivered,-240);
  near(screenToWorld(next,v,delivered),actualAnchor,1e-8);
  const oldAssert=screenToWorld(c,v,requested),wrongAnchor=screenToWorld(next,v,requested);
  assert.ok(Math.abs(oldAssert.y-wrongAnchor.y)>1,"the earlier fractional command would falsely fail at fit-all scale");
});
