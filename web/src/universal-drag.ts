export type DragOutcome = "moved" | "rejected" | "invalid" | "cancelled" | "reset";
export type DragPoint = { x: number; y: number };
export type DragSource<T> = { element: HTMLElement; value: T; label: string };
export type DragTarget<T> = {
  value: T; key: string; rect: { left: number; top: number; width: number; height: number };
  kind: "line" | "container"; expand?: () => void | Promise<void>;
};
export type DragAdapter<S, T> = {
  source(element: Element, point: DragPoint): DragSource<S> | undefined;
  target(source: S, point: DragPoint, element: Element | null): DragTarget<T> | undefined;
  commit(source: S, target: T): boolean | Promise<boolean>;
  scrollContainers?(point: DragPoint, element: Element | null): HTMLElement[];
  onStart?(source:S): void;
  onSettled?(source:S,outcome:DragOutcome): void;
  announce?(message: "grabbed" | "target" | "cancelled" | "moved" | "failed", label: string): void;
};
export const MOUSE_THRESHOLD = 6, TOUCH_THRESHOLD = 10, TOUCH_HOLD_MS = 500;
let activeOwner: symbol | undefined;
export function passedDragThreshold(start: DragPoint, point: DragPoint, threshold: number) {
  return Math.hypot(point.x - start.x, point.y - start.y) >= threshold;
}
type Gesture<S,T> = {
  source: DragSource<S>; start: DragPoint; point: DragPoint; id: number; touch: boolean;
  phase: "pressed" | "dragging" | "committing" | "returning"; outcome?:DragOutcome;
  hold?: number; rect?: DOMRect; preview?: HTMLElement; target?: DragTarget<T>;
  indicator?: HTMLElement; expand?: number; raf?: number; oldFocus?: HTMLElement;
};

/** One source at a time; the adapter owns compatibility, persistence and domain validation.
 * Touch uses non-passive touchmove only after long press, leaving ordinary swipe native.
 * No DOM reorder or mutation of domain state happens before release. */
