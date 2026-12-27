import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
import {fileURLToPath} from "node:url";
const compiled=await build({stdin:{contents:`export * from './presentation.js';export {camera,worldToScreen} from './geometry.js';`,resolveDir:fileURLToPath(new URL("./src/visual-board/",import.meta.url)),loader:"ts"},bundle:true,format:"esm",platform:"node",write:false});
const {PresentationScene,validLabel,camera,worldToScreen}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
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
