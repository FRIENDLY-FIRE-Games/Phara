// Pure model for a future Canvas2D view; no DOM, storage, network or runtime route.
// Coordinates are CSS pixels on screen and logical board units in world space.
export type Point = Readonly<{x:number;y:number}>;
export type Viewport = Readonly<{width:number;height:number}>;
export type Bounds = Readonly<{minX:number;minY:number;maxX:number;maxY:number}>;
export type Camera = Readonly<{center:Point;scale:number}>;
export const MAX_COORDINATE=1e7, MAX_OBJECTS=10000, MAX_DEPTH=16;
export const MIN_SCALE=.02, MAX_SCALE=8;
const clamp=(value:number,min:number,max:number)=>Math.max(min,Math.min(max,value));
const finite=(number:number,min:number,max:number)=>Number.isFinite(number)&&number>=min&&number<=max;
const validPoint=(p:Point)=>Number.isFinite(p.x)&&Number.isFinite(p.y);
function assertPoint(p:Point){if(!validPoint(p))throw new RangeError("invalid canvas point");}
function assertViewport(v:Viewport){if(!finite(v.width,1,100000)||!finite(v.height,1,100000))throw new RangeError("invalid canvas viewport");}
function assertCamera(c:Camera){if(!finite(c.center.x,-MAX_COORDINATE,MAX_COORDINATE)||!finite(c.center.y,-MAX_COORDINATE,MAX_COORDINATE)||!finite(c.scale,MIN_SCALE,MAX_SCALE))throw new RangeError("invalid canvas camera");}
export function camera(center:Point={x:0,y:0},scale=1):Camera{const c={center:{...center},scale};assertCamera(c);return c;}
export function worldToScreen(c:Camera,v:Viewport,p:Point):Point{assertCamera(c);assertViewport(v);assertPoint(p);const result={x:(p.x-c.center.x)*c.scale+v.width/2,y:(p.y-c.center.y)*c.scale+v.height/2};assertPoint(result);return result;}
export function screenToWorld(c:Camera,v:Viewport,p:Point):Point{assertCamera(c);assertViewport(v);assertPoint(p);const result={x:c.center.x+(p.x-v.width/2)/c.scale,y:c.center.y+(p.y-v.height/2)/c.scale};assertPoint(result);return result;}
function boundedCamera(x:number,y:number,scale:number):Camera{return camera({x:clamp(x,-MAX_COORDINATE,MAX_COORDINATE),y:clamp(y,-MAX_COORDINATE,MAX_COORDINATE)},scale);}
// Panning follows the hand in screen units, independent of resolution/zoom.
export function panCamera(c:Camera,delta:Point):Camera{assertCamera(c);assertPoint(delta);return boundedCamera(c.center.x-delta.x/c.scale,c.center.y-delta.y/c.scale,c.scale);}
export function zoomCamera(c:Camera,v:Viewport,anchor:Point,scale:number):Camera{
  const world=screenToWorld(c,v,anchor);if(!Number.isFinite(scale)||scale<=0)throw new RangeError("invalid canvas zoom");
  const next=clamp(scale,MIN_SCALE,MAX_SCALE);if(next===c.scale)return c;
  // Preserve the exact world coordinate under the pointer, except at the finite
  // supported world coordinate boundary. Never derive new coordinates from DOM.
  return boundedCamera(world.x-(anchor.x-v.width/2)/next,world.y-(anchor.y-v.height/2)/next,next);
}
export function wheelZoom(c:Camera,v:Viewport,anchor:Point,deltaY:number,deltaMode:0|1|2=0):Camera{
  assertViewport(v);if(!Number.isFinite(deltaY)||![0,1,2].includes(deltaMode))throw new RangeError("invalid wheel delta");
  const pixels=clamp(deltaY*(deltaMode===1?16:deltaMode===2?v.height:1),-1000,1000);
  return zoomCamera(c,v,anchor,c.scale*Math.exp(-pixels*.0015));
}
export function viewportBounds(c:Camera,v:Viewport,overscan=0):Bounds{
  if(!finite(overscan,0,1000))throw new RangeError("invalid overscan");
  const a=screenToWorld(c,v,{x:-overscan,y:-overscan}),b=screenToWorld(c,v,{x:v.width+overscan,y:v.height+overscan});
  return {minX:a.x,minY:a.y,maxX:b.x,maxY:b.y};
}
export function fitCamera(extent:Bounds|undefined,v:Viewport):Camera{
  assertViewport(v);if(!extent)return camera();assertBounds(extent);
  const width=Math.max(1,extent.maxX-extent.minX),height=Math.max(1,extent.maxY-extent.minY);
  return camera({x:(extent.minX+extent.maxX)/2,y:(extent.minY+extent.maxY)/2},clamp(Math.min((v.width-48)/width,(v.height-48)/height),MIN_SCALE,MAX_SCALE));
}
function assertBounds(b:Bounds){if(![b.minX,b.minY,b.maxX,b.maxY].every(Number.isFinite)||b.minX>b.maxX||b.minY>b.maxY)throw new RangeError("invalid bounds");}
export function intersects(a:Bounds,b:Bounds):boolean{return a.minX<=b.maxX&&a.maxX>=b.minX&&a.minY<=b.maxY&&a.maxY>=b.minY;}
function union(a:Bounds,b:Bounds):Bounds{return {minX:Math.min(a.minX,b.minX),minY:Math.min(a.minY,b.minY),maxX:Math.max(a.maxX,b.maxX),maxY:Math.max(a.maxY,b.maxY)};}