export function setupUniversalDrag<S,T>(adapter: DragAdapter<S,T>) {
  const owner=Symbol("drag-adapter");
  let gesture: Gesture<S,T> | undefined, suppressClickUntil = 0;
  let suppressSource: HTMLElement | undefined;
  const controller = new AbortController(), signal = controller.signal;
  const interactive = "input,textarea,select,a,[contenteditable=true],[data-drag-exclude],button:not([data-drag-handle])";
  const point = (e: { clientX: number; clientY: number }): DragPoint => ({x:e.clientX,y:e.clientY});
  const announce = (phase: Parameters<NonNullable<DragAdapter<S,T>["announce"]>>[0], g: Gesture<S,T>) => adapter.announce?.(phase,g.source.label);
  function arm(element: EventTarget | null, position: DragPoint, id: number, touch: boolean) {
    if (gesture || activeOwner || !(element instanceof Element) || element.closest(interactive)) return;
    const source=adapter.source(element,position);
    if (!source || !source.element.isConnected) return;
    const g: Gesture<S,T> = {source,start:position,point:position,id,touch,phase:"pressed"};
    gesture=g;activeOwner=owner;
    if(touch)g.hold=window.setTimeout(()=>begin(g),TOUCH_HOLD_MS);
  }
  function begin(g: Gesture<S,T>) {
    if(gesture!==g||g.phase!=="pressed"||!g.source.element.isConnected){if(gesture===g)cleanup(g);return;}
    g.phase="dragging";g.rect=g.source.element.getBoundingClientRect();
    if(!g.touch){try{g.source.element.setPointerCapture(g.id);}catch{/* Pointer may already have ended. */}}
    g.oldFocus=document.activeElement instanceof HTMLElement?document.activeElement:undefined;
    const clone=g.source.element.cloneNode(true) as HTMLElement;
    clone.removeAttribute("id");
    for(const node of clone.querySelectorAll("[id]"))node.removeAttribute("id");
    clone.setAttribute("aria-hidden","true");clone.inert=true;clone.dataset.dragPreview="";
    Object.assign(clone.style,{width:g.rect.width+"px",height:g.rect.height+"px"});
    document.body.append(clone);g.preview=clone;
    g.source.element.dataset.dragPlaceholder="";
    document.documentElement.dataset.universalDragging="";
    g.indicator=document.createElement("div");g.indicator.dataset.dragIndicator="";g.indicator.hidden=true;
    g.indicator.setAttribute("aria-hidden","true");document.body.append(g.indicator);
    adapter.onStart?.(g.source.value);announce("grabbed",g);refresh(g);
    const tick=()=>{if(gesture!==g||g.phase!=="dragging")return;
      if(!g.source.element.isConnected){void finish(g,false);return;}
      const hit=document.elementFromPoint(g.point.x,g.point.y);
      let moved=false;
      for(const scroller of adapter.scrollContainers?.(g.point,hit)??[]) {
        const r=scroller===document.scrollingElement?{left:0,top:0,right:innerWidth,bottom:innerHeight}:scroller.getBoundingClientRect(),edge=32;
        const speed=(v:number,start:number,end:number)=>v<start||v>end?0:v-start<edge?-Math.ceil(14*(1-(v-start)/edge)):end-v<edge?Math.ceil(14*(1-(end-v)/edge)):0;
        const oldX=scroller.scrollLeft, oldY=scroller.scrollTop;
        scroller.scrollBy(speed(g.point.x,r.left,r.right),speed(g.point.y,r.top,r.bottom));
        if(scroller.scrollLeft!==oldX||scroller.scrollTop!==oldY){moved=true;break;}
      }
      if(moved)refresh(g);g.raf=requestAnimationFrame(tick);
    };g.raf=requestAnimationFrame(tick);
  }
  function place(g: Gesture<S,T>) {
    if(!g.rect||!g.preview)return;
    g.preview.style.left=(g.rect.left+g.point.x-g.start.x)+"px";
    g.preview.style.top=(g.rect.top+g.point.y-g.start.y)+"px";
  }
  function refresh(g: Gesture<S,T>) {
    place(g);
    const hit=adapter.target(g.source.value,g.point,document.elementFromPoint(g.point.x,g.point.y));
    if(g.target?.key!==hit?.key) {
      window.clearTimeout(g.expand);
      if(hit?.expand)g.expand=window.setTimeout(()=>{
        if(gesture!==g||g.phase!=="dragging"||g.target?.key!==hit.key)return;
        const refreshCurrent=()=>{if(gesture===g&&g.phase==="dragging"&&g.target?.key===hit.key&&g.source.element.isConnected)refresh(g);};
        // Synchronous expansion updates now; an asynchronous folder load may
        // replace the target under a stationary pointer later. Never revive a
        // cancelled/committed gesture or refresh a target the pointer left.
        try{const completion=hit.expand?.();refreshCurrent();if(completion)void completion.then(refreshCurrent,()=>{});}catch{/* Adapter reports its own load error. */}
      },650);
      if(hit)announce("target",g);
    }
    g.target=hit;
    if(!g.indicator)return;
    g.indicator.hidden=!hit;
    if(hit){g.indicator.dataset.dragIndicator=hit.kind;Object.assign(g.indicator.style,{
      left:hit.rect.left+"px",top:hit.rect.top+"px",width:hit.rect.width+"px",height:hit.rect.height+"px",
    });}
  }
  function cleanup(g: Gesture<S,T>) {
    window.clearTimeout(g.hold);window.clearTimeout(g.expand);cancelAnimationFrame(g.raf??0);
    if(!g.touch&&g.source.element.hasPointerCapture(g.id))g.source.element.releasePointerCapture(g.id);
    delete g.source.element.dataset.dragPlaceholder;g.preview?.remove();g.indicator?.remove();
    if(gesture===g){gesture=undefined;if(activeOwner===owner){activeOwner=undefined;delete document.documentElement.dataset.universalDragging;}if(g.phase!=="pressed")adapter.onSettled?.(g.source.value,g.outcome??"reset");}
  }
  async function finish(g: Gesture<S,T>, commit: boolean) {
    if(gesture!==g||g.phase==="committing"||g.phase==="returning")return;
    if(g.phase==="pressed"){cleanup(g);return;}
    window.clearTimeout(g.expand);cancelAnimationFrame(g.raf??0);g.indicator?.remove();
    // Only consume the synthetic click following a real drag, never a later normal click.
    suppressSource=g.source.element;suppressClickUntil=performance.now()+700;
    const hit=commit?g.target:undefined;
    if(hit){
      g.phase="committing";
      try{const committed=await adapter.commit(g.source.value,hit.value);if(gesture!==g)return;if(committed){g.outcome="moved";announce("moved",g);cleanup(g);return;}}
      catch{/* Adapter reports its domain-specific error. */}
      if(gesture!==g)return;g.outcome="rejected";announce("failed",g);
    }else {g.outcome=commit?"invalid":"cancelled";announce("cancelled",g);}
    g.phase="returning";
    const preview=g.preview,rect=g.source.element.isConnected?g.source.element.getBoundingClientRect():g.rect;
    if(preview&&rect&&!matchMedia("(prefers-reduced-motion: reduce)").matches){
      try{await preview.animate([{left:preview.style.left,top:preview.style.top},{left:rect.left+"px",top:rect.top+"px"}],{duration:180,easing:"ease-out",fill:"forwards"}).finished;}catch{/* animation cancelled */}
    }
    if(gesture!==g)return;cleanup(g);if(g.oldFocus?.isConnected)g.oldFocus.focus({preventScroll:true});
  }
  function move(g: Gesture<S,T>, position: DragPoint) {
    g.point=position;
    if(g.phase==="pressed"&&passedDragThreshold(g.start,position,g.touch?TOUCH_THRESHOLD:MOUSE_THRESHOLD)){
      if(g.touch){cleanup(g);return;}
      begin(g);
    }
    if(g.phase==="dragging")refresh(g);
  }
  document.addEventListener("pointerdown",e=>{if(e.pointerType!=="touch"&&e.button===0&&e.isPrimary){suppressSource=undefined;arm(e.target,point(e),e.pointerId,false);}}, {capture:true,signal});
  document.addEventListener("pointermove",e=>{const g=gesture;if(g&&!g.touch&&g.id===e.pointerId){move(g,point(e));if(g.phase==="dragging")e.preventDefault();}}, {capture:true,signal});
  document.addEventListener("pointerup",e=>{const g=gesture;if(g&&!g.touch&&g.id===e.pointerId){if(g.phase==="dragging"){g.point=point(e);refresh(g);e.preventDefault();}void finish(g,true);}}, {capture:true,signal});
  document.addEventListener("lostpointercapture",e=>{const g=gesture;if(g&&!g.touch&&g.id===e.pointerId&&g.phase==="dragging")void finish(g,false);}, {capture:true,signal});
  document.addEventListener("pointercancel",e=>{const g=gesture;if(g&&!g.touch&&g.id===e.pointerId)void finish(g,false);}, {capture:true,signal});
  document.addEventListener("touchstart",e=>{if(e.touches.length!==1){if(gesture)void finish(gesture,false);return;}suppressSource=undefined;const t=e.changedTouches[0];arm(e.target,point(t),t.identifier,true);}, {capture:true,passive:true,signal});
  document.addEventListener("touchmove",e=>{const g=gesture,t=g?.touch?Array.from(e.changedTouches).find(t=>t.identifier===g.id):undefined;if(g&&t){move(g,point(t));if(g.phase==="dragging"&&e.cancelable)e.preventDefault();}}, {capture:true,passive:false,signal});
  document.addEventListener("touchend",e=>{const g=gesture,t=g?.touch?Array.from(e.changedTouches).find(t=>t.identifier===g.id):undefined;if(g&&t){if(g.phase==="dragging"){g.point=point(t);refresh(g);if(e.cancelable)e.preventDefault();}void finish(g,true);}}, {capture:true,passive:false,signal});
  document.addEventListener("touchcancel",()=>{if(gesture?.touch)void finish(gesture,false);}, {capture:true,signal});
  document.addEventListener("click",e=>{if(e.detail!==0&&suppressSource&&performance.now()<suppressClickUntil){e.preventDefault();e.stopImmediatePropagation();suppressSource=undefined;}}, {capture:true,signal});
  document.addEventListener("contextmenu",e=>{if(gesture?.touch&&(gesture.phase==="pressed"||gesture.phase==="dragging")){e.preventDefault();e.stopImmediatePropagation();}}, {capture:true,signal});
  document.addEventListener("keydown",e=>{if(e.key==="Escape"&&gesture){e.preventDefault();e.stopImmediatePropagation();void finish(gesture,false);}}, {capture:true,signal});
  window.addEventListener("blur",()=>{if(gesture)void finish(gesture,false);}, {signal});
  document.addEventListener("visibilitychange",()=>{if(document.hidden&&gesture)void finish(gesture,false);}, {signal});
  return {cancel(){if(gesture)void finish(gesture,false);},reset(){if(gesture){gesture.outcome="reset";if(gesture.phase!=="pressed"){suppressSource=gesture.source.element;suppressClickUntil=performance.now()+700;}cleanup(gesture);}},destroy(){controller.abort();if(gesture)cleanup(gesture);}};
}
