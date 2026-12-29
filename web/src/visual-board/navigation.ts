import {camera,MAX_COORDINATE,type SceneIndex,type Camera,type Point,type Overview,type Bounds} from "./geometry.js";

export const NAV_PAGE=64;
export type NavigationRow=Readonly<{id:string;parentId?:string;level:number;position:number;setSize:number;expanded?:boolean}>;
export class BoardNavigation {
 private scene:SceneIndex;
 private expanded=new Set<string>();
 private rows:readonly NavigationRow[]=[];
 private index=new Map<string,number>();
 private active?:string;
 private revision=0;
 constructor(scene:SceneIndex){this.scene=scene;this.rebuild();}
 private rebuild(){const rows:NavigationRow[]=[],index=new Map<string,number>();
  const visit=(ids:readonly string[],level:number,parentId?:string)=>{for(const [i,id] of ids.entries()){const children=this.scene.childIDs(id),expanded=children.length>0?this.expanded.has(id):undefined;index.set(id,rows.length);rows.push(Object.freeze({id,parentId,level,position:i+1,setSize:ids.length,expanded}));if(expanded)visit(children,level+1,id);}};
  visit(this.scene.rootIDs(),1);this.rows=Object.freeze(rows);this.index=index;
  // When a subtree disappears, retain nearest visible ancestor rather than
  // forcing the tree open or navigating to an unrelated offscreen item.
  for(let id=this.active;id;id=this.scene.get(id)?.parentId){if(index.has(id)){this.active=id;this.revision++;return;}}
  this.active=rows[0]?.id;this.revision++;
 }
 replace(scene:SceneIndex,reset=false){this.scene=scene;if(reset){this.expanded.clear();this.active=undefined;}else for(const id of this.expanded)if(!scene.get(id)||!scene.childIDs(id).length)this.expanded.delete(id);this.rebuild();}
 snapshot(){const at=this.active?this.index.get(this.active)??0:0,offset=Math.floor(at/NAV_PAGE)*NAV_PAGE;return {rows:this.rows.slice(offset,offset+NAV_PAGE),active:this.active,total:this.rows.length,offset,revision:this.revision};}
 focus(id:string){if(!this.index.has(id))return false;if(id!==this.active){this.active=id;this.revision++;}return true;}
 reveal(id:string){const o=this.scene.get(id);if(!o)return false;let changed=false;for(let p=o.parentId;p;p=this.scene.get(p)?.parentId)if(!this.expanded.has(p)){this.expanded.add(p);changed=true;}if(changed)this.rebuild();return this.focus(id);}
 toggle(id:string){if(!this.index.has(id)||!this.scene.childIDs(id).length)return false;this.focus(id);if(this.expanded.has(id))this.expanded.delete(id);else this.expanded.add(id);this.rebuild();return true;}
 expandAll(){const visit=(ids:readonly string[])=>{for(const id of ids){const children=this.scene.childIDs(id);if(children.length){this.expanded.add(id);visit(children);}}};visit(this.scene.rootIDs());this.rebuild();}
 collapseAll(){this.expanded.clear();this.rebuild();}
 step(delta:number){if(!this.rows.length||!Number.isInteger(delta))return;const i=this.index.get(this.active??"")??0;this.focus(this.rows[Math.max(0,Math.min(this.rows.length-1,i+delta))].id);}
 first(){if(this.rows.length)this.focus(this.rows[0].id);}
 last(){if(this.rows.length)this.focus(this.rows[this.rows.length-1].id);}
 page(delta:-1|1){if(!this.rows.length)return;const {offset}=this.snapshot();this.focus(this.rows[Math.max(0,Math.min(this.rows.length-1,offset+NAV_PAGE*delta))].id);}
 right(){const row=this.active?this.rows[this.index.get(this.active)!]:undefined;if(!row||row.expanded===undefined)return;if(!row.expanded)this.toggle(row.id);else{const child=this.scene.childIDs(row.id)[0];if(child)this.focus(child);}}
 left(){const row=this.active?this.rows[this.index.get(this.active)!]:undefined;if(!row)return;if(row.expanded)this.toggle(row.id);else if(row.parentId)this.focus(row.parentId);}
}
const clamp=(n:number,min:number,max:number)=>Math.max(min,Math.min(max,n));
export function minimapCamera(current:Camera,map:Overview,relative:Point):Camera{
 if(!Number.isFinite(relative.x)||!Number.isFinite(relative.y))throw Error("invalid minimap point");const b=map.bounds;
 return camera({x:clamp(b.minX+(b.maxX-b.minX)*clamp(relative.x,0,1),-MAX_COORDINATE,MAX_COORDINATE),y:clamp(b.minY+(b.maxY-b.minY)*clamp(relative.y,0,1),-MAX_COORDINATE,MAX_COORDINATE)},current.scale);
}
export function focusBounds(scene:SceneIndex,ids:readonly string[]):Bounds|undefined{
 let bounds:Bounds|undefined;for(const id of ids){const b=scene.get(id)?.bounds;if(!b)continue;bounds=bounds?{minX:Math.min(bounds.minX,b.minX),minY:Math.min(bounds.minY,b.minY),maxX:Math.max(bounds.maxX,b.maxX),maxY:Math.max(bounds.maxY,b.maxY)}:{...b};}return bounds;
}
