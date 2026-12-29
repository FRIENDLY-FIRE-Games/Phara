import {SceneIndex,MAX_OBJECTS,type Geometry} from "./geometry.js";
import {PresentationScene} from "./presentation.js";
import type {StructuralBoardClient,BoardObject,Change,View} from "./structural-client.js";
import type {VersionBrowser,VersionPreview} from "./version-browser.js";

// A non-destructive geometry copy of the exact authorized immutable historical
// projection. NOT restoration: no source references, labels/colors, connectors,
// tombstone reuse, comments, generation reset or history replacement.
export type VersionLayoutPlan=Readonly<{rootId:string;changes:readonly Change[];objects:readonly BoardObject[];scene:PresentationScene}>;
export function planVersionLayout(current:View,preview:VersionPreview,newID:()=>string):VersionLayoutPlan{
 const meta=preview.meta,old=preview.objects,b=current.board;if(current.status!=="ready"||!current.access?.canEdit||!current.scene||!b||meta.boardId!==b.id||meta.generation>b.generation||!old.length||old.length+1>200||current.objects.length+old.length+1>MAX_OBJECTS)throw Error("Version layout unavailable");
 const extent=preview.scene.scene.extent();if(!extent||old.length!==preview.scene.scene.size)throw Error("No native geometry");const currentExtent=current.scene.extent(),x=currentExtent?currentExtent.maxX+32:0,y=currentExtent?currentExtent.minY:0;
 const reserved=new Set([...current.objects,...old].map(o=>o.id));for(const l of preview.scene.lines)reserved.add(l.line.id);const fresh=()=>{const id=newID();if(reserved.has(id))throw Error("Invalid fresh layout identity");reserved.add(id);return id;};const rootId=fresh(),map=new Map(old.map(o=>[o.id,fresh()]));
 const root:Change={action:"create",id:rootId,kind:"frame",expectedRevision:0,geometry:{x,y,width:extent.maxX-extent.minX+32,height:extent.maxY-extent.minY+32,rotation:0}};
 const changes:Change[]=[root,...old.map(o=>{if(o.boardId!==b.id||!["frame","group","sticky","text","shape"].includes(o.kind)||o.parentId&&!map.has(o.parentId))throw Error("Invalid historical geometry");const geometry:Geometry=o.parentId?{...o.geometry}:{...o.geometry,x:o.geometry.x-extent.minX+16,y:o.geometry.y-extent.minY+16};return {action:"create" as const,id:map.get(o.id)!,kind:o.kind,parentId:o.parentId?map.get(o.parentId)!:rootId,expectedRevision:0,geometry};})];
 const objects=changes.map(c=>Object.freeze({id:c.id,kind:c.kind,boardId:b.id,parentId:c.parentId??undefined,geometry:Object.freeze(c.geometry),revision:1}));new SceneIndex(b.id,[...current.objects,...objects]);const scene=new PresentationScene(b.id,objects,{labels:[],lines:[]});return Object.freeze({rootId,changes:Object.freeze(changes.map(c=>Object.freeze(c))),objects:Object.freeze(objects),scene});
}
export class VersionLayoutCopy{
 private plan?:VersionLayoutPlan;private admitted?:View;private source?:VersionPreview;private closed=false;private busy=false;private notice="";private listeners=new Set<()=>void>();private unsubscribe:()=>void;private unsubscribeVersion:()=>void;
 constructor(readonly browser:VersionBrowser,private readonly board:StructuralBoardClient,private readonly newID=()=>crypto.randomUUID()){if(browser.scope.server!==board.scope.server||browser.scope.accountId!==board.scope.accountId||browser.scope.spaceId!==board.scope.spaceId)throw Error("Version layout scope mismatch");this.unsubscribe=board.subscribe(v=>{this.cancel();this.notice="";if(v.status==="revoked"||v.status==="denied"||v.board&&(v.board.id!==browser.board.id||v.board.generation!==browser.board.generation))browser.revoke();this.changed();});this.unsubscribeVersion=browser.subscribe(()=>{this.cancel();this.notice="";this.changed();});}
 get canCopy(){const b=this.board.snapshot().board,v=this.browser.snapshot();return !this.closed&&!this.busy&&this.board.canEdit&&!!b&&b.id===this.browser.board.id&&b.generation===this.browser.board.generation&&v.status==="ready"&&!!v.preview;}
 snapshot(){return {plan:this.canCopy&&this.admitted===this.board.snapshot()&&this.source===this.browser.snapshot().preview?this.plan:undefined,busy:this.busy,notice:this.notice};}
 subscribe(fn:()=>void){this.listeners.add(fn);return()=>this.listeners.delete(fn);}private changed(){for(const f of this.listeners){try{f();}catch{/* observer cannot grant access */}}}
 prepare(){this.cancel();this.notice="";if(!this.canCopy)return false;const view=this.board.snapshot(),source=this.browser.snapshot().preview!;try{this.plan=planVersionLayout(view,source,this.newID);this.admitted=view;this.source=source;this.changed();return true;}catch{this.notice="Layout cannot fit within the current board or atomic copy limit.";this.changed();return false;}}
 cancel(){this.plan=undefined;this.admitted=undefined;this.source=undefined;}
 discard(){this.cancel();this.notice="";this.changed();}
 async confirm(){const plan=this.snapshot().plan,source=this.source,admitted=this.admitted;if(!plan||!source||!admitted)return false;this.cancel();this.notice="";this.busy=true;this.changed();try{
 // Fresh historical read under current server View; the immutable version
 // must match the admitted native geometry. Current board identity remains
 // pinned, canonical structural apply rechecks live generation and Edit.
 if(!await this.browser.open(source.meta.id)||this.closed||!this.board.canEdit||this.board.snapshot()!==admitted)return false;const resolved=this.browser.snapshot().preview;if(!resolved||JSON.stringify(resolved.meta)!==JSON.stringify(source.meta)||JSON.stringify(resolved.objects)!==JSON.stringify(source.objects))return false;
 const ok=await this.board.apply(plan.changes);if(!this.closed&&this.browser.snapshot().status!=="revoked"&&this.board.snapshot().status!=="revoked")this.notice=ok?"Geometry copied into a new frame. History unchanged.":"Copy not confirmed. Use the existing board retry if available.";return ok;
 }finally{this.busy=false;this.changed();}}
 close(){this.closed=true;this.cancel();this.notice="";this.unsubscribe();this.unsubscribeVersion();this.listeners.clear();}
}
