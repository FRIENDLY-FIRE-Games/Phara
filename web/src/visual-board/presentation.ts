import {SceneIndex,MAX_COORDINATE,MAX_OBJECTS,worldToScreen,screenToWorld,intersects,type Camera,type Viewport,type Point,type Bounds,type WorldObject,type SceneObject} from "./geometry.js";

// Draft only; not accepted by structural API, receipts, or persisted snapshots.
export const palette={sand:"#ffe59c",sky:"#a5d9ff",mint:"#adf0cc",rose:"#ffc2d2",slate:"#d3d8e2"} as const;
export type Color=keyof typeof palette;
export type Side="top"|"right"|"bottom"|"left";
export type LabelStyle=Readonly<{objectId:string;label:string;color:Color}>;
export type Endpoint=Readonly<{point:Point;anchor?:never}|{anchor:Readonly<{objectId:string;side:Side}>;point?:never}>;
export type Line=Readonly<{id:string;from:Endpoint;to:Endpoint;color:Color;arrow:boolean}>;
export type Presentation=Readonly<{labels:readonly LabelStyle[];lines:readonly Line[]}>;
export type WorldLine=Readonly<{line:Line;from:Point;to:Point;bounds:Bounds}>;
const id=(s:unknown):s is string=>typeof s==="string"&&/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(s)&&s!=="00000000-0000-0000-0000-000000000000";
const color=(s:unknown):s is Color=>typeof s==="string"&&Object.hasOwn(palette,s);
const supported=(o:WorldObject|undefined)=>o!==undefined&&["frame","sticky","text","shape"].includes(o.kind);
function exact(value:unknown,keys:readonly string[]):value is Record<string,unknown>{return !!value&&typeof value==="object"&&!Array.isArray(value)&&Object.keys(value).length===keys.length&&keys.every(k=>Object.hasOwn(value,k));}
export function validLabel(s:unknown):s is string{return typeof s==="string"&&s.length<=1000&&Array.from(s).length<=500&&new TextEncoder().encode(s).length<=2000&&!/[\u0000-\u0009\u000b-\u001f\u007f-\u009f]|[\ud800-\udfff]/u.test(s);}
const bounded=(n:unknown):n is number=>typeof n==="number"&&Number.isFinite(n)&&Math.abs(n)<=MAX_COORDINATE;
function anchorPoint(o:WorldObject,side:Side):Point{const [x,y]=side==="top"?[o.width/2,0]:side==="bottom"?[o.width/2,o.height]:side==="left"?[0,o.height/2]:[o.width,o.height/2];const cos=Math.cos(o.angle),sin=Math.sin(o.angle);return {x:o.x+x*cos-y*sin,y:o.y+x*sin+y*cos};}
function endpoint(scene:SceneIndex,raw:unknown):{value:Endpoint;world:Point}{
 if(exact(raw,["point"])&&exact(raw.point,["x","y"])&&bounded(raw.point.x)&&bounded(raw.point.y)){const point=Object.freeze({x:raw.point.x,y:raw.point.y});return {value:Object.freeze({point}),world:point};}
 if(exact(raw,["anchor"])&&exact(raw.anchor,["objectId","side"])&&id(raw.anchor.objectId)&&typeof raw.anchor.side==="string"&&["top","right","bottom","left"].includes(raw.anchor.side)){
  const object=scene.get(raw.anchor.objectId);if(!supported(object))throw Error("invalid board anchor");const side=raw.anchor.side as Side,anchor=Object.freeze({objectId:raw.anchor.objectId,side});return {value:Object.freeze({anchor}),world:Object.freeze(anchorPoint(object!,side))};
 }
 throw Error("invalid line endpoint");
}
function distanceToLine(p:Point,a:Point,b:Point){const dx=b.x-a.x,dy=b.y-a.y,len=dx*dx+dy*dy,t=len===0?0:Math.min(1,Math.max(0,((p.x-a.x)*dx+(p.y-a.y)*dy)/len));return Math.hypot(p.x-a.x-t*dx,p.y-a.y-t*dy);}
export class PresentationScene {
 readonly scene:SceneIndex;
 readonly data:Presentation;
 readonly lines:readonly WorldLine[];
 private readonly styles=new Map<string,LabelStyle>();
 private readonly objects:readonly SceneObject[];
 constructor(readonly boardId:string,objects:readonly SceneObject[],raw:unknown){
  this.scene=new SceneIndex(boardId,objects);if(objects.some(o=>o.kind==="connector")||!exact(raw,["labels","lines"])||!Array.isArray(raw.labels)||!Array.isArray(raw.lines)||raw.labels.length>objects.length||raw.lines.length>MAX_OBJECTS-objects.length)throw Error("invalid presentation");
  for(const l of raw.labels){if(!exact(l,["objectId","label","color"])||!id(l.objectId)||!supported(this.scene.get(l.objectId))||this.styles.has(l.objectId)||!validLabel(l.label)||!color(l.color))throw Error("invalid label");this.styles.set(l.objectId,Object.freeze({objectId:l.objectId,label:l.label,color:l.color}));}
  const ids=new Set<string>(),lines:WorldLine[]=[];
  for(const l of raw.lines){if(!exact(l,["id","from","to","color","arrow"])||!id(l.id)||this.scene.get(l.id)||ids.has(l.id)||!color(l.color)||typeof l.arrow!=="boolean")throw Error("invalid connector");const a=endpoint(this.scene,l.from),b=endpoint(this.scene,l.to);if(a.value.anchor&&b.value.anchor&&a.value.anchor.objectId===b.value.anchor.objectId||a.value.point&&b.value.point&&a.world.x===b.world.x&&a.world.y===b.world.y)throw Error("identical line endpoints");ids.add(l.id);lines.push(Object.freeze({line:Object.freeze({id:l.id,from:a.value,to:b.value,color:l.color,arrow:l.arrow}),from:a.world,to:b.world,bounds:Object.freeze({minX:Math.min(a.world.x,b.world.x),minY:Math.min(a.world.y,b.world.y),maxX:Math.max(a.world.x,b.world.x),maxY:Math.max(a.world.y,b.world.y)})}));}
  this.objects=structuredClone(objects);this.lines=Object.freeze(lines);this.data=Object.freeze({labels:Object.freeze([...this.styles.values()]),lines:Object.freeze(lines.map(l=>l.line))});
 }
 style(id:string){return this.styles.get(id);}
 withLabel(style:LabelStyle){return new PresentationScene(this.boardId,this.objects,{...this.data,labels:[...this.data.labels.filter(l=>l.objectId!==style.objectId),style]});}
 withLine(line:Line){return new PresentationScene(this.boardId,this.objects,{...this.data,lines:[...this.data.lines.filter(l=>l.id!==line.id),line]});}
 // Reflow after a committed geometry change. Same endpoints, new world positions.
 reflow(objects:readonly SceneObject[]){return new PresentationScene(this.boardId,objects,this.data);}
 visibleLines(bounds:Bounds){return this.lines.filter(l=>intersects(l.bounds,bounds));}
 hit(c:Camera,v:Viewport,p:Point):string|undefined{
  const object=this.scene.hit(c,v,p);if(object)return object.id;
  const w=screenToWorld(c,v,p),r=6/c.scale,near=this.visibleLines({minX:w.x-r,minY:w.y-r,maxX:w.x+r,maxY:w.y+r});
  for(let i=near.length-1;i>=0;i--)if(distanceToLine(w,near[i].from,near[i].to)<=r)return near[i].line.id;
 }
}
// Canvas drawing helpers accept only validated model values and fixed palette.
export function drawLine(ctx:CanvasRenderingContext2D,l:WorldLine,c:Camera,v:Viewport,selected:boolean){
 const a=worldToScreen(c,v,l.from),b=worldToScreen(c,v,l.to),dx=b.x-a.x,dy=b.y-a.y,len=Math.hypot(dx,dy);ctx.save();ctx.strokeStyle=palette[l.line.color];ctx.lineWidth=selected?4:2;ctx.beginPath();ctx.moveTo(a.x,a.y);ctx.lineTo(b.x,b.y);if(l.line.arrow&&len>0){const u={x:dx/len,y:dy/len};ctx.moveTo(b.x-u.x*10-u.y*5,b.y-u.y*10+u.x*5);ctx.lineTo(b.x,b.y);ctx.lineTo(b.x-u.x*10+u.y*5,b.y-u.y*10-u.x*5);}ctx.strokeStyle="#202328";ctx.lineWidth=selected?8:6;ctx.stroke();ctx.strokeStyle=palette[l.line.color];ctx.lineWidth=selected?4:2;ctx.stroke();ctx.restore();
}