export type Kind="frame"|"group"|"sticky"|"text"|"shape"|"connector"|"stroke"|"media"|"reference"|"mind-map"|"table"|"kanban"|"timeline";
const kinds=new Set<Kind>(["frame","group","sticky","text","shape","connector","stroke","media","reference","mind-map","table","kanban","timeline"]);
const containers=new Set<Kind>(["frame","group","mind-map","kanban","timeline"]);
const idPattern=/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
const validID=(id:string)=>typeof id==="string"&&idPattern.test(id)&&id!=="00000000-0000-0000-0000-000000000000";
export type Geometry=Readonly<{x:number;y:number;width:number;height:number;rotation:number}>;
export type SceneObject=Readonly<{id:string;boardId:string;parentId?:string;kind:Kind;geometry:Geometry}>;
export type WorldObject=Readonly<{id:string;parentId?:string;kind:Kind;x:number;y:number;angle:number;width:number;height:number;bounds:Bounds;order:number}>;
const validGeometry=(g:Geometry)=>finite(g.x,-MAX_COORDINATE,MAX_COORDINATE)&&finite(g.y,-MAX_COORDINATE,MAX_COORDINATE)&&finite(g.width,Number.MIN_VALUE,MAX_COORDINATE)&&finite(g.height,Number.MIN_VALUE,MAX_COORDINATE)&&finite(g.rotation,-360,360);
function objectBounds(x:number,y:number,angle:number,width:number,height:number):Bounds{
  const sin=Math.sin(angle),cos=Math.cos(angle);
  const a=x+width*cos,b=x-height*sin,d=y+width*sin,e=y+height*cos;
  const bounds={minX:Math.min(x,a,b,a-height*sin),maxX:Math.max(x,a,b,a-height*sin),minY:Math.min(y,d,e,d+height*cos),maxY:Math.max(y,d,e,d+height*cos)};
  if(!Object.values(bounds).every(p=>finite(p,-MAX_COORDINATE,MAX_COORDINATE)))throw new RangeError("board object outside world bounds");
  return Object.freeze(bounds);
}

type IndexNode={bounds:Bounds;leaves:readonly WorldObject[]}|{bounds:Bounds;left:IndexNode;right:IndexNode};
const LEAF_SIZE=8;
function makeIndex(items:WorldObject[]):IndexNode|undefined{
  if(items.length===0)return;
  const bounds=items.slice(1).reduce((a,item)=>union(a,item.bounds),items[0].bounds);
  if(items.length<=LEAF_SIZE)return {bounds,leaves:items};
  const x=bounds.maxX-bounds.minX>=bounds.maxY-bounds.minY;
  items.sort((a,b)=>x?(a.bounds.minX+a.bounds.maxX)-(b.bounds.minX+b.bounds.maxX):(a.bounds.minY+a.bounds.maxY)-(b.bounds.minY+b.bounds.maxY));
  const mid=Math.floor(items.length/2);
  return {bounds,left:makeIndex(items.slice(0,mid))!,right:makeIndex(items.slice(mid))!};
}
export type CullResult={items:readonly WorldObject[];visitedNodes:number;testedObjects:number};

