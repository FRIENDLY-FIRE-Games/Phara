import {MAX_DEPTH,type Bounds,type WorldObject} from "./geometry.js";
import {PresentationScene,palette,type WorldLine} from "./presentation.js";

// Standalone export of already admitted board-native presentation only. Never
// serialize a DOM, canvas overlay, arbitrary metadata, reference or media.
export const MAX_SVG_BYTES=16*1024*1024;
const supported=(o:WorldObject)=>["frame","group","sticky","text","shape"].includes(o.kind);
const n=(x:number)=>{if(!Number.isFinite(x))throw Error("Invalid export geometry");return String(x===0?0:x);};
const xml=(value:string)=>value.replace(/[\ufffe\uffff]/g,"\ufffd").replace(/[&<>"']/g,c=>({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&apos;"}[c]!));
function union(a:Bounds|undefined,b:Bounds):Bounds{return a?{minX:Math.min(a.minX,b.minX),minY:Math.min(a.minY,b.minY),maxX:Math.max(a.maxX,b.maxX),maxY:Math.max(a.maxY,b.maxY)}:b;}
// The same native-only allowlist and bounds are shared by every export.
export function nativeExportPlan(model:PresentationScene,frameId?:string){
 const scene=model.scene,extent=scene.extent(),frame=frameId?scene.get(frameId):undefined;if(frameId&&(!frame||frame.kind!=="frame"))throw Error("Select one frame to export");
 const within=frame?new Set([frame.id,...scene.descendants(frame.id)]):undefined;
 const permitted=(o:WorldObject)=>{if(!supported(o)||within&&!within.has(o.id))return false;let p=o.parentId,depth=0;while(p){const parent=scene.get(p);if(!parent||!supported(parent)||++depth>MAX_DEPTH)return false;p=parent.parentId;}return true;};
 const objects=extent?scene.query(extent).items.filter(permitted):[],ids=new Set(objects.map(o=>o.id));
 // A frame export includes only connectors anchored at both retained objects.
 // Whole-board free endpoints are safe native geometry; excluded anchors are
 // never converted to points (would disclose the hidden object's location).
 const lines=model.lines.filter(l=>{const a=l.line.from.anchor,b=l.line.to.anchor;return (!a||ids.has(a.objectId))&&(!b||ids.has(b.objectId))&&(!frame||!!a&&!!b);});
 let bounds:Bounds|undefined;for(const o of objects)bounds=union(bounds,o.bounds);for(const l of lines)bounds=union(bounds,l.bounds);if(!bounds)throw Error("No supported board objects to export");
 const x=bounds.minX-16,y=bounds.minY-16,w=Math.max(32,bounds.maxX-bounds.minX+32),h=Math.max(32,bounds.maxY-bounds.minY+32),scale=Math.min(1,4096/Math.max(w,h));
 return {objects,lines,x,y,w,h,scale,width:Math.ceil(w*scale),height:Math.ceil(h*scale)};
}
export function exportBoardSVG(model:PresentationScene,frameId?:string):string{
 const {objects,lines,x,y,w,h,scale}=nativeExportPlan(model,frameId);
 const parts:string[]=[],encoder=new TextEncoder();let bytes=0;const put=(s:string)=>{bytes+=encoder.encode(s).length;if(bytes>MAX_SVG_BYTES)throw Error("Board SVG exceeds export limit");parts.push(s);};
 put(`<svg xmlns="http://www.w3.org/2000/svg" width="${n(Math.ceil(w*scale))}" height="${n(Math.ceil(h*scale))}" viewBox="${n(x)} ${n(y)} ${n(w)} ${n(h)}"><title>Board export</title><rect x="${n(x)}" y="${n(y)}" width="${n(w)}" height="${n(h)}" fill="#ffffff"/>`);
 function drawLine(l:WorldLine){const {from:a,to:b}=l,dx=b.x-a.x,dy=b.y-a.y,len=Math.hypot(dx,dy),color=palette[l.line.color];put(`<path d="M ${n(a.x)} ${n(a.y)} L ${n(b.x)} ${n(b.y)}" fill="none" stroke="${color}" stroke-width="2"/>`);if(l.line.arrow&&len>0){const u=dx/len,v=dy/len;put(`<path d="M ${n(b.x-u*10-v*5)} ${n(b.y-v*10+u*5)} L ${n(b.x)} ${n(b.y)} L ${n(b.x-u*10+v*5)} ${n(b.y-v*10-u*5)}" fill="none" stroke="${color}" stroke-width="2"/>`);}}
 for(const l of lines)drawLine(l);
 for(let i=0;i<objects.length;i++){const o=objects[i],style=model.style(o.id),label=style?.label??o.kind,fill=o.kind==="group"?"none":style?palette[style.color]:o.kind==="sticky"?palette.sand:"#f4f4f7";put(`<g transform="translate(${n(o.x)} ${n(o.y)}) rotate(${n(o.angle*180/Math.PI)})"><rect width="${n(o.width)}" height="${n(o.height)}" fill="${fill}" stroke="#444854"${o.kind==="group"?' stroke-dasharray="5 4"':''}/>`);
  // Fixed local fragment ID only. No user-supplied attributes or links.
  const clip=`c${i}`;put(`<clipPath id="${clip}"><rect width="${n(o.width)}" height="${n(o.height)}"/></clipPath><text clip-path="url(#${clip})" x="6" y="17" font-size="12" font-family="sans-serif" fill="#202328">`);
  const rows=label.split("\n");for(let j=0;j<rows.length;j++)put(`<tspan x="6" dy="${j?14:0}">${xml(rows[j])}</tspan>`);put("</text></g>");
 }
 put("</svg>");return parts.join("");
}
