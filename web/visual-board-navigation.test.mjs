import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
import {fileURLToPath} from "node:url";
const compiled=await build({stdin:{contents:`export * from './navigation.js';export {SceneIndex,camera,buildOverview} from './geometry.js';`,resolveDir:fileURLToPath(new URL("./src/visual-board/",import.meta.url)),loader:"ts"},bundle:true,format:"esm",platform:"node",write:false});
const {BoardNavigation,NAV_PAGE,minimapCamera,focusBounds,SceneIndex,camera,buildOverview}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const id=n=>`10000000-0000-4000-8000-${n.toString(16).padStart(12,"0")}`,board=id(1);
const make=(n,kind="shape",parentId)=>({id:id(n),boardId:board,kind,parentId,geometry:{x:n*10,y:0,width:20,height:30,rotation:0}});
const source=[make(2,"frame"),make(3,"frame",id(2)),make(4,"sticky",id(3)),make(5),...Array.from({length:9996},(_,i)=>make(i+6))];
test("nested tree reveal, collapse, roving focus and bounded pages on 10k objects",()=>{
 const scene=new SceneIndex(board,source),nav=new BoardNavigation(scene);let s=nav.snapshot();assert.equal(s.total,9998);assert.equal(s.rows.length,NAV_PAGE);assert.equal(s.rows[0].expanded,false);assert.equal(s.rows[0].level,1);
 assert.equal(nav.reveal(id(4)),true);s=nav.snapshot();assert.equal(s.active,id(4));assert.deepEqual(s.rows.slice(0,3).map(r=>[r.id,r.level,r.expanded]),[[id(2),1,true],[id(3),2,true],[id(4),3,undefined]]);assert.equal(s.rows[2].setSize,1);assert.equal(s.total,10000);
 nav.left();assert.equal(nav.snapshot().active,id(3));nav.left();s=nav.snapshot();assert.equal(s.active,id(3));assert.equal(s.rows[1].expanded,false);assert.ok(!s.rows.some(r=>r.id===id(4)));nav.right();nav.right();assert.equal(nav.snapshot().active,id(4));
 nav.collapseAll();assert.equal(nav.snapshot().active,id(2));nav.expandAll();assert.equal(nav.snapshot().total,10000);nav.last();s=nav.snapshot();assert.equal(s.active,id(10001));assert.equal(s.rows.length,10000%NAV_PAGE);assert.equal(s.offset+ s.rows.length,10000);nav.page(-1);assert.equal(nav.snapshot().rows.length,NAV_PAGE);nav.first();assert.equal(nav.snapshot().offset,0);
 nav.reveal(id(4));nav.replace(new SceneIndex(board,source.slice(0,3)));assert.equal(nav.snapshot().active,id(4));nav.replace(new SceneIndex(board,[]),true);assert.deepEqual(nav.snapshot().rows,[]);assert.equal(nav.snapshot().active,undefined);
});
test("minimap normalized point centers camera without zoom drift, fit bounds includes only selected",()=>{
 const scene=new SceneIndex(board,[make(2),make(3)]),map=buildOverview(scene,{width:164,height:100},32,20),c=camera({x:0,y:0},2);const to=minimapCamera(c,map,{x:.75,y:.25});assert.equal(to.scale,2);assert.equal(to.center.x,map.bounds.minX+(map.bounds.maxX-map.bounds.minX)*.75);assert.equal(to.center.y,map.bounds.minY+(map.bounds.maxY-map.bounds.minY)*.25);assert.equal(minimapCamera(c,map,{x:2,y:-1}).center.x,map.bounds.maxX);assert.throws(()=>minimapCamera(c,map,{x:NaN,y:0}));assert.deepEqual(focusBounds(scene,[id(2),id(3)]),{minX:20,minY:0,maxX:50,maxY:30});assert.equal(focusBounds(scene,[id(999)]),undefined);
});