// Snapshot-sized balanced AABB tree. Build once per committed structural
// snapshot, not per pointer/wheel event. Incremental mutation/reflow comes
// later. Tree leaves are screen-independent logical objects; no DOM per object.
export class SceneIndex {
  private readonly objects=new Map<string,WorldObject>();
  private readonly children=new Map<string,readonly string[]>();
  private readonly roots:readonly string[];
  private readonly tree:IndexNode|undefined;
  readonly boardId:string;
  constructor(boardId:string,source:readonly SceneObject[]){
    if(!validID(boardId)||source.length>MAX_OBJECTS)throw new RangeError("invalid board scene");this.boardId=boardId;
    const nodes=new Map<string,SceneObject>(),children=new Map<string,string[]>(),roots:string[]=[];
    for(const o of source){
      if(!validID(o.id)||o.boardId!==boardId||nodes.has(o.id)||!kinds.has(o.kind)||!validGeometry(o.geometry)||(o.parentId!==undefined&&!validID(o.parentId)))throw new RangeError("invalid board object");
      nodes.set(o.id,o);
    }
    for(const o of nodes.values()){
      if(o.parentId===undefined){roots.push(o.id);continue;}
      const p=nodes.get(o.parentId);if(!p||!containers.has(p.kind))throw new RangeError("invalid board parent");
      const list=children.get(p.id)??[];list.push(o.id);children.set(p.id,list);
    }
    this.roots=Object.freeze(roots);
    for(const [id,list] of children)this.children.set(id,Object.freeze(list));
    const visit=(id:string,parent:WorldObject|undefined,depth:number)=>{
      if(depth>MAX_DEPTH||this.objects.has(id))throw new RangeError("invalid board hierarchy");
      const o=nodes.get(id)!,g=o.geometry,rotation=parent?.angle??0,sin=Math.sin(rotation),cos=Math.cos(rotation);
      const x=(parent?.x??0)+g.x*cos-g.y*sin,y=(parent?.y??0)+g.x*sin+g.y*cos,angle=rotation+g.rotation*Math.PI/180;
      const item=Object.freeze({id:o.id,parentId:o.parentId,kind:o.kind,x,y,angle,width:g.width,height:g.height,bounds:objectBounds(x,y,angle,g.width,g.height),order:this.objects.size});
      this.objects.set(id,item);
      for(const child of this.children.get(id)??[])visit(child,item,depth+1);
    };
    for(const id of this.roots)visit(id,undefined,1);
    if(this.objects.size!==nodes.size)throw new RangeError("non-rooted board hierarchy"); // disconnected cycle
    this.tree=makeIndex([...this.objects.values()]);
  }
  get size(){return this.objects.size;}
  extent():Bounds|undefined{return this.tree?{...this.tree.bounds}:undefined;}
  get(id:string){return this.objects.get(id);}
  rootIDs(){return [...this.roots];}
  childIDs(id:string){return [...(this.children.get(id)??[])];}
  descendants(id:string):string[]{
    const result:string[]=[];
    const visit=(parent:string)=>{for(const child of this.children.get(parent)??[]){result.push(child);visit(child);}};
    visit(id);return result;
  }
  query(bounds:Bounds):CullResult{
    assertBounds(bounds);const items:WorldObject[]=[];let visitedNodes=0,testedObjects=0;
    const walk=(n:IndexNode)=>{
      visitedNodes++;if(!intersects(n.bounds,bounds))return;
      if("leaves" in n){for(const item of n.leaves){testedObjects++;if(intersects(item.bounds,bounds))items.push(item);}}
      else{walk(n.left);walk(n.right);}
    };
    if(this.tree)walk(this.tree);
    items.sort((a,b)=>a.order-b.order);return {items,visitedNodes,testedObjects};
  }
  visible(c:Camera,v:Viewport,overscan=16):CullResult{return this.query(viewportBounds(c,v,overscan));}
  // Broadphase AABB then precise inverse transform on the rectangular geometry.
  // Kind-specific paths/anchors are a later rendering stage, not guessed here.
  hit(c:Camera,v:Viewport,screen:Point,slop=0):WorldObject|undefined{
    if(!finite(slop,0,12))throw new RangeError("invalid hit tolerance");
    const p=screenToWorld(c,v,screen),radius=slop/c.scale;
    const {items}=this.query({minX:p.x-radius,minY:p.y-radius,maxX:p.x+radius,maxY:p.y+radius});
    for(let i=items.length-1;i>=0;i--){const o=items[i],sin=Math.sin(o.angle),cos=Math.cos(o.angle),dx=p.x-o.x,dy=p.y-o.y;
      const x=dx*cos+dy*sin,y=-dx*sin+dy*cos;
      if(x>=-radius&&x<=o.width+radius&&y>=-radius&&y<=o.height+radius)return o;
    }
  }
}

