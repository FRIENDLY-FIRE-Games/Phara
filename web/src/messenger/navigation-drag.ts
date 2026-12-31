import {setupUniversalDrag,placePendingDragNode,type DragTarget} from "../universal-drag.js";
import {channelName,isUngrouped,moveCategory,moveChannel,type Category,type Channel,type Preferences} from "./model.js";
type Snapshot={epoch:number;ready:boolean;prefs:Preferences;channels:readonly Channel[]};
type Item={kind:"category"|"channel";id:string;epoch:number;version:number;layout:string;authority:string;committing:boolean;expanded:Set<string>;element:HTMLElement};
type Destination={target:string;before?:string};
type Options={sidebar:HTMLElement;categories:HTMLElement;direct:HTMLElement;snapshot():Snapshot|undefined;save(next:Preferences):Promise<boolean>;render():void;expand(category:Category,section:HTMLElement):void};
const order=(p:Preferences)=>JSON.stringify([p.categories.map(c=>[c.id,c.channelIds]),p.directOrder]);
const layout=(p:Preferences)=>JSON.stringify(p);
const authority=(channels:readonly Channel[])=>JSON.stringify(channels.filter(c=>c.member).map(c=>[c.id,c.kind,c.visibility,c.version,c.creatorId,c.canManage,c.peer?.accountId]).sort((a,b)=>String(a[0]).localeCompare(String(b[0]))));

/** Existing account navigation preferences are the only persistence authority.
 * The visual gesture never grants membership or moves a direct conversation
 * into a channel category. */
