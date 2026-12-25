export type Placement = "center" | "left" | "right" | "top" | "bottom";
export type TaskGroup = { kind:"group"; id:string; tabs:string[]; activeTabId:string };
export type TaskSplit = { kind:"split"; id:string; axis:"x"|"y"; ratio:number; first:TaskNode; second:TaskNode };
export type TaskNode = TaskGroup | TaskSplit;
export type TaskDockLayout = { primaryGroupId:string; root:TaskNode };
const id=()=>crypto.randomUUID();
const group=(tabs:string[],active=tabs[0],key:string=id()):TaskGroup=>({kind:"group",id:key,tabs,activeTabId:tabs.includes(active)?active:tabs[0]});
export const taskGroups=(root:TaskNode):TaskGroup[]=>root.kind==="group"?[root]:[...taskGroups(root.first),...taskGroups(root.second)];
export function defaultTaskDock(tabs:string[],active:string):TaskDockLayout{const root=group(tabs,active);return {primaryGroupId:root.id,root};}
function prune(node:TaskNode):TaskNode|undefined{
  if(node.kind==="group")return node.tabs.length?node:undefined;
  const first=prune(node.first),second=prune(node.second);
  return first&&second?{...node,first,second}:first??second;
}
function replace(node:TaskNode,key:string,next:TaskNode):TaskNode{
  return node.id===key?next:node.kind==="group"?node:{...node,first:replace(node.first,key,next),second:replace(node.second,key,next)};
}
export function normalizeTaskDock(value:unknown,tabs:string[],active:string):TaskDockLayout{
  // Same split/group model as desktop. Stored layouts cannot introduce unknown,
  // duplicate or unauthorized views; migrate legacy flat order automatically.
  try{
    if(!value||typeof value!=="object")throw Error();
    const raw=value as TaskDockLayout,keys=new Set<string>(),seen=new Set<string>();
    const read=(node:TaskNode,depth:number):TaskNode=>{
      if(!node||typeof node.id!=="string"||node.id.length>64||keys.has(node.id)||depth>4)throw Error();keys.add(node.id);
      if(node.kind==="group"){
        if(!Array.isArray(node.tabs))throw Error();
        const valid=node.tabs.filter(tab=>{if(typeof tab!=="string"||!tabs.includes(tab)||seen.has(tab))return false;seen.add(tab);return true;});
        return group(valid,node.activeTabId,node.id);
      }
      if(node.kind!=="split"||!["x","y"].includes(node.axis)||!Number.isFinite(node.ratio))throw Error();
      return {...node,ratio:Math.max(.05,Math.min(.95,node.ratio)),first:read(node.first,depth+1),second:read(node.second,depth+1)};
    };
    const root=prune(read(raw.root,1));if(!root)throw Error();
    const groups=taskGroups(root),primary=groups.find(g=>g.id===raw.primaryGroupId)??groups[0];
    for(const tab of tabs)if(!seen.has(tab))primary.tabs.push(tab);
    const selected=groups.find(g=>g.tabs.includes(active));if(selected)selected.activeTabId=active;
    return {primaryGroupId:primary.id,root};
  }catch{return defaultTaskDock(tabs,active);}
}
export function moveTaskTab(source:TaskDockLayout,tab:string,targetId:string,placement:Placement,index:number):TaskDockLayout|undefined{
  const layout=structuredClone(source),groups=taskGroups(layout.root),from=groups.find(g=>g.tabs.includes(tab)),target=groups.find(g=>g.id===targetId);
  if(!from||!target||!Number.isSafeInteger(index)||index<0||index>target.tabs.length)return;
  if(placement!=="center"&&from===target&&from.tabs.length===1)return;
  const before=from.tabs.indexOf(tab);from.tabs.splice(before,1);
  if(from.activeTabId===tab)from.activeTabId=from.tabs[Math.min(before,from.tabs.length-1)];
  if(placement==="center"){
    const offset=from===target&&before<index?index-1:index;
    target.tabs.splice(Math.min(offset,target.tabs.length),0,tab);target.activeTabId=tab;
    layout.root=prune(layout.root)!;
  }else{
    layout.root=prune(layout.root)!;
    const next=group([tab]),leading=placement==="left"||placement==="top";
    const split:TaskSplit={kind:"split",id:id(),axis:placement==="left"||placement==="right"?"x":"y",ratio:.5,first:leading?next:target,second:leading?target:next};
    layout.root=replace(layout.root,target.id,split);
  }
  if(!taskGroups(layout.root).some(g=>g.id===layout.primaryGroupId))layout.primaryGroupId=taskGroups(layout.root)[0].id;
  return layout;
}
const GAP=8, MIN_W=252, MIN_H=210;
export function taskDockMin(node:TaskNode):{width:number;height:number}{
  if(node.kind==="group")return {width:MIN_W,height:MIN_H};
  const a=taskDockMin(node.first),b=taskDockMin(node.second);
  return node.axis==="x"?{width:a.width+b.width+GAP,height:Math.max(a.height,b.height)}:{width:Math.max(a.width,b.width),height:a.height+b.height+GAP};
}
const nodeElement=(tag:string,cls:string)=>{const el=document.createElement(tag);el.className=cls;return el;};
export function setupTaskDock(onDrop:(tab:string,target:string,placement:Placement,index:number)=>void,onResize:()=>void,onFitChange:()=>void){
  const panel=document.querySelector<HTMLElement>("#task-list-panel")!;
  const views=new Map<string,HTMLElement>();
  const canvas=nodeElement("div","task-dock-canvas");canvas.id="task-dock-canvas";
  const park=nodeElement("div","task-dock-park");park.hidden=true;
  const preview=nodeElement("div","task-dock-preview");preview.hidden=true;
  function collect(name:string,selectors:string[]){
    const wrapper=nodeElement("section","task-dock-view");wrapper.dataset.taskViewPane=name;
    for(const selector of selectors){const item=panel.querySelector<HTMLElement>(selector);if(item)wrapper.append(item);}
    views.set(name,wrapper);park.append(wrapper);
  }
  collect("table",["#task-empty","#task-table"]);
  collect("board",["#task-board-message","#task-board"]);
  collect("links",["#task-links"]);collect("timeline",["#task-timeline"]);
  panel.insertBefore(canvas,panel.querySelector("#task-more"));panel.append(park,preview);
  let layout:TaskDockLayout|undefined,signature="",collapsed=false,dockEnabled=false,dragId:string|undefined,raf=0;
  let active="table",fitSize="";
  const structure=(node:TaskNode):unknown=>node.kind==="group"?node:{id:node.id,axis:node.axis,first:structure(node.first),second:structure(node.second)};
  const measure=()=>{const top=canvas.getBoundingClientRect().top;canvas.style.setProperty("--task-dock-top",Math.max(0,top)+"px");return {width:canvas.clientWidth,height:Math.max(240,window.innerHeight-top-28)};};
  const fits=(value:TaskDockLayout)=>{const min=taskDockMin(value.root),size=measure();return size.width>=min.width&&size.height>=min.height;};
  function resize(node:TaskSplit,element:HTMLElement,ratio:number){
    const horizontal=node.axis==="x",extent=(horizontal?element.clientWidth:element.clientHeight)-GAP;
    const a=taskDockMin(node.first),b=taskDockMin(node.second);
    if(extent<=0)return;
    const min=(horizontal?a.width:a.height)/extent,max=1-(horizontal?b.width:b.height)/extent;
    node.ratio=Math.max(.05,Math.min(.95,Math.max(min,Math.min(max,ratio))));
    element.style.setProperty("--task-dock-ratio",String(node.ratio));
    const grip=element.querySelector<HTMLElement>(":scope > .task-dock-splitter")!;
    grip.setAttribute("aria-valuemin",String(Math.round(Math.max(.05,min)*100)));grip.setAttribute("aria-valuemax",String(Math.round(Math.min(.95,max)*100)));
    grip.setAttribute("aria-valuenow",String(Math.round(node.ratio*100)));
  }
  function clampChildren(node:TaskSplit,element:HTMLElement){
    // A parent's live width also changes the nested splitter's available
    // extent. Clamp the displayed tracks recursively, retaining the user's
    // preferred ratios so that widening the pane restores them.
    const children:[TaskNode,Element|undefined][]=[[node.first,element.children[0]],[node.second,element.children[2]]];
    for(const [child,view] of children)if(child.kind==="split"&&view instanceof HTMLElement){
      const preferred=child.ratio;resize(child,view,preferred);child.ratio=preferred;clampChildren(child,view);
    }
  }
  function separator(node:TaskSplit,element:HTMLElement){
    const grip=nodeElement("div","task-dock-splitter");grip.tabIndex=0;
    grip.setAttribute("role","separator");grip.setAttribute("aria-label","Изменить размер вкладок задач");
    grip.setAttribute("aria-orientation",node.axis==="x"?"vertical":"horizontal");grip.setAttribute("aria-valuemin","5");grip.setAttribute("aria-valuemax","95");
    grip.setAttribute("aria-valuenow",String(Math.round(node.ratio*100)));
    let pointer:number|undefined,original=0,pending:number|undefined,frame=0;
    const flush=()=>{frame=0;if(pending!==undefined){resize(node,element,pending);clampChildren(node,element);pending=undefined;}};
    const end=(commit:boolean)=>{if(pointer===undefined)return;const captured=pointer;pointer=undefined;cancelAnimationFrame(frame);frame=0;if(commit)flush();else {pending=undefined;resize(node,element,original);clampChildren(node,element);}
      if(grip.hasPointerCapture(captured))grip.releasePointerCapture(captured);
      document.documentElement.removeAttribute("data-task-dock-resizing");if(commit)onResize();
    };
    grip.addEventListener("pointerdown",event=>{if(event.button!==0||pointer!==undefined)return;event.preventDefault();pointer=event.pointerId;original=node.ratio;grip.setPointerCapture(pointer);document.documentElement.dataset.taskDockResizing=node.axis;grip.focus({preventScroll:true});});
    const ratioAt=(event:PointerEvent)=>{const rect=element.getBoundingClientRect(),horizontal=node.axis==="x";return ((horizontal?event.clientX-rect.left:event.clientY-rect.top)-GAP/2)/((horizontal?rect.width:rect.height)-GAP);};
    grip.addEventListener("pointermove",event=>{if(pointer!==event.pointerId)return;event.preventDefault();pending=ratioAt(event);if(!frame)frame=requestAnimationFrame(flush);});
    grip.addEventListener("pointerup",event=>{if(pointer===event.pointerId){pending=ratioAt(event);end(true);}});grip.addEventListener("pointercancel",()=>end(false));grip.addEventListener("lostpointercapture",()=>end(false));
    grip.addEventListener("keydown",event=>{if(event.key==="Escape"&&pointer!==undefined){end(false);return;}const previous=node.axis==="x"?"ArrowLeft":"ArrowUp",next=node.axis==="x"?"ArrowRight":"ArrowDown";if(event.key!==previous&&event.key!==next)return;event.preventDefault();resize(node,element,node.ratio+(event.key===previous?-.05:.05));clampChildren(node,element);onResize();});
    return grip;
  }
  function target(event:DragEvent){
    const group=(event.target instanceof Element?event.target.closest<HTMLElement>(".task-dock-group"):null);
    if(!group||!layout||!dragId)return;
    const current=taskGroups(layout.root).find(g=>g.id===group.dataset.dockGroup);if(!current)return;
    const rect=group.getBoundingClientRect(),x=event.clientX-rect.left,y=event.clientY-rect.top;
    const distances:[Placement,number][]=[["left",x/Math.min(90,rect.width*.25)],["right",(rect.width-x)/Math.min(90,rect.width*.25)],["top",y/Math.min(90,rect.height*.25)],["bottom",(rect.height-y)/Math.min(90,rect.height*.25)]];
    distances.sort((a,b)=>a[1]-b[1]);const placement=distances[0][1]<=1?distances[0][0]:"center";
    const proposed=moveTaskTab(layout,dragId,current.id,placement,current.tabs.length);
    return {group:current.id,placement,index:current.tabs.length,rect,blocked:!proposed||(placement!=="center"&&!fits(proposed))};
  }
  canvas.addEventListener("dragover",event=>{if(!dragId||collapsed||!dockEnabled)return;const hit=target(event);if(!hit)return;event.preventDefault();if(event.dataTransfer)event.dataTransfer.dropEffect=hit.blocked?"none":"move";
    const {rect,placement}=hit;preview.hidden=false;preview.classList.toggle("blocked",hit.blocked);
    const x=placement==="right"?rect.left+rect.width/2:rect.left,y=placement==="bottom"?rect.top+rect.height/2:rect.top;
    Object.assign(preview.style,{left:x+"px",top:y+"px",width:(placement==="left"||placement==="right"?rect.width/2:rect.width)+"px",height:(placement==="top"||placement==="bottom"?rect.height/2:rect.height)+"px"});
  });
  canvas.addEventListener("drop",event=>{const hit=target(event),tab=dragId;preview.hidden=true;if(!hit||!tab||hit.blocked)return;event.preventDefault();onDrop(tab,hit.group,hit.placement,hit.index);});
  canvas.addEventListener("dragleave",event=>{if(!(event.relatedTarget instanceof Node)||!canvas.contains(event.relatedTarget))preview.hidden=true;});
  function render(value:TaskDockLayout,selected:string,enabled:boolean,makeStrip:(group:TaskGroup)=>HTMLElement,disabled=false,hide=false){
    layout=value;active=selected;dockEnabled=enabled;canvas.hidden=hide;
    const groups=taskGroups(value.root);collapsed=groups.length>1&&!fits(value);
    const shown=enabled&&!collapsed?groups.map(g=>g.activeTabId):[selected];
    const split=enabled&&!collapsed&&groups.length>1;
    const key=JSON.stringify([enabled,collapsed,selected,groups.map(g=>[g.id,g.tabs,g.activeTabId]),split?structure(value.root):null,disabled]);
    if(key!==signature){
      signature=key;canvas.dataset.split=String(split);canvas.dataset.collapsed=String(collapsed);
      for(const wrapper of views.values())park.append(wrapper);
      const leaf=(g:TaskGroup,primary:boolean,activeId:string)=>{
        const area=nodeElement("section","task-dock-group");area.dataset.dockGroup=g.id;
        if(!primary&&split)area.append(makeStrip(g));
        const body=nodeElement("div","task-dock-body");const view=views.get(activeId);if(view)body.append(view);area.append(body);return area;
      };
      const walk=(node:TaskNode):HTMLElement=>{
        if(node.kind==="group")return leaf(node,node.id===value.primaryGroupId,node.activeTabId);
        const area=nodeElement("div","task-dock-split");area.dataset.axis=node.axis;area.dataset.splitId=node.id;area.style.setProperty("--task-dock-ratio",String(node.ratio));
        area.append(walk(node.first),separator(node,area),walk(node.second));return area;
      };
      const selectedGroup=groups.find(g=>g.tabs.includes(selected))??groups[0];
      canvas.replaceChildren(split?walk(value.root):leaf(selectedGroup,true,selected));
    }
    return {shown,collapsed};
  }
  const observe=()=>{
    if(raf)return;raf=requestAnimationFrame(()=>{raf=0;if(!layout||canvas.hidden||!dockEnabled||!canvas.clientWidth)return;const width=canvas.clientWidth;
      const next=taskGroups(layout.root).length>1&&!fits(layout);
      const size=width+":"+canvas.clientHeight;if(next!==collapsed){onFitChange();}else if(size!==fitSize){fitSize=size;for(const element of canvas.querySelectorAll<HTMLElement>(".task-dock-split")){const locate=(node:TaskNode):TaskSplit|undefined=>node.kind==="group"?undefined:node.id===element.dataset.splitId?node:locate(node.first)??locate(node.second);const split=locate(layout.root);if(split){const ratio=split.ratio;resize(split,element,ratio);split.ratio=ratio;}}}
    });
  };
  new ResizeObserver(observe).observe(panel);window.addEventListener("resize",observe);
  return {render,fits,startDrag(tab:string){dragId=tab;},stopDrag(){dragId=undefined;preview.hidden=true;},invalidate(){signature="";},get collapsed(){return collapsed;}};
}
