import {SceneIndex,MAX_OBJECTS,type Point,type WorldObject,type Geometry} from "./geometry.js";
import {StructuralBoardClient,type Change,type View} from "./structural-client.js";

// Built-in, code-defined blank native layout starters. No user supplied template
// payload, saved template, labels, links, source content or separate writes.
export const builtInLayouts=Object.freeze([
 Object.freeze({id:"three-column",title:"Three-column planning",description:"Three equal columns, two blank sticky notes per column.",count:10}),
 Object.freeze({id:"four-quadrant",title:"Four-quadrant workshop",description:"Four equal quadrants, one blank sticky note per quadrant.",count:9})
] as const);
export type BuiltInLayoutID=typeof builtInLayouts[number]["id"];
export type BuiltInLayoutPreview=Readonly<{id:BuiltInLayoutID;rootId:string;changes:readonly Change[];ghosts:readonly WorldObject[]}>;
export function planBuiltInLayout(view:View,id:string,center:Point,newID:()=>string):BuiltInLayoutPreview{
 const spec=builtInLayouts.find(t=>t.id===id);if(!spec||view.status!=="ready"||!view.access?.canEdit||!view.board||!view.scene||!Number.isFinite(center.x)||!Number.isFinite(center.y)||view.objects.length+spec.count>MAX_OBJECTS)throw Error("Layout unavailable for current board");
 const reserved=new Set(view.objects.map(o=>o.id)),changes:Change[]=[];
 const add=(kind:"frame"|"sticky",geometry:Geometry,parentId?:string)=>{const id=newID();if(reserved.has(id))throw Error("Invalid fresh layout identity");reserved.add(id);changes.push({action:"create",id,expectedRevision:0,kind,parentId,geometry:Object.freeze(geometry)});return id;};
 const rect=(x:number,y:number,width:number,height:number)=>({x,y,width,height,rotation:0});
 const root=add("frame",rect(center.x-360,center.y-240,720,480));
 if(spec.id==="three-column"){for(let col=0;col<3;col++){const sub=add("frame",rect(20+col*230,24,220,432),root);for(let row=0;row<2;row++)add("sticky",rect(20,30+row*110,180,90),sub);}}
 else{for(let row=0;row<2;row++)for(let col=0;col<2;col++){const sub=add("frame",rect(20+col*345,24+row*225,335,210),root);add("sticky",rect(82,60,170,90),sub);}}
 if(changes.length!==spec.count||changes.length>200)throw Error("Invalid layout count");
 const scene=new SceneIndex(view.board.id,[...view.objects,...changes.map(c=>({id:c.id,boardId:view.board!.id,kind:c.kind,parentId:c.parentId??undefined,geometry:c.geometry}))]);
 return Object.freeze({id:spec.id,rootId:root,changes:Object.freeze(changes.map(c=>Object.freeze(c))),ghosts:Object.freeze(changes.map(c=>scene.get(c.id)!))});
}
// Exact admitted snapshot identity, not a durable grant. One explicit confirm
// sends one existing structural request. Lost ACK stays in canonical board retry.
export class BuiltInLayoutDraft{
 private plan?:BuiltInLayoutPreview;private admitted?:View;private closed=false;private readonly unsubscribe:()=>void;
 constructor(private readonly board:StructuralBoardClient,private readonly newID=()=>crypto.randomUUID()){this.unsubscribe=board.subscribe(()=>this.cancel());}
 snapshot(){return !this.closed&&this.board.canEdit&&this.board.snapshot()===this.admitted?this.plan:undefined;}
 preview(id:string,center:Point){this.cancel();if(this.closed)return false;const view=this.board.snapshot();try{const plan=planBuiltInLayout(view,id,center,this.newID);this.admitted=view;this.plan=plan;return true;}catch{return false;}}
 cancel(){this.plan=undefined;this.admitted=undefined;}
 async confirm(){const plan=this.snapshot();if(!plan)return;this.cancel();return await this.board.apply(plan.changes)?plan.rootId:undefined;}
 close(){this.closed=true;this.cancel();this.unsubscribe();}
}