export function setupMessengerNavigationDrag(o:Options){
  let active:Item|undefined;
  const live=document.createElement("div");live.dataset.universalDragLive="";live.setAttribute("role","status");live.setAttribute("aria-live","polite");o.sidebar.append(live);
  const channel=(s:Snapshot,id:string)=>s.channels.find(c=>c.member&&c.id===id);
  function safe(item:Item,s:Snapshot|undefined,checkReady=true){
    return !!s&&(!checkReady||s.ready)&&s.epoch===item.epoch&&authority(s.channels)===item.authority&&
      (item.committing||s.prefs.version===item.version&&layout(s.prefs)===item.layout);
  }
  function propose(s:Snapshot,item:Item,d:Destination){
    let next:Preferences;
    if(item.kind==="category"){
      if(!s.prefs.categories.some(c=>c.id===item.id&&!isUngrouped(c))||d.before===item.id)return;
      next=moveCategory(s.prefs,item.id,d.before);
    }else{
      const source=channel(s,item.id);if(!source||(source.kind==="direct")!==(d.target==="direct"))return;
      next=moveChannel(s.prefs,item.id,d.target,d.before);
    }
    if(order(next)===order(s.prefs))return;
    if(item.kind==="channel"&&item.expanded.has(d.target))next={...next,categories:next.categories.map(c=>c.id===d.target?{...c,collapsed:false}:c)};
    return next;
  }
  function rectFor(element:HTMLElement,edge?:"before"|"after"){
    const r=element.getBoundingClientRect(),host=(o.direct.contains(element)?o.direct:o.categories).getBoundingClientRect(),side=o.sidebar.getBoundingClientRect();
    const left=Math.max(0,side.left,host.left,r.left),right=Math.min(innerWidth,side.right,host.right,r.right),minY=Math.max(0,host.top,side.top),maxY=Math.min(innerHeight,host.bottom,side.bottom);
    if(right<=left)return;
    if(edge){const y=edge==="before"?r.top:r.bottom;if(y<minY-1||y>maxY+1)return;return {left,top:Math.max(minY,Math.min(maxY-2,y-1)),width:right-left,height:2};}
    const top=Math.max(minY,r.top),bottom=Math.min(maxY,r.bottom);if(bottom<=top)return;return {left,top,width:right-left,height:bottom-top};
  }
  function pendingNavigation(item:Item,d:Destination){
    const s=o.snapshot();if(active!==item||!safe(item,s)||!s||!propose(s,item,d))return;
    const section=(id:string)=>Array.from(o.categories.querySelectorAll<HTMLElement>(":scope > .messenger-category")).find(el=>el.dataset.categoryId===id);
    const row=(id:string)=>Array.from(o.sidebar.querySelectorAll<HTMLElement>(".messenger-row[data-channel-id]")).find(el=>el.dataset.channelId===id);
    const categoryFirst=(id:string)=>section(id)??Array.from(o.categories.children).find(el=>el instanceof HTMLElement&&el.dataset.group===id) as HTMLElement|undefined;
    const nextCategory=(id:string)=>{const index=s.prefs.categories.findIndex(c=>c.id===id);return s.prefs.categories.slice(index+1).map(c=>categoryFirst(c.id)).find(Boolean);};
    if(item.kind==="category"){
      const wrap=item.element.parentElement;if(!wrap||wrap.parentElement!==o.categories)return;
      const anchor=d.before?categoryFirst(d.before)??nextCategory(d.before):undefined;
      return placePendingDragNode(wrap,o.categories,anchor??null);
    }
    let dest:HTMLElement|undefined,anchor:HTMLElement|undefined;
    if(d.target==="direct"){dest=o.direct;anchor=d.before?row(d.before):undefined;}
    else{const cat=s.prefs.categories.find(c=>c.id===d.target);if(!cat)return;
      if(isUngrouped(cat)){dest=o.categories;anchor=d.before?row(d.before):nextCategory(cat.id);}
      else{dest=section(cat.id);anchor=d.before?row(d.before):undefined;}}
    if(!dest||anchor&&anchor.parentElement!==dest)return;
    // Do not change data-group or handlers using the confirmed preferences.
    // This inert pending row is visible but cannot act on a tentative group.
    return placePendingDragNode(item.element,dest,anchor??null);
  }
  function reset(){const source=active;active=undefined;source?.element.parentElement?.removeAttribute("data-messenger-drag-category");drag.reset();live.textContent="";}
  const drag=setupUniversalDrag<Item,Destination>({
    source(element){
      const s=o.snapshot();if(!s?.ready)return;
      const row=element.closest<HTMLElement>(".messenger-row[data-channel-id]"),head=element.closest<HTMLElement>(".messenger-category-heading[data-category-head]");
      const node=row??head;if(!node||!o.sidebar.contains(node))return;
      const kind=row?"channel":"category",id=row?.dataset.channelId??head?.dataset.categoryHead;if(!id)return;
      const found=row?channel(s,id):s.prefs.categories.find(c=>c.id===id&&!isUngrouped(c));if(!found)return;
      return {element:node,value:{kind,id,epoch:s.epoch,version:s.prefs.version,layout:layout(s.prefs),authority:authority(s.channels),committing:false,expanded:new Set(),element:node},label:row?channelName(found as Channel):(found as Category).name};
    },
    target(item,p,hit):DragTarget<Destination>|undefined{
      const s=o.snapshot();if(!safe(item,s)||!s||!hit||!o.sidebar.contains(hit))return;
      const make=(destination:Destination,element:HTMLElement,edge?:"before"|"after",expand?:()=>void):DragTarget<Destination>|undefined=>{
        if(!propose(s,item,destination))return;const rect=rectFor(element,edge);if(!rect)return;
        return {value:destination,key:destination.target+":"+(destination.before??"end")+":"+(edge??"inside"),rect,kind:edge?"line":"container",expand,visual:()=>pendingNavigation(item,destination)};
      };
      const row=hit.closest<HTMLElement>(".messenger-row[data-channel-id]"),section=hit.closest<HTMLElement>(".messenger-category[data-category-id]"),head=hit.closest<HTMLElement>(".messenger-category-heading[data-category-head]");
      if(item.kind==="category"){
        const target=section?.querySelector<HTMLElement>(".messenger-category-heading[data-category-head]"),id=target?.dataset.categoryHead;
        if(!target||!section||!id||id===item.id)return;
        const index=s.prefs.categories.findIndex(c=>c.id===id&&!isUngrouped(c));if(index<0)return;
        const after=p.y>target.getBoundingClientRect().top+target.offsetHeight/2;
        return make({target:id,before:after?s.prefs.categories[index+1]?.id:id},section,after?"after":"before");
      }
      if(row){
        const id=row.dataset.channelId!,group=row.dataset.group!,source=channel(s,item.id),destinationChannel=channel(s,id);
        if(!source||!destinationChannel||item.id===id||(source.kind==="direct")!==(group==="direct"))return;
        const ids=group==="direct"?s.prefs.directOrder:s.prefs.categories.find(c=>c.id===group)?.channelIds;
        const index=ids?.indexOf(id)??-1;if(!ids||index<0)return;
        const after=p.y>row.getBoundingClientRect().top+row.offsetHeight/2;
        return make({target:group,before:after?ids[index+1]:id},row,after?"after":"before");
      }
      if(head&&section&&channel(s,item.id)?.kind!=="direct"){
        const cat=s.prefs.categories.find(c=>c.id===head.dataset.categoryHead&&!isUngrouped(c));if(!cat)return;
        const expand=cat.collapsed&&cat.channelIds.length&&!item.expanded.has(cat.id)?()=>{
          const latest=o.snapshot();if(active!==item||!safe(item,latest)||!section.isConnected)return;
          item.expanded.add(cat.id);o.expand(cat,section);
        }:undefined;
        return make({target:cat.id},head,undefined,expand);
      }
    },
    onStart(item){active=item;if(item.kind==="category")item.element.parentElement?.setAttribute("data-messenger-drag-category","");},
    onPending(item){item.element.parentElement?.removeAttribute("data-messenger-drag-category");},
    onSettled(item){
      item.element.parentElement?.removeAttribute("data-messenger-drag-category");
      if(active!==item)return;const keepFocus=document.activeElement===document.body||item.element.contains(document.activeElement),categoriesScroll=o.categories.scrollTop,directScroll=o.direct.scrollTop;active=undefined;o.render();o.categories.scrollTop=categoriesScroll;o.direct.scrollTop=directScroll;
      const key=item.kind+":"+item.id;
      if(keepFocus)Array.from(o.sidebar.querySelectorAll<HTMLElement>("[data-focus-key]")).find(control=>control.dataset.focusKey===key)?.focus({preventScroll:true});
    },
    async commit(item,destination){
      const s=o.snapshot();if(!safe(item,s)||!s)return false;const next=propose(s,item,destination);if(!next)return false;
      item.committing=true;return o.save(next);
    },
    scrollContainers(_p,hit){if(!hit||!o.sidebar.contains(hit))return [];return [o.categories,o.direct].filter(el=>el.contains(hit)&&(el.scrollHeight>el.clientHeight||el.scrollWidth>el.clientWidth));},
    announce(phase,title){const msg={grabbed:"Перенос:",target:"Доступное место для:",cancelled:"Перенос отменён:",moved:"Порядок сохранён:",failed:"Не удалось сохранить порядок:"};live.textContent=msg[phase]+" "+title;}
  });
  return {active:()=>!!active,reset,
    // Any membership/authority change must scrub old DOM immediately; harmless
    // unread refreshes and successful placement ACKs can wait for settlement.
    beforeRender(){if(!active)return true;if(!safe(active,o.snapshot(),false)){reset();return true;}return false;}
  };
}
