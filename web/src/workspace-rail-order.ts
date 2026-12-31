import {setupUniversalDrag,placePendingDragNode,type DragTarget} from "./universal-drag.js";
import type {SidebarTab} from "./workspace-view.js";
const keys:readonly SidebarTab[]=["overview","documents","tasks"];
type Snapshot={visibleTabs:SidebarTab[];tabOrder:SidebarTab[];tabsVersion:number};
type Destination={key:SidebarTab;side:"before"|"after"};
type Command={expectedVersion:number;source:SidebarTab;anchor:Destination};
type Source={key:SidebarTab;epoch:number;version:number;signature:string};
export type RailTransport={read(account:string):Promise<unknown>;move(cmd:Command,account:string):Promise<unknown>};
function isTab(v:unknown):v is SidebarTab{return keys.includes(v as SidebarTab);}
export function parseRail(v:unknown):Snapshot|undefined{
 if(!v||typeof v!=="object")return;const p=v as Partial<Snapshot>;
 if(!Array.isArray(p.visibleTabs)||p.visibleTabs.some(t=>!isTab(t))||new Set(p.visibleTabs).size!==p.visibleTabs.length||!Array.isArray(p.tabOrder)||p.tabOrder.length!==keys.length||p.tabOrder.some(t=>!isTab(t))||new Set(p.tabOrder).size!==keys.length||!Number.isSafeInteger(p.tabsVersion)||p.tabsVersion!<1)return;
 return {visibleTabs:[...p.visibleTabs],tabOrder:[...p.tabOrder],tabsVersion:p.tabsVersion!};
}
export function moveVisibleRail(order:readonly SidebarTab[],visible:readonly SidebarTab[],source:SidebarTab,d:Destination){
 if(source===d.key||!visible.includes(source)||!visible.includes(d.key))return;
 const arranged=order.filter(x=>visible.includes(x)&&x!==source),at=arranged.indexOf(d.key);if(at<0)return;
 arranged.splice(at+(d.side==="after"?1:0),0,source);let i=0;
 const next=order.map(x=>visible.includes(x)?arranged[i++]:x);
 if(next.some((x,i)=>x!==order[i]))return next;
}
/** Dormant adapter. Not mounted by production app until a separately reviewed
 * server capability and migration exist. The host owns authentication epoch,
 * tasks feature, legacy visibility serialization and refresh on account switch. */
