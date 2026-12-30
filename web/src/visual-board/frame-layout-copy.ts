import {SceneIndex,MAX_OBJECTS,type WorldObject,type Bounds} from "./geometry.js";
import type {BoardObject,Change} from "./structural-client.js";
import type {PresentationScene} from "./presentation.js";

// A geometry-only copy of an explicitly selected loaded native frame snapshot.
// Refuse rather than partially copy any attached label/style, anchored line,
// unsupported descendants or inaccessible source. Never save a reusable
// template or serialize source IDs/metadata in the structural operation.
export type FrameLayoutCopy=Readonly<{sourceId:string;rootId:string;changes:readonly Change[];ghosts:readonly WorldObject[]}>;
const supported=(k:string)=>["frame","group","sticky","text","shape"].includes(k);
function union(a:Bounds,b:Bounds):Bounds{return {minX:Math.min(a.minX,b.minX),minY:Math.min(a.minY,b.minY),maxX:Math.max(a.maxX,b.maxX),maxY:Math.max(a.maxY,b.maxY)};}
export function planFrameLayoutCopy(boardId:string,objects:readonly BoardObject[],model:PresentationScene,frameId:string,newID:()=>string):FrameLayoutCopy{
 const scene=model.scene,frame=scene.get(frameId);if(scene.boardId!==boardId||!frame||frame.kind!=="frame")throw Error("Select one native frame");
 const ids=[frameId,...scene.descendants(frameId)],selected=new Set(ids);if(ids.length>200||objects.length+ids.length>MAX_OBJECTS)throw Error("Frame layout exceeds atomic copy limit");
 const byId=new Map(objects.map(o=>[o.id,o])),source=ids.map(id=>byId.get(id));if(source.some(o=>!o||!supported(o.kind)||model.style(o.id)))throw Error("Layout copy supports plain native geometry only; remove labels/styles or unsupported objects first");
 // The caller must not silently drop any anchored connector touching the
 // subtree, even if its other endpoint is outside the frame.
 if(model.lines.some(l=>[l.line.from.anchor?.objectId,l.line.to.anchor?.objectId].some(id=>id!==undefined&&selected.has(id))))throw Error("Layout copy cannot include attached connectors");
 let ancestor=frame.parentId;while(ancestor){const parent=scene.get(ancestor);if(!parent||!supported(parent.kind))throw Error("Unsupported frame ancestor");ancestor=parent.parentId;}
 let bounds=frame.bounds;for(const id of ids)bounds=union(bounds,scene.get(id)!.bounds);
 // Shift the complete world-space subtree to the right of its own bounds,
 // then convert that displacement into the root's parent-local coordinates.
 const distance=bounds.maxX-bounds.minX+32,angle=frame.parentId?scene.get(frame.parentId)!.angle:0,dx=distance*Math.cos(angle),dy=-distance*Math.sin(angle);
 const reserved=new Set(objects.map(o=>o.id));for(const l of model.lines)reserved.add(l.line.id);const fresh=new Map<string,string>();for(const id of ids){const next=newID();if(reserved.has(next))throw Error("Invalid fresh layout identity");reserved.add(next);fresh.set(id,next);}
 const changes:Change[]=(source as BoardObject[]).map(o=>({action:"create",id:fresh.get(o.id)!,expectedRevision:0,kind:o.kind,parentId:o.id===frameId?o.parentId:fresh.get(o.parentId!)!,geometry:o.id===frameId?{...o.geometry,x:o.geometry.x+dx,y:o.geometry.y+dy}:{...o.geometry}}));
 // Full canonical client-side geometry/hierarchy/bounds check before preview;
 // actual write remains one existing atomic structural request with receipt.
 const candidate=new SceneIndex(boardId,[...objects,...changes.map(c=>({id:c.id,boardId,kind:c.kind,parentId:c.parentId??undefined,geometry:c.geometry}))]);
 return Object.freeze({sourceId:frameId,rootId:fresh.get(frameId)!,changes:Object.freeze(changes.map(c=>Object.freeze({...c,geometry:Object.freeze(c.geometry)}))),ghosts:Object.freeze(changes.map(c=>candidate.get(c.id)!))});
}
