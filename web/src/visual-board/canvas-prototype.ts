import {camera,interaction,panCamera,pointerStart,pointerMove,pointerEnd,worldToScreen,viewportBounds,zoomCamera,wheelZoom,fitCamera,buildOverview,type Overview,type SceneIndex,type WorldObject,type Camera,type Interaction,type Viewport,type Point} from "./geometry.js";

// Standalone prototype: only synthetic callers mount this file. No API,
// credential, network, persistent storage, document HTML or editing logic.
export type CanvasPrototypeOptions={initialCamera?:Camera;labels?:ReadonlyMap<string,string>};
const MINI_WIDTH=164,MINI_HEIGHT=100,COLS=32,ROWS=20;
const MAX_PIXELS=8e6;
const clamp=(n:number,min:number,max:number)=>Math.max(min,Math.min(max,n));
function textLabel(value:unknown,fallback:string):string{return typeof value==="string"?(Array.from(value.slice(0,240)).slice(0,120).join("").replace(/[\u0000-\u001f\u007f]/g," ").trim()||fallback):fallback;}

function element<K extends keyof HTMLElementTagNameMap>(tag:K,className?:string):HTMLElementTagNameMap[K]{const node=document.createElement(tag);if(className)node.className=className;return node;}
function button(label:string,visible:string):HTMLButtonElement{const b=element("button");b.type="button";b.setAttribute("aria-label",label);b.textContent=visible;return b;}
function setBacking(canvas:HTMLCanvasElement,v:Viewport){
  const ratio=Math.min(2,Math.max(1,window.devicePixelRatio||1),Math.sqrt(MAX_PIXELS/(v.width*v.height)));
  const w=Math.max(1,Math.floor(v.width*ratio)),h=Math.max(1,Math.floor(v.height*ratio));
  if(canvas.width!==w)canvas.width=w;if(canvas.height!==h)canvas.height=h;
  return {x:w/v.width,y:h/v.height};
}