export type Interaction=Readonly<{camera:Camera;selected:readonly string[];pan?:Readonly<{pointerId:number;last:Point}>}>;
export type PointerStart=Readonly<{pointerId:number;button:number;point:Point;space:boolean;shift:boolean;textEntry?:boolean}>;
export function interaction(c:Camera=camera()):Interaction{assertCamera(c);return {camera:c,selected:[]};}
function validPointer(id:number){return Number.isSafeInteger(id)&&id>=0;}
function selectedAt(scene:SceneIndex,previous:readonly string[],hit:WorldObject|undefined,additive:boolean):readonly string[]{
  if(!additive)return hit?[hit.id]:[];
  const selected=new Set(previous.filter(id=>scene.get(id)!==undefined));
  if(hit){if(selected.has(hit.id))selected.delete(hit.id);else selected.add(hit.id);}
  return [...selected];
}
// MMB or Space+LMB starts a pointer-scoped pan. Normal LMB only selects;
// right click is left for a later context menu, not an implicit board mutation.
// A real renderer must capture/release this exact pointer and preserve input
// focus; this pure state transition performs neither DOM event nor write.
export function pointerStart(state:Interaction,scene:SceneIndex,v:Viewport,event:PointerStart):Interaction{
  if(state.pan||event.textEntry||!validPointer(event.pointerId)||!validPoint(event.point))return state;
  if(event.button===1||(event.button===0&&event.space))return {...state,pan:{pointerId:event.pointerId,last:{...event.point}}};
  if(event.button!==0)return state;
  return {...state,selected:selectedAt(scene,state.selected,scene.hit(state.camera,v,event.point),event.shift)};
}
export function pointerMove(state:Interaction,pointerId:number,point:Point):Interaction{
  if(!state.pan||state.pan.pointerId!==pointerId||!validPoint(point))return state;
  const delta={x:point.x-state.pan.last.x,y:point.y-state.pan.last.y};
  if(!validPoint(delta))return state;
  return {...state,camera:panCamera(state.camera,delta),pan:{pointerId,last:{...point}}};
}
export function pointerEnd(state:Interaction,pointerId:number):Interaction{
  if(state.pan?.pointerId!==pointerId)return state;
  return {camera:state.camera,selected:state.selected}; // pointerup/cancel/lost capture; no write
}
export function selectRectangle(state:Interaction,scene:SceneIndex,v:Viewport,first:Point,last:Point,additive=false):Interaction{
  const a=screenToWorld(state.camera,v,first),b=screenToWorld(state.camera,v,last);
  const box={minX:Math.min(a.x,b.x),minY:Math.min(a.y,b.y),maxX:Math.max(a.x,b.x),maxY:Math.max(a.y,b.y)};
  // Marquee uses fully enclosed world bounds, not loose broadphase hits.
  const contained=scene.query(box).items.filter(o=>o.bounds.minX>=box.minX&&o.bounds.maxX<=box.maxX&&o.bounds.minY>=box.minY&&o.bounds.maxY<=box.maxY).map(o=>o.id);
  return {...state,selected:[...new Set([...(additive?state.selected.filter(id=>scene.get(id)!==undefined):[]),...contained])]};
}

export type Overview={bounds:Bounds;grid:Uint8Array};
// One coarse snapshot grid for all objects, never rebuild/scan 10k on pan.
export function buildOverview(scene:SceneIndex,v:Viewport,cols:number,rows:number):Overview|undefined{
  assertViewport(v);if(v.width<=10||v.height<=10||!Number.isInteger(cols)||!Number.isInteger(rows)||cols<1||rows<1||cols>64||rows>64)throw new RangeError("invalid overview grid");
  const extent=scene.extent();if(!extent)return;
  const w=Math.max(1,extent.maxX-extent.minX),h=Math.max(1,extent.maxY-extent.minY),scale=Math.min((v.width-10)/w,(v.height-10)/h);
  const centerX=(extent.minX+extent.maxX)/2,centerY=(extent.minY+extent.maxY)/2;
  const bounds={minX:centerX-v.width/(2*scale),maxX:centerX+v.width/(2*scale),minY:centerY-v.height/(2*scale),maxY:centerY+v.height/(2*scale)};
  const grid=new Uint8Array(cols*rows);
  for(const o of scene.query(extent).items){const x=clamp(Math.floor(((o.bounds.minX+o.bounds.maxX)/2-bounds.minX)/(bounds.maxX-bounds.minX)*cols),0,cols-1),y=clamp(Math.floor(((o.bounds.minY+o.bounds.maxY)/2-bounds.minY)/(bounds.maxY-bounds.minY)*rows),0,rows-1);const i=y*cols+x;grid[i]=Math.min(255,grid[i]+1);}
  return {bounds,grid};
}