export function setupWorkspaceRailOrder(nav:HTMLElement,transport:RailTransport,status:(message:string)=>void=()=>{},legacyVisible:()=>readonly SidebarTab[]=()=>keys){
 const buttons=Array.from(nav.querySelectorAll<HTMLButtonElement>(":scope > button[data-sidebar-tab]"));
 let snapshot:Snapshot|undefined,epoch=0,active=false,busy=false,taskEnabled=false,dragging=false,revision=0,account="";
 const get=(k:SidebarTab)=>buttons.find(b=>b.dataset.sidebarTab===k);
 const visible=()=>snapshot?.tabOrder.filter(k=>snapshot!.visibleTabs.includes(k)&&(k!=="tasks"||taskEnabled))??[];
 const signature=()=>JSON.stringify([snapshot,taskEnabled]);
 const render=()=>{if(dragging)return;const order=snapshot?.tabOrder??keys;
   for(const k of order){const b=get(k);if(!b)continue;nav.append(b);b.hidden=snapshot?!visible().includes(k):!legacyVisible().includes(k)||(k==="tasks"&&!taskEnabled);if(!snapshot||busy||!active||b.hidden||visible().length<2){delete b.dataset.dragHandle;b.removeAttribute("aria-keyshortcuts");}else{b.dataset.dragHandle="";b.setAttribute("aria-keyshortcuts","Alt+ArrowUp Alt+ArrowDown Alt+ArrowLeft Alt+ArrowRight");}}
 };
 function capture(k:SidebarTab):Source|undefined{if(!active||busy||!snapshot||!visible().includes(k)||visible().length<2)return;return {key:k,epoch,version:snapshot.tabsVersion,signature:signature()};}
 const safe=(s:Source)=>active&&!busy&&snapshot&&s.epoch===epoch&&s.version===snapshot.tabsVersion&&s.signature===signature();
 function destination(s:Source,d:Destination){if(!safe(s)||!snapshot)return;return moveVisibleRail(snapshot.tabOrder,visible(),s.key,d);}
 async function refresh(){const id=++revision,run=epoch;
   try{const p=parseRail(await transport.read(account));if(active&&run===epoch&&id===revision){snapshot=p;render();return !!p;}}catch{if(active&&run===epoch&&id===revision){snapshot=undefined;render();}}return false;
 }
 async function commit(s:Source,d:Destination){const next=destination(s,d);if(!next||!snapshot)return false;
   busy=true;const run=epoch,version=snapshot.tabsVersion;
   try{const p=parseRail(await transport.move({expectedVersion:version,source:s.key,anchor:d},account));if(!active||run!==epoch)return false;
     // Exact acknowledged order; any changed visibility or version implies a
     // concurrent writer and is refreshed, never interpreted as success.
     if(!p||p.tabsVersion!==version+1||JSON.stringify(p.tabOrder)!==JSON.stringify(next)||JSON.stringify([...p.visibleTabs].sort())!==JSON.stringify([...snapshot.visibleTabs].sort()))throw Error("rail ACK mismatch");
     snapshot=p;return true;
   }catch{if(active&&run===epoch){status("Rail order not saved; refreshed current settings.");await refresh();}return false;}
   finally{if(active&&run===epoch){busy=false;render();}}
 }
 const drag=setupUniversalDrag<Source,Destination>({
  source(el){const b=el.closest<HTMLButtonElement>("button[data-sidebar-tab]");if(!b||!buttons.includes(b)||b.hidden||!isTab(b.dataset.sidebarTab))return;const s=capture(b.dataset.sidebarTab);return s?{element:b,value:s,label:b.getAttribute("aria-label")??s.key}:undefined;},
  target(s,p,hit):DragTarget<Destination>|undefined{const b=hit?.closest<HTMLButtonElement>("button[data-sidebar-tab]");if(!b||!buttons.includes(b)||b.hidden||!isTab(b.dataset.sidebarTab))return;
   const r=b.getBoundingClientRect(),other=visible().map(get).find(v=>v&&v!==b&&!v.hidden)?.getBoundingClientRect();if(!other)return;
   const horizontal=Math.abs(other.left-r.left)>Math.abs(other.top-r.top);const side=(horizontal?p.x>r.left+r.width/2:p.y>r.top+r.height/2)?"after":"before";
   const d={key:b.dataset.sidebarTab,side} as Destination;if(!destination(s,d))return;
   const rect=horizontal?{left:(side==="before"?r.left:r.right)-1,top:r.top,width:2,height:r.height}:{left:r.left,top:(side==="before"?r.top:r.bottom)-1,width:r.width,height:2};
   return {value:d,key:d.key+":"+d.side,rect,kind:"line",visual:()=>{const source=get(s.key);return source&&destination(s,d)?placePendingDragNode(source,nav,d.side==="before"?b:b.nextSibling):undefined;}};},
  onStart(){dragging=true;},onSettled(){dragging=false;render();},commit,
  announce(phase,title){if(phase==="grabbed"||phase==="cancelled"||phase==="moved")status(({grabbed:"Moving",cancelled:"Move cancelled",moved:"Order saved"})[phase]+": "+title);}
 });
 const controller=new AbortController();nav.addEventListener("keydown",e=>{if(!e.altKey||!['ArrowUp','ArrowDown','ArrowLeft','ArrowRight'].includes(e.key))return;const b=(e.target as Element)?.closest<HTMLButtonElement>("button[data-sidebar-tab]");if(!b||!buttons.includes(b)||!isTab(b.dataset.sidebarTab))return;const s=capture(b.dataset.sidebarTab);if(!s)return;const shown=visible(),back=e.key==="ArrowUp"||e.key==="ArrowLeft",target=shown[shown.indexOf(s.key)+(back?-1:1)];if(!target)return;e.preventDefault();void commit(s,{key:target,side:back?"before":"after"}).then(()=>b.focus({preventScroll:true}));},{signal:controller.signal});
 return {async start(tasks:boolean,authenticatedAccount:string){active=false;epoch++;revision++;snapshot=undefined;busy=false;drag.reset();taskEnabled=tasks;account=authenticatedAccount;active=!!account;render();return refresh();},
   clear(){active=false;account="";epoch++;revision++;snapshot=undefined;busy=false;drag.reset();render();},
   // Call before applying a legacy visibility change or feature toggle; all
   // outstanding drag callbacks are fenced, then reload after writer settles.
   invalidate(){epoch++;revision++;snapshot=undefined;busy=false;drag.reset();render();},
   async reload(tasks:boolean){taskEnabled=tasks;return refresh();},
   destroy(){active=false;epoch++;controller.abort();drag.destroy();snapshot=undefined;render();}};
}