type Palette={background:string;surface:string;raised:string;edge:string;ink:string;muted:string;accent:string;soft:string};
function palette(root:HTMLElement):Palette{
  const style=getComputedStyle(root),color=(key:string,fallback:string)=>style.getPropertyValue(key).trim()||fallback;
  return {background:color("--canvas","#17191d"),surface:color("--surface","#202328"),raised:color("--raised","#2a2e35"),edge:color("--edge","#3a3e45"),ink:color("--ink","#f4f1ed"),muted:color("--muted","#aaa5a2"),accent:color("--accent","#ff914d"),soft:color("--accent-soft","#30221d")};
}
function drawObject(ctx:CanvasRenderingContext2D,o:WorldObject,c:Camera,v:Viewport,label:string,p:Palette){
  const origin=worldToScreen(c,v,o),w=o.width*c.scale,h=o.height*c.scale,frame=o.kind==="frame"||o.kind==="group";
  ctx.save();ctx.translate(origin.x,origin.y);ctx.rotate(o.angle);
  ctx.lineWidth=1;ctx.strokeStyle=p.edge;
  if(o.kind==="group")ctx.setLineDash([5,4]);
  if(o.kind!=="group"){ctx.fillStyle=o.kind==="sticky"?p.soft:frame?p.background:p.surface;ctx.fillRect(0,0,w,h);}
  ctx.strokeRect(0,0,w,h);ctx.setLineDash([]);
  // Bounded plain text only. Canvas fillText never evaluates markup/URLs.
  if(c.scale>=.18&&w>=18&&h>=12){ctx.fillStyle=frame?p.muted:p.ink;ctx.font="12px system-ui, sans-serif";ctx.textBaseline="top";ctx.save();ctx.beginPath();ctx.rect(0,0,w,h);ctx.clip();ctx.fillText(label,6,5,Math.max(1,w-12));ctx.restore();}
  ctx.restore();
}
function drawMinimap(ctx:CanvasRenderingContext2D,mini:HTMLCanvasElement,map:Overview|undefined,c:Camera,v:Viewport,p:Palette){
  const backing=setBacking(mini,{width:MINI_WIDTH,height:MINI_HEIGHT});ctx.setTransform(backing.x,0,0,backing.y,0,0);ctx.fillStyle=p.background;ctx.fillRect(0,0,MINI_WIDTH,MINI_HEIGHT);
  if(!map)return;
  const cw=MINI_WIDTH/COLS,ch=MINI_HEIGHT/ROWS;ctx.fillStyle=p.muted;
  for(let i=0;i<map.grid.length;i++)if(map.grid[i]){ctx.globalAlpha=Math.min(.85,.25+map.grid[i]/16);ctx.fillRect((i%COLS)*cw,Math.floor(i/COLS)*ch,Math.max(1,cw-1),Math.max(1,ch-1));}
  ctx.globalAlpha=1;
  const {bounds:b}=map,visible=viewportBounds(c,v),mx=(x:number)=>(x-b.minX)/(b.maxX-b.minX)*MINI_WIDTH,my=(y:number)=>(y-b.minY)/(b.maxY-b.minY)*MINI_HEIGHT;
  ctx.save();ctx.beginPath();ctx.rect(0,0,MINI_WIDTH,MINI_HEIGHT);ctx.clip();ctx.strokeStyle=p.accent;ctx.lineWidth=1.5;ctx.strokeRect(mx(visible.minX),my(visible.minY),Math.max(1,mx(visible.maxX)-mx(visible.minX)),Math.max(1,my(visible.maxY)-my(visible.minY)));ctx.restore();
  if(c.center.x<b.minX||c.center.x>b.maxX||c.center.y<b.minY||c.center.y>b.maxY){ctx.fillStyle=p.accent;ctx.beginPath();ctx.arc(clamp(mx(c.center.x),3,MINI_WIDTH-3),clamp(my(c.center.y),3,MINI_HEIGHT-3),2.5,0,Math.PI*2);ctx.fill();}
}

export function mountCanvasPrototype(host:HTMLElement,scene:SceneIndex,options:CanvasPrototypeOptions={}){
  const root=element("section","visual-board-prototype");root.setAttribute("aria-label","Визуальная доска");
  const top=element("div","visual-board-toolbar"),title=element("strong");title.textContent="Доска";
  const out=element("output","visual-board-status");out.setAttribute("aria-live","polite");
  const minus=button("Уменьшить масштаб","−"),plus=button("Увеличить масштаб","+"),fit=button("Показать всю доску","По размеру");
  top.append(title,out,minus,plus,fit);
  const stage=element("div","visual-board-stage"),surface=element("canvas","visual-board-surface");surface.tabIndex=0;surface.setAttribute("aria-label","Полотно: стрелки перемещение, плюс и минус масштаб, Escape снять выделение");
  const hint=element("p","visual-board-hint");hint.textContent="Пробел + перетаскивание или средняя кнопка — перемещение · Колесо — масштаб · Shift — выделение";
  const mini=element("canvas","visual-board-minimap");mini.setAttribute("aria-hidden","true");
  const list=element("details","visual-board-object-panel"),summary=element("summary"),rows=element("div","visual-board-object-list");summary.textContent="Видимые объекты";rows.setAttribute("role","group");rows.setAttribute("aria-label","Видимые объекты доски");list.append(summary,rows);
  stage.append(surface,mini,list,hint);root.append(top,stage);host.append(root);
  const mainCtx=surface.getContext("2d"),miniCtx=mini.getContext("2d");if(!mainCtx||!miniCtx){root.remove();throw Error("Canvas2D unavailable");}
  const extent=scene.extent(),map=buildOverview(scene,{width:MINI_WIDTH,height:MINI_HEIGHT},COLS,ROWS),labels=new Map<string,string>(),abort=new AbortController();
  if(options.labels&&extent)for(const o of scene.query(extent).items)labels.set(o.id,textLabel(options.labels.get(o.id),o.kind));
  let v:Viewport={width:1,height:1},state:Interaction=interaction(options.initialCamera??camera()),initialFit=!options.initialCamera,disposed=false,space=false,frame=0,lastKeys="",lastVisible:readonly WorldObject[]=[];
  let stats={visible:0,drawn:0,tested:0,visited:0};
  const label=(o:WorldObject)=>labels.get(o.id)??o.kind;
  function updateList(){
    if(!list.open)return;
    const shown=lastVisible.slice(0,80),key=JSON.stringify([shown.map(o=>o.id),state.selected]);if(key===lastKeys)return;lastKeys=key;
    const active=(document.activeElement as HTMLElement|null)?.dataset.boardObject;
    const fragment=document.createDocumentFragment();for(const o of shown){const b=button(label(o),label(o));b.dataset.boardObject=o.id;b.setAttribute("aria-pressed",String(state.selected.includes(o.id)));fragment.append(b);}
    if(lastVisible.length>shown.length){const more=element("p");more.textContent=`Ещё ${lastVisible.length-shown.length} объектов: приблизьте нужную область.`;fragment.append(more);}
    // Preserve focus on the same visible object when selection/viewport changes.
    rows.replaceChildren(fragment);if(active)(Array.from(rows.querySelectorAll<HTMLButtonElement>("button")).find(b=>b.dataset.boardObject===active)??summary).focus({preventScroll:true});
  }
  function paint(){
    frame=0;if(disposed)return;
    const rect=surface.getBoundingClientRect();if(rect.width<1||rect.height<1)return;
    v={width:rect.width,height:rect.height};if(initialFit){state=interaction(fitCamera(extent,v));initialFit=false;}
    const backing=setBacking(surface,v),p=palette(root);mainCtx!.setTransform(backing.x,0,0,backing.y,0,0);mainCtx!.fillStyle=p.background;mainCtx!.fillRect(0,0,v.width,v.height);
    const culled=scene.visible(state.camera,v),selected=new Set(state.selected);lastVisible=culled.items;
    for(const o of culled.items)drawObject(mainCtx!,o,state.camera,v,label(o),p);
    // Overlay last so a selected frame is outlined even below its children.
    for(const o of culled.items){if(!selected.has(o.id))continue;const origin=worldToScreen(state.camera,v,o);mainCtx!.save();mainCtx!.translate(origin.x,origin.y);mainCtx!.rotate(o.angle);mainCtx!.strokeStyle=p.accent;mainCtx!.lineWidth=2;mainCtx!.strokeRect(0,0,o.width*state.camera.scale,o.height*state.camera.scale);mainCtx!.restore();}
    stats={visible:culled.items.length,drawn:culled.items.length,tested:culled.testedObjects,visited:culled.visitedNodes};
    drawMinimap(miniCtx!,mini,map,state.camera,v,p);
    const status=`${Math.round(state.camera.scale*100)}% · Выбрано: ${state.selected.length}`;if(out.textContent!==status)out.textContent=status;
    surface.classList.toggle("is-panning",Boolean(state.pan));updateList();
  }
  function schedule(){if(!disposed&&!frame)frame=requestAnimationFrame(paint);}
  function inputFrame(event:MouseEvent):{point:Point;viewport:Viewport}|undefined{
    const rect=surface.getBoundingClientRect();if(rect.width<1||rect.height<1)return;
    // Use one geometry sample for pointer coordinates AND viewport center;
    // ResizeObserver/rAF may not have painted the latest layout yet.
    return {point:{x:event.clientX-rect.left,y:event.clientY-rect.top},viewport:{width:rect.width,height:rect.height}};
  }
  function end(pointerId=state.pan?.pointerId){if(pointerId===undefined||state.pan?.pointerId!==pointerId)return;state=pointerEnd(state,pointerId);try{if(surface.hasPointerCapture(pointerId))surface.releasePointerCapture(pointerId);}catch{/* pointer already released */}schedule();}
  const listener={signal:abort.signal};
  surface.addEventListener("pointerdown",e=>{
    const input=inputFrame(e);if(!input)return;v=input.viewport;
    const previous=state;state=pointerStart(state,scene,v,{pointerId:e.pointerId,button:e.button,point:input.point,space,shift:e.shiftKey});if(state===previous)return;
    e.preventDefault();surface.focus({preventScroll:true});
    if(state.pan){try{surface.setPointerCapture(e.pointerId);}catch{end(e.pointerId);}}
    schedule();
  },listener);
  surface.addEventListener("pointermove",e=>{if(state.pan?.pointerId!==e.pointerId)return;if(e.buttons===0){end(e.pointerId);return;}const input=inputFrame(e);if(!input)return;v=input.viewport;state=pointerMove(state,e.pointerId,input.point);schedule();},listener);
  for(const event of ["pointerup","pointercancel","lostpointercapture"] as const)surface.addEventListener(event,e=>end(e.pointerId),listener);
  surface.addEventListener("auxclick",e=>{if(e.button===1)e.preventDefault();},listener);
  surface.addEventListener("wheel",e=>{const input=inputFrame(e);if(!input)return;e.preventDefault();v=input.viewport;state={...state,camera:wheelZoom(state.camera,v,input.point,e.deltaY,e.deltaMode as 0|1|2)};schedule();},{signal:abort.signal,passive:false});
  function zoom(factor:number){state={...state,camera:zoomCamera(state.camera,v,{x:v.width/2,y:v.height/2},state.camera.scale*factor)};schedule();}
  function fitAll(){end();state={...state,camera:fitCamera(extent,v)};schedule();}
  surface.addEventListener("keydown",e=>{
    if(e.altKey||e.ctrlKey||e.metaKey)return;
    const step=e.shiftKey?160:60;
    if(e.code==="Space"){space=true;e.preventDefault();return;}
    if(e.key==="+"||e.key==="=")zoom(1.25);
    else if(e.key==="-")zoom(1/1.25);
    else if(e.key==="0")fitAll();
    else if(e.key==="Escape"){end();state={...state,selected:[]};schedule();}
    else if(["ArrowLeft","ArrowRight","ArrowUp","ArrowDown"].includes(e.key)){
      state={...state,camera:panCamera(state.camera,{x:e.key==="ArrowLeft"?step:e.key==="ArrowRight"?-step:0,y:e.key==="ArrowUp"?step:e.key==="ArrowDown"?-step:0})};schedule();
    }else return;
    e.preventDefault();
  },listener);
  surface.addEventListener("keyup",e=>{if(e.code==="Space"){space=false;e.preventDefault();}},listener);
  surface.addEventListener("blur",()=>{space=false;end();},listener);
  minus.addEventListener("click",()=>zoom(1/1.25),listener);plus.addEventListener("click",()=>zoom(1.25),listener);fit.addEventListener("click",fitAll,listener);
  list.addEventListener("toggle",()=>{lastKeys="";schedule();},listener);
  rows.addEventListener("click",e=>{const b=(e.target as HTMLElement).closest<HTMLButtonElement>("button[data-board-object]");const id=b?.dataset.boardObject;if(!id||!scene.get(id))return;state={...state,selected:[id]};schedule();},listener);
  const observer=new ResizeObserver(schedule);observer.observe(stage);schedule();
  return {
    snapshot:()=>({camera:structuredClone(state.camera),selected:[...state.selected],pan:state.pan?.pointerId,viewport:{...v},stats:{...stats}}),
    dispose(){if(disposed)return;end();disposed=true;abort.abort();observer.disconnect();if(frame)cancelAnimationFrame(frame);frame=0;root.remove();}
  };
}
