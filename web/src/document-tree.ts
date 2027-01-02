import { withIcon } from "./ui-icon.js";
import {accessFailure} from "./workspace-refresh.js";
import {attachEmojiInput,emojiText,emojiTextFallback} from "./emoji-picker.js";
import type {Request} from "./library-request.js";
import {documentHref} from "./document-link.js";
import {setupUniversalDrag, placePendingDragNode, type DragTarget} from "./universal-drag.js";
export type TreeKind="root"|"folder"|"document";
export type TreeRef={kind:TreeKind;id:number};
export type TreeNode=TreeRef & {kind:"folder"|"document";title:string;published:boolean;parentKind:TreeKind;parentId:number;hasChildren:boolean};
type Page={nodes:TreeNode[];next:string|null};
type Branch={nodes:TreeNode[];next:string|null;loading:boolean;paged?:boolean;rankToken?:string};
type Scope={space:string;writable:boolean;accountId?:number};
type RankedPage={nodes:TreeNode[];orderToken:string};
type RankCommand={parent:TreeRef;node:TreeRef;anchor:TreeRef;side:"before"|"after";orderToken:string};
type CrossRankCommand={expectedParent:TreeRef;parent:TreeRef;node:TreeRef;anchor:TreeRef;side:"before"|"after";sourceOrderToken:string;targetOrderToken:string};
type CrossRankResult={source:RankedPage;target:RankedPage;node:TreeNode};
// Dormant host-supplied capability only. Production setup does not pass it.
export type TreeRankTransport={read(scope:Scope,parent:TreeRef,signal?:AbortSignal):Promise<RankedPage|undefined>;move(scope:Scope,command:RankCommand):Promise<RankedPage>;crossMove?(scope:Scope,command:CrossRankCommand):Promise<CrossRankResult>};
const root:TreeRef={kind:"root",id:0};
const key=(r:TreeRef)=>r.kind+":"+r.id;
const parent=(n:TreeNode):TreeRef=>({kind:n.parentKind,id:n.parentId});
const same=(a:TreeRef|undefined,b:TreeRef|undefined)=>Boolean(a&&b&&key(a)===key(b));
const label=(n:TreeNode)=>n.title;
const refFromKey=(value:string):TreeRef|undefined=>{const [kind,id]=value.split(":");return (kind==="folder"||kind==="document")&&Number.isSafeInteger(Number(id))&&Number(id)>0?{kind,id:Number(id)}:undefined;};
const msg=(error:unknown)=>({"tree-cycle":"Нельзя вложить раздел в самого себя или его потомка.","tree-conflict":"Структура изменилась в другой вкладке. Обновите дерево и повторите.","library-access":"Документ или папка больше недоступны.","library-read-only":"Нужно право редактора.","folder-name":"Введите название до 100 символов."}[error instanceof Error?error.message:""]??"Не удалось обновить дерево. Повторите попытку.");
function el<K extends keyof HTMLElementTagNameMap>(tag:K,cls="",text=""){const node=document.createElement(tag);node.className=cls;node.textContent=text;return node;}
function button(text:string,label:string,action:()=>void,cls=""){const node=el("button",cls,text);node.type="button";node.setAttribute("aria-label",label);node.title=label;node.addEventListener("click",action);return node;}

export function setupDocumentTree(api:Request,callbacks:{open:(node:TreeNode)=>void;create:(kind:"folder"|"document",parent:TreeRef)=>void;renameDocument:(node:TreeNode)=>void;moved:(node:TreeNode)=>void},ranked?:TreeRankTransport){
 const list=document.querySelector<HTMLUListElement>("#library-documents")!,empty=document.querySelector<HTMLElement>("#library-empty")!;
 const feedback=document.querySelector<HTMLElement>("#library-tree-feedback")!,toggle=document.querySelector<HTMLButtonElement>("#library-tree-toggle")!,body=document.querySelector<HTMLElement>("#library-tree-body")!;
 const menu=el("div","document-tree-menu");menu.hidden=true;menu.setAttribute("role","group");document.body.append(menu);
 const moveDialog=el("dialog","form-dialog document-tree-dialog"),moveHeading=el("h2","","Переместить"),moveCrumb=el("p","task-note"),moveFeedback=el("p","feedback"),moveList=el("ul","tree-move-list");moveFeedback.setAttribute("role","status");const movePlacement=el("select"),movePlacementLabel=el("label","","Положение в разделе");movePlacement.dataset.treeRankPlacement="";movePlacementLabel.hidden=true;movePlacementLabel.append(movePlacement);
 const moveHere=button("Переместить сюда","Переместить в выбранное место",()=>void submitMove(),"button-primary"),moveUp=withIcon(button("","На уровень выше",()=>void moveBack()),"up","Выше"),moveCancel=button("Отмена","Отменить перемещение",()=>moveDialog.close(),"button-quiet"),moveActions=el("div","action-row");moveActions.append(moveCancel,moveHere);moveDialog.append(moveHeading,moveCrumb,moveUp,moveList);if(ranked?.crossMove)moveDialog.append(movePlacementLabel);moveDialog.append(moveFeedback,moveActions);document.body.append(moveDialog);
 const renameDialog=el("dialog","form-dialog document-tree-dialog"),renameHeading=el("h2","","Переименовать папку"),renameForm=el("form"),renameInput=el("input"),renameLabel=el("label","","Название"),renameError=el("p","feedback"),renameActions=el("div","action-row");renameInput.required=true;renameInput.maxLength=100;renameLabel.append(renameInput);attachEmojiInput(renameInput,api);renameError.setAttribute("role","status");const renameSave=el("button","button-primary","Сохранить");renameSave.type="submit";renameActions.append(button("Отмена","Отмена",()=>renameDialog.close(),"button-quiet"),renameSave);renameForm.append(renameLabel,renameError,renameActions);renameDialog.append(renameHeading,renameForm);document.body.append(renameDialog);
 let scope:Scope|undefined,generation=0,expanded=new Set<string>(),selected:TreeRef|undefined,focused:TreeRef|undefined,branches=new Map<string,Branch>(),nodes=new Map<string,TreeNode>(),menuAnchor:HTMLElement|undefined,menuNode:TreeNode|undefined;
 type TreeDrag={node:TreeNode;ticket:number;row:HTMLElement;rankToken?:string;committing?:boolean};
 type Target={container:TreeRef}|{rank:RankCommand}|{crossRank:CrossRankCommand};
 const hoverMounts=new Map<string,{value:TreeDrag;children:HTMLElement;level:number}>();
 let dragging:TreeDrag|undefined,rankKeyboardBusy=false;let moveSource:TreeNode|undefined,moveTrail:TreeRef[]=[root],moveTicket=0,moveNext:string|null=null,moveBusy=false,renameNode:TreeNode|undefined,moveSourceRankToken:string|undefined,moveTargetRankToken:string|undefined;
 const url=()=>`/api/spaces/${scope!.space}/library/tree`;
 const query=(ref:TreeRef,after?:string|null)=>`?${new URLSearchParams({kind:ref.kind,...(ref.id?{id:String(ref.id)}:{}),...(after?{after}:{})})}`;
 const storageKey=()=>scope?.accountId?`phara:document-tree:v1:${scope.accountId}:${scope.space}`:undefined;
 function save(){const k=storageKey();if(k)try{localStorage.setItem(k,JSON.stringify([...expanded].slice(0,1000)));}catch{}}
 function restore(){expanded.clear();const k=storageKey();if(k)try{const data:unknown=JSON.parse(localStorage.getItem(k)??"[]");if(Array.isArray(data))for(const item of data.slice(0,1000)){if(typeof item==="string"&&refFromKey(item))expanded.add(item);}}catch{}}
 function info(text:string){feedback.hidden=!text;feedback.textContent=text;}
 function closeMenu(){menu.hidden=true;menu.replaceChildren();if(menuAnchor)menuAnchor.setAttribute("aria-expanded","false");menuAnchor=undefined;menuNode=undefined;}
 function closeDialogs(){drag.reset();closeMenu();if(moveDialog.open)moveDialog.close();if(renameDialog.open)renameDialog.close();moveSource=undefined;renameNode=undefined;moveTicket++;dragging=undefined;}
 function toggleBody(){const hidden=!body.hidden;if(hidden)drag.cancel();body.hidden=hidden;toggle.setAttribute("aria-expanded",String(!hidden));toggle.title=hidden?"Показать дерево":"Свернуть дерево";toggle.setAttribute("aria-label",toggle.title);}
 toggle.addEventListener("click",toggleBody);
 document.addEventListener("pointerdown",e=>{if(menuAnchor&&e.target instanceof Node&&!menu.contains(e.target)&&!menuAnchor.contains(e.target))closeMenu();});
 document.addEventListener("keydown",e=>{if(e.key==="Escape"&&!menu.hidden){e.preventDefault();const previous=menuAnchor;closeMenu();previous?.focus();}});
 window.addEventListener("resize",closeMenu);document.addEventListener("scroll",e=>{if(menuAnchor&&e.target instanceof Node&&!menu.contains(e.target))closeMenu();},true);
 function menuFor(node:TreeNode,anchor:HTMLElement){
  if(menuAnchor===anchor){closeMenu();return;}closeMenu();menuAnchor=anchor;menuNode=node;anchor.setAttribute("aria-expanded","true");menu.hidden=false;
  const item=(text:string,action:()=>void)=>button(text,text,()=>{closeMenu();action();},"button-quiet");
  if(scope?.writable){menu.append(item("Новый документ внутри",()=>callbacks.create("document",node)),item("Новая папка внутри",()=>callbacks.create("folder",node)),item("Переименовать",()=>{if(node.kind==="document")callbacks.renameDocument(node);else{renameNode=node;renameHeading.textContent="Переименовать папку";renameInput.value=node.title;renameError.textContent="";renameDialog.showModal();renameInput.select();}}),item("Переместить…",()=>void openMove(node)));}
  if(node.kind==="document")menu.append(item("Копировать ссылку",()=>{const href=new URL(documentHref({spaceId:Number(scope!.space),documentId:node.id}),location.origin).href;void navigator.clipboard.writeText(href).then(()=>info("Ссылка скопирована.")).catch(()=>info(href));}));
  if(!menu.childElementCount){closeMenu();return;}
  const rect=anchor.getBoundingClientRect(),width=menu.offsetWidth,height=menu.offsetHeight;menu.style.left=Math.max(8,Math.min(innerWidth-width-8,rect.right-width))+"px";menu.style.top=Math.max(8,Math.min(innerHeight-height-8,rect.bottom+4))+"px";menu.querySelector("button")?.focus();
 }
 function validRankPage(page:RankedPage,ref:TreeRef){return ref.kind!=="root"&&typeof page.orderToken==="string"&&page.orderToken.length>0&&page.orderToken.length<=256&&Array.isArray(page.nodes)&&page.nodes.length<=250&&page.nodes.every(n=>n&&typeof n.title==="string"&&refFromKey(key(n))&&same(parent(n),ref))&&new Set(page.nodes.map(key)).size===page.nodes.length;}
 function rankedCommand(value:TreeDrag,anchor:TreeNode,side:"before"|"after"):RankCommand|undefined{
  const p=parent(value.node),branch=branches.get(key(p));if(!ranked||!scope?.writable||body.hidden||value.ticket!==generation||p.kind==="root"||!value.rankToken||branch?.rankToken!==value.rankToken||branch.loading||branch.next||!same(p,parent(anchor))||same(value.node,anchor))return;
  const order=branch.nodes.map(key),source=key(value.node),index=order.indexOf(source);if(index<0||!order.includes(key(anchor)))return;const next=order.filter(x=>x!==source);next.splice(next.indexOf(key(anchor))+(side==="after"?1:0),0,source);if(next.every((x,i)=>x===order[i]))return;
  return {parent:p,node:{kind:value.node.kind,id:value.node.id},anchor:{kind:anchor.kind,id:anchor.id},side,orderToken:value.rankToken};
 }
 async function reorder(value:TreeDrag,c:RankCommand){const anchor=nodes.get(key(c.anchor)),command=anchor&&rankedCommand(value,anchor,c.side);if(!command||!scope||!ranked)return false;const ticket=generation,branch=branches.get(key(c.parent));if(!branch)return false;
  const expected=branch.nodes.map(key).filter(x=>x!==key(c.node));expected.splice(expected.indexOf(key(c.anchor))+(c.side==="after"?1:0),0,key(c.node));
  try{const response=await ranked.move({...scope},command);if(ticket!==generation||branches.get(key(c.parent))!==branch)return false;if(!validRankPage(response,c.parent)||JSON.stringify(response.nodes.map(key))!==JSON.stringify(expected))throw Error("tree-conflict");branch.nodes=response.nodes;branch.rankToken=response.orderToken;for(const node of response.nodes)nodes.set(key(node),node);return true;}
  catch(error){if(ticket===generation){branch.rankToken=undefined;info(msg(error));await load(c.parent,false,true);}return false;}
 }
 function crossRankCommand(value:TreeDrag,anchor:TreeNode,side:"before"|"after"):CrossRankCommand|undefined{
  const from=parent(value.node),to=parent(anchor),source=branches.get(key(from)),target=branches.get(key(to));
  if(!ranked?.crossMove||!scope?.writable||body.hidden||value.ticket!==generation||from.kind==="root"||to.kind==="root"||same(from,to)||!value.rankToken||source?.rankToken!==value.rankToken||!target?.rankToken||source.loading||target.loading||source.next||target.next||target.nodes.length>=250||!source.nodes.some(n=>same(n,value.node))||!target.nodes.some(n=>same(n,anchor))||!validTarget(value,to))return;
  return {expectedParent:from,parent:to,node:{kind:value.node.kind,id:value.node.id},anchor:{kind:anchor.kind,id:anchor.id},side,sourceOrderToken:value.rankToken,targetOrderToken:target.rankToken};
 }
 async function crossReorder(value:TreeDrag,c:CrossRankCommand){const anchor=nodes.get(key(c.anchor)),command=anchor&&crossRankCommand(value,anchor,c.side);if(!command||command.sourceOrderToken!==c.sourceOrderToken||command.targetOrderToken!==c.targetOrderToken||!scope||!ranked?.crossMove)return false;
  const ticket=generation,source=branches.get(key(c.expectedParent)),target=branches.get(key(c.parent));if(!source||!target)return false;
  const sourceExpected=source.nodes.map(key).filter(x=>x!==key(c.node)),targetExpected=target.nodes.map(key);targetExpected.splice(targetExpected.indexOf(key(c.anchor))+(c.side==="after"?1:0),0,key(c.node));
  try{const response=await ranked.crossMove({...scope},command);if(ticket!==generation||branches.get(key(c.expectedParent))!==source||branches.get(key(c.parent))!==target)return false;
   if(!response||!validRankPage(response.source,c.expectedParent)||!validRankPage(response.target,c.parent)||!same(response.node,c.node)||!same(parent(response.node),c.parent)||JSON.stringify(response.source.nodes.map(key))!==JSON.stringify(sourceExpected)||JSON.stringify(response.target.nodes.map(key))!==JSON.stringify(targetExpected))throw Error("tree-conflict");
   source.nodes=response.source.nodes;source.rankToken=response.source.orderToken;target.nodes=response.target.nodes;target.rankToken=response.target.orderToken;
   for(const node of [...source.nodes,...target.nodes])nodes.set(key(node),node);const from=nodes.get(key(c.expectedParent)),to=nodes.get(key(c.parent));if(from)from.hasChildren=Boolean(source.nodes.length);if(to)to.hasChildren=true;expanded.add(key(c.parent));save();callbacks.moved(response.node);return true;
  }catch(error){if(ticket===generation){source.rankToken=target.rankToken=undefined;info(msg(error));await load(c.expectedParent,false,true);if(ticket===generation)await load(c.parent,false,true);}return false;}
 }
 function wantedBranch(ref:TreeRef){let branch=branches.get(key(ref));if(!branch){branch={nodes:[],next:null,loading:false};branches.set(key(ref),branch);}return branch;}
 async function load(ref:TreeRef,append=false,force=false,signal?:AbortSignal){
  if(!scope||signal?.aborted)return;const ticket=generation,branch=wantedBranch(ref);
  if(branch.loading||signal&&branch.paged||(!append&&!force&&branch.nodes.length))return;if(append&&!branch.next)return;
  branch.loading=true;if(ranked&&!append)branch.rankToken=undefined;const original=new Set(branch.nodes.map(key));if(!signal)render();
  try{const rank=ranked&&ref.kind!=="root"&&!append?await ranked.read({...scope},ref,signal):undefined;if(signal?.aborted||ticket!==generation||!scope||branches.get(key(ref))!==branch)return;const validRank=rank&&validRankPage(rank,ref);const response=validRank?{nodes:rank.nodes,next:null}:await api<Page>(url()+query(ref,append?branch.next:null),undefined,"GET",signal);if(signal?.aborted||ticket!==generation||branches.get(key(ref))!==branch)return;branch.rankToken=validRank?rank.orderToken:undefined;
   const old=validRank?[]:append?branch.nodes:branch.nodes.filter(node=>!original.has(key(node)));const map=new Map(old.map(node=>[key(node),node]));for(const node of response.nodes??[]){nodes.set(key(node),node);map.set(key(node),node);}branch.nodes=[...map.values()];branch.next=response.next;branch.paged=append;if(ref.kind!=="root"){const owner=nodes.get(key(ref));if(owner)owner.hasChildren=Boolean(branch.nodes.length||branch.next);}
  }catch(error){if(!signal?.aborted&&ticket===generation){if(signal&&accessFailure(error))throw error;info(msg(error));}}
  finally{if(ticket===generation&&branches.get(key(ref))===branch){branch.loading=false;const mount=hoverMounts.get(key(ref));if(mount&&mount.value===dragging&&mount.children.isConnected)renderBranch(mount.children,ref,mount.level);if(!signal?.aborted)render();}}
  if(signal?.aborted||ticket!==generation)return;
  for(const node of branch.nodes)if(expanded.has(key(node))&&node.hasChildren&&!branches.has(key(node)))void load(node);
 }
 function expandedState(node:TreeNode){return expanded.has(key(node));}
 async function expand(node:TreeNode){expanded.add(key(node));save();if(!branches.has(key(node)))await load(node);else render();}
 function collapse(node:TreeNode){expanded.delete(key(node));save();render();}
 function rowNode(node:TreeNode,level:number):HTMLLIElement{
  const li=el("li","document-tree-item");li.dataset.treeKind=node.kind;li.dataset.treeId=String(node.id);li.setAttribute("role","treeitem");li.setAttribute("aria-level",String(level));li.setAttribute("aria-selected",String(same(selected,node)));if(node.hasChildren)li.setAttribute("aria-expanded",String(expandedState(node)));
  const row=el("div","document-tree-row");row.style.setProperty("--tree-depth",String(Math.min(level-1,12)));if(!node.published&&node.kind==="document")row.classList.add("tree-draft");if(same(selected,node))row.classList.add("tree-current");
  const disclosure=button("",`${expandedState(node)?"Свернуть":"Развернуть"} ${label(node)}`,()=>{if(expandedState(node))collapse(node);else void expand(node);},"tree-disclosure");if(node.hasChildren)withIcon(disclosure,expandedState(node)?"chevron-down":"chevron-right");disclosure.disabled=!node.hasChildren;disclosure.tabIndex=-1;row.append(disclosure);
  const open=button("",emojiTextFallback(node.title),()=>{focused=node;callbacks.open(node);if(node.kind==="folder")void expand(node);},"tree-node-name");emojiText(open,node.title);open.dataset.treeOpen=key(node);if(scope?.writable)open.dataset.dragHandle="";open.dataset[node.kind==="document"?"documentId":"folderId"]=String(node.id);if(same(selected,node))open.setAttribute("aria-current","page");open.tabIndex=same(focused??selected,node)?0:-1;open.addEventListener("focus",()=>{focused=node;for(const btn of list.querySelectorAll<HTMLButtonElement>("[data-tree-open]"))btn.tabIndex=btn===open?0:-1;});row.append(open);if(scope?.writable)row.addEventListener("dragstart",event=>event.preventDefault());
  if(scope?.writable){row.append(button("+",`Создать вложенный документ: ${node.title}`,()=>callbacks.create("document",node),"tree-add"));}
  if(scope?.writable||node.kind==="document"){const more=withIcon(button("",`Действия: ${node.title}`,()=>menuFor(node,more),"tree-more"), "more");more.setAttribute("aria-expanded","false");row.append(more);}
  li.append(row);if(expandedState(node)&&node.hasChildren){const children=el("ul","document-tree-children");children.setAttribute("role","group");renderBranch(children,node,level+1);li.append(children);}return li;
 }
 function renderBranch(target:HTMLElement,ref:TreeRef,level:number){const branch=branches.get(key(ref));if(!branch)return;target.replaceChildren(...branch.nodes.map(node=>rowNode(node,level)));if(branch.loading)target.append(el("li","tree-note","Загрузка…"));if(branch.next){const row=el("li");row.append(button("Показать ещё","Показать ещё документы",()=>void load(ref,true),"tree-load-more"));target.append(row);}}
 function render(){if(!scope||dragging)return;const active=document.activeElement instanceof HTMLElement?document.activeElement.dataset.treeOpen:undefined;renderBranch(list,root,1);const branch=branches.get(key(root));empty.hidden=Boolean(!branch||branch.loading||branch.nodes.length);if(!list.querySelector('[data-tree-open][tabindex="0"]'))list.querySelector<HTMLButtonElement>("[data-tree-open]")?.setAttribute("tabindex","0");if(active){const next=Array.from(list.querySelectorAll<HTMLButtonElement>("[data-tree-open]")).find(button=>button.dataset.treeOpen===active);next?.focus({preventScroll:true});}}
 function focus(ref:TreeRef){focused=ref;const control=Array.from(list.querySelectorAll<HTMLButtonElement>("[data-tree-open]")).find(btn=>btn.dataset.treeOpen===key(ref));control?.focus({preventScroll:true});}
 list.addEventListener("keydown",event=>{const source=event.target instanceof HTMLElement?event.target.closest<HTMLButtonElement>("[data-tree-open]"):undefined;if(!source)return;const node=nodes.get(source.dataset.treeOpen??"");if(!node)return;if(event.altKey&&(event.key==="ArrowUp"||event.key==="ArrowDown")&&ranked&&!rankKeyboardBusy&&!dragging){const branch=branches.get(key(parent(node))),row=source.closest<HTMLElement>(".document-tree-row"),index=branch?.nodes.findIndex(n=>same(n,node))??-1,side=event.key==="ArrowUp"?"before":"after",anchor=branch?.nodes[index+(side==="before"?-1:1)];if(row&&anchor&&branch?.rankToken){const value={node,ticket:generation,row,rankToken:branch.rankToken};const c=rankedCommand(value,anchor,side);if(c){event.preventDefault();rankKeyboardBusy=true;void reorder(value,c).finally(()=>{rankKeyboardBusy=false;if(value.ticket===generation){render();focus(node);}});return;}}}const all=Array.from(list.querySelectorAll<HTMLButtonElement>("[data-tree-open]")),index=all.indexOf(source);switch(event.key){case "ArrowDown":all[index+1]?.focus();break;case "ArrowUp":all[index-1]?.focus();break;case "Home":all[0]?.focus();break;case "End":all.at(-1)?.focus();break;case "ArrowRight":if(node.hasChildren&&!expandedState(node))void expand(node);else if(branches.get(key(node))?.nodes[0])focus(branches.get(key(node))!.nodes[0]);break;case "ArrowLeft":if(expandedState(node))collapse(node);else if(node.parentKind!=="root")focus(parent(node));break;default:return;}event.preventDefault();});
 const rootDrop=document.querySelector<HTMLElement>("#library-tree-root-drop")!;
 // The server exposes parent changes, not arbitrary sibling positions. Only
 // genuine folder/document/root containers are valid targets.
 function validTarget(value:TreeDrag,destination:TreeRef){
  if(value.ticket!==generation||!scope?.writable||body.hidden||same(value.node,destination)||same(parent(value.node),destination))return false;
  const seen=new Set<string>();let current:TreeRef=destination;
  while(current.kind!=="root"){
   if(same(current,value.node)||seen.has(key(current)))return false;seen.add(key(current));
   const known=nodes.get(key(current));if(!known)return false;current=parent(known);
  }
  return true;
 }
 function rowRef(row:Element):TreeNode|undefined{
  const owner=row.closest<HTMLElement>("li[data-tree-kind][data-tree-id]");
  return owner?nodes.get(owner.dataset.treeKind+":"+owner.dataset.treeId):undefined;
 }
 // During transfer the regular render is fenced. Expand only this unrelated
 // destination subtree, leaving the dragged row and all other row nodes intact.
 async function hoverExpand(value:TreeDrag,node:TreeNode,row:HTMLElement){
  if(dragging!==value||value.committing||!validTarget(value,node)||expandedState(node)||!node.hasChildren)return;
  const item=row.parentElement;if(!item)return;
  expanded.add(key(node));save();item.setAttribute("aria-expanded","true");
  const disclosure=row.querySelector<HTMLButtonElement>(".tree-disclosure");
  if(disclosure){withIcon(disclosure,"chevron-down");disclosure.title="Свернуть "+label(node);disclosure.setAttribute("aria-label",disclosure.title);}
  const children=el("ul","document-tree-children");children.setAttribute("role","group");item.append(children);
  const level=Number(item.getAttribute("aria-level")??1)+1;
  hoverMounts.set(key(node),{value,children,level});
  if(!branches.has(key(node))){
   children.append(el("li","tree-note","Загрузка…"));await load(node);
  }
  if(dragging===value&&!value.committing&&value.ticket===generation&&children.isConnected)renderBranch(children,node,level);
 }
 function pendingTree(value:TreeDrag,container:TreeRef,anchor?:HTMLElement,edge?:"before"|"after"){
  if(value.ticket!==generation||!scope?.writable||!value.row.isConnected||!list.contains(value.row))return;
  const item=value.row.parentElement;if(!item)return;
  let target:HTMLElement|undefined,temporary:HTMLElement|undefined,owner:HTMLElement|undefined,before:ChildNode|null=null;
  if(anchor){if(!list.contains(anchor)||!anchor.parentElement?.parentElement)return;const li=anchor.parentElement;target=li.parentElement??undefined;before=edge==="after"?li.nextSibling:li;}
  else if(container.kind==="root")target=list;
  else{if(!validTarget(value,container))return;owner=Array.from(list.querySelectorAll<HTMLElement>("li[data-tree-kind][data-tree-id]")).find(n=>n.dataset.treeKind===container.kind&&n.dataset.treeId===String(container.id));if(!owner||item.contains(owner))return;
   target=owner.querySelector<HTMLElement>(":scope > .document-tree-children")??undefined;
   if(!target){temporary=el("ul","document-tree-children");temporary.setAttribute("role","group");owner.append(temporary);target=temporary;}}
  if(!target)return;if(!anchor)before=Array.from(target.children).find(child=>!child.matches("li[data-tree-kind][data-tree-id]"))??null;
  const parentItem=target.parentElement?.closest<HTMLElement>("li[data-tree-kind][data-tree-id]");
  const nextLevel=target===list?1:Number(parentItem?.getAttribute("aria-level")??0)+1,delta=nextLevel-Number(item.getAttribute("aria-level")??1);
  const marked=[item,...item.querySelectorAll<HTMLElement>("li[data-tree-kind][data-tree-id]")];
  const levels=marked.map(li=>({li,level:li.getAttribute("aria-level"),row:li.querySelector<HTMLElement>(":scope > .document-tree-row"),depth:li.querySelector<HTMLElement>(":scope > .document-tree-row")?.style.getPropertyValue("--tree-depth")}));
  const priorExpanded=owner?.getAttribute("aria-expanded");
  const placed=placePendingDragNode(item,target,before,()=>{
    owner?.setAttribute("aria-expanded","true");for(const v of levels){const level=Math.max(1,Number(v.level??1)+delta);v.li.setAttribute("aria-level",String(level));v.row?.style.setProperty("--tree-depth",String(Math.min(level-1,12)));}
    return ()=>{if(owner){if(priorExpanded===null)owner.removeAttribute("aria-expanded");else if(priorExpanded!==undefined)owner.setAttribute("aria-expanded",priorExpanded);}for(const v of levels){if(v.level===null)v.li.removeAttribute("aria-level");else v.li.setAttribute("aria-level",v.level);if(v.depth!==undefined)v.row?.style.setProperty("--tree-depth",v.depth);}if(temporary&&!temporary.hasChildNodes())temporary.remove();};
  });
  if(!placed&&temporary&&!temporary.hasChildNodes())temporary.remove();return placed;
 }
 const live=el("div");live.dataset.universalDragLive="";live.setAttribute("role","status");live.setAttribute("aria-live","polite");body.append(live);
 const drag=setupUniversalDrag<TreeDrag,Target>({
  source(element){
   if(!scope?.writable||body.hidden||moveDialog.open||renameDialog.open||rankKeyboardBusy)return;
   const row=element.closest<HTMLElement>(".document-tree-row");if(!row||!list.contains(row))return;
   const node=rowRef(row);if(!node)return;
   return {element:row,value:{node:{...node},ticket:generation,row,rankToken:branches.get(key(parent(node)))?.rankToken},label:node.title};
  },
  target(value,p,hit){
   if(!hit)return;
   const make=(ref:TreeRef,element:HTMLElement,expand?:()=>void|Promise<void>):DragTarget<Target>|undefined=>{
    if(!validTarget(value,ref))return;
    return {value:{container:{kind:ref.kind,id:ref.id}},key:key(ref),rect:element.getBoundingClientRect(),kind:"container",expand,visual:()=>pendingTree(value,ref)};
   };
   if(!rootDrop.hidden&&rootDrop.contains(hit))return make(root,rootDrop);
   const row=hit.closest<HTMLElement>(".document-tree-row");if(!row||!list.contains(row))return;
   const node=rowRef(row);if(!node)return;
   const r=row.getBoundingClientRect(),edge=p.y-r.top<r.height*.25?"before":r.bottom-p.y<r.height*.25?"after":undefined;
   if(edge&&ranked){const rect={left:r.left,top:(edge==="before"?r.top:r.bottom)-1,width:r.width,height:2};if(same(parent(node),parent(value.node))){const command=rankedCommand(value,node,edge);if(!command)return;return {value:{rank:command},key:"rank:"+key(node)+":"+edge,kind:"line",rect,visual:()=>pendingTree(value,parent(node),row,edge)};}const cross=crossRankCommand(value,node,edge);if(cross)return {value:{crossRank:cross},key:"cross-rank:"+key(node)+":"+edge,kind:"line",rect,visual:()=>pendingTree(value,parent(node),row,edge)};}
   return make(node,row,node.hasChildren&&!expandedState(node)?()=>hoverExpand(value,node,row):undefined);
  },
  onStart(value){closeMenu();dragging=value;value.row.parentElement?.setAttribute("data-tree-drag-subtree","");},
  onPending(value){value.committing=true;hoverMounts.clear();value.row.parentElement?.removeAttribute("data-tree-drag-subtree");},
  onSettled(value){
   value.row.parentElement?.removeAttribute("data-tree-drag-subtree");
   if(dragging!==value)return;dragging=undefined;hoverMounts.clear();if(value.ticket!==generation)return;
   const keepFocus=document.activeElement===document.body||value.row.contains(document.activeElement),scroll=list.scrollTop,bodyScroll=body.scrollTop;render();list.scrollTop=scroll;body.scrollTop=bodyScroll;if(keepFocus)focus(value.node);
  },
  async commit(value,destination){if("rank" in destination)return reorder(value,destination.rank);if("crossRank" in destination)return crossReorder(value,destination.crossRank);if(!validTarget(value,destination.container))return false;return move(value.node,destination.container);},
  scrollContainers(_p,hit){
   if(!hit||!body.contains(hit))return [];
   const scrollers:HTMLElement[]=[];
   for(let candidate:HTMLElement|null=hit instanceof HTMLElement?hit:hit.parentElement;candidate&&candidate!==document.body;candidate=candidate.parentElement){
    const style=getComputedStyle(candidate);
    if((/auto|scroll/.test(style.overflowY)&&candidate.scrollHeight>candidate.clientHeight)||(/auto|scroll/.test(style.overflowX)&&candidate.scrollWidth>candidate.clientWidth))scrollers.push(candidate);
   }
   const page=document.scrollingElement;if(page instanceof HTMLElement&&page.scrollHeight>page.clientHeight&&!scrollers.includes(page)&&getComputedStyle(page).overflowY!=="hidden")scrollers.push(page);
   return scrollers;
  },
  announce(phase,title){const descriptions={grabbed:"Перенос:",target:"Доступный раздел для:",cancelled:"Перенос отменён:",moved:"Раздел перемещён:",failed:"Не удалось переместить:"};live.textContent=descriptions[phase]+" "+title;}
 });
 async function reveal(ref:TreeRef){
  if(!scope)return;const ticket=generation;let known=nodes.get(key(ref)),path:TreeNode[]=[];
  if(known){let current:TreeNode|undefined=known;const seen=new Set<string>();while(current&&!seen.has(key(current))){path.unshift(current);seen.add(key(current));if(current.parentKind==="root")break;current=nodes.get(key(parent(current)));}if(path[0]?.parentKind!=="root")path=[];}
  try{if(!path.length)path=await api<TreeNode[]>(url()+"/path"+query(ref));if(ticket!==generation)return;
   for(const node of path){nodes.set(key(node),node);const p=parent(node);if(p.kind!=="root")expanded.add(key(p));if(!branches.has(key(p)))await load(p);if(ticket!==generation)return;const branch=wantedBranch(p);if(!branch.nodes.some(item=>same(item,node))){branch.nodes.push(node);branch.rankToken=undefined;}else branch.nodes=branch.nodes.map(item=>same(item,node)?node:item);}
   save();render();
  }catch(error){if(ticket===generation)info(msg(error));}
 }
 async function move(node:TreeNode,destination:TreeRef){if(!scope?.writable)return false;const ticket=generation;if(same(parent(node),destination))return true;try{const result=await api<TreeNode>(url()+"/move",{node:{kind:node.kind,id:node.id},parent:{kind:destination.kind,id:destination.id},expectedParent:parent(node)},"PUT");if(ticket!==generation)return false;
   const from=wantedBranch(parent(node));from.nodes=from.nodes.filter(item=>!same(item,node));nodes.delete(key(node));if(destination.kind!=="root"){const dest=nodes.get(key(destination));if(dest){dest.hasChildren=true;}expanded.add(key(destination));}save();await load(parent(node),false,true);await load(destination,false,true);if(ticket!==generation)return false;nodes.set(key(result),result);callbacks.moved(result);await reveal(result);info("Перемещено.");return true;
  }catch(error){if(ticket===generation){info(msg(error));const code=error instanceof Error?error.message:"";if(code==="tree-conflict"||accessFailure(error)){await refresh();}else if(dragging?.committing&&!["tree-cycle","library-access","library-read-only"].includes(code)){await Promise.all([load(parent(node),false,true),load(destination,false,true)]);if(ticket===generation){const current=nodes.get(key(node));if(current&&same(parent(current),destination)&&branches.get(key(destination))?.nodes.some(n=>same(n,current))){callbacks.moved(current);info("Положение обновлено.");return true;}}}}return false;}}
 async function openMove(node:TreeNode){moveSource=node;moveSourceRankToken=branches.get(key(parent(node)))?.rankToken;moveTrail=[root];moveNext=null;moveFeedback.textContent="";emojiText(moveHeading,`Переместить: ${node.title}`);moveDialog.showModal();await moveBrowse();}
 async function moveBrowse(append=false){if(!scope||!moveSource)return;const ticket=++moveTicket,destination=moveTrail.at(-1)!;moveBusy=true;moveHere.disabled=true;movePlacementLabel.hidden=true;movePlacement.replaceChildren();moveTargetRankToken=undefined;moveUp.disabled=moveTrail.length<=1;moveFeedback.textContent="Загрузка…";
  emojiText(moveCrumb,moveTrail.map(ref=>ref.kind==="root"?"Корень":nodes.get(key(ref))?.title??"Раздел").join(" / "));if(!append)moveList.replaceChildren();else moveList.querySelector("[data-more]")?.remove();
  try{const response=await api<Page>(url()+query(destination,append?moveNext:null));if(ticket!==moveTicket||!moveDialog.open)return;moveNext=response.next;for(const node of response.nodes){nodes.set(key(node),node);if(same(node,moveSource))continue;const row=el("li");const destinationButton=button("",`Открыть ${node.title}`,()=>{moveTrail.push(node);void moveBrowse();},"button-quiet");emojiText(destinationButton,(node.kind==="folder"?"📁 ":"▤ ")+node.title);row.append(destinationButton);moveList.append(row);}if(moveNext){const more=button("Показать ещё","Показать ещё",()=>void moveBrowse(true));const row=el("li");row.dataset.more="true";row.append(more);moveList.append(row);}if(!moveNext&&ranked?.crossMove&&moveSourceRankToken&&destination.kind!=="root"&&!same(destination,parent(moveSource))){await load(destination,false,true);if(ticket!==moveTicket||!moveDialog.open||!moveSource)return;const branch=branches.get(key(destination)),row=Array.from(list.querySelectorAll<HTMLElement>("[data-tree-open]")).find(b=>b.dataset.treeOpen===key(moveSource!))?.closest<HTMLElement>(".document-tree-row");if(branch?.rankToken&&row){const value={node:moveSource,ticket:generation,row,rankToken:moveSourceRankToken};movePlacement.append(new Option("В раздел (в конец)",""));for(const anchor of branch.nodes)for(const side of ["before","after"] as const){if(crossRankCommand(value,anchor,side))movePlacement.append(new Option((side==="before"?"Перед: ":"После: ")+anchor.title,key(anchor)+":"+side));}if(movePlacement.options.length>1){movePlacementLabel.hidden=false;moveTargetRankToken=branch.rankToken;}}}moveFeedback.textContent="";}
  catch(error){if(ticket===moveTicket)moveFeedback.textContent=msg(error);}finally{if(ticket===moveTicket){moveBusy=false;moveHere.disabled=same(destination,moveSource)||same(destination,parent(moveSource));}}
 }
 async function moveBack(){if(moveTrail.length>1){moveTrail.pop();await moveBrowse();}}
 async function submitMove(){if(moveBusy||!moveSource)return;moveBusy=true;moveHere.disabled=true;const source=moveSource,destination=moveTrail.at(-1)!;let success=false;if(!movePlacementLabel.hidden&&movePlacement.value){const parts=movePlacement.value.split(":"),anchor=nodes.get(parts[0]+":"+parts[1]),side=parts[2]==="before"?"before":"after",row=Array.from(list.querySelectorAll<HTMLElement>("[data-tree-open]")).find(b=>b.dataset.treeOpen===key(source))?.closest<HTMLElement>(".document-tree-row");const value=row&&{node:source,ticket:generation,row,rankToken:moveSourceRankToken},command=value&&anchor&&crossRankCommand(value,anchor,side);if(command&&value&&command.targetOrderToken===moveTargetRankToken){success=await crossReorder(value,command);if(success){render();focus(source);}}else info(msg(Error("tree-conflict")));}else success=await move(source,destination);if(success){moveDialog.close();}else{moveFeedback.textContent=feedback.textContent;moveHere.disabled=false;}moveBusy=false;}
 moveDialog.addEventListener("close",()=>{moveTicket++;moveSource=undefined;moveBusy=false;});
 renameForm.addEventListener("submit",async e=>{e.preventDefault();const node=renameNode,ticket=generation;if(!node||!scope)return;renameSave.disabled=true;try{const result=await api<TreeNode>(`/api/spaces/${scope.space}/folders/${node.id}/name`,{name:renameInput.value.trim()},"PUT");if(ticket!==generation)return;nodes.set(key(result),result);const branch=wantedBranch(parent(result));branch.nodes=branch.nodes.map(item=>same(item,result)?result:item);renameDialog.close();await load(parent(result),false,true);}catch(error){if(ticket===generation)renameError.textContent=msg(error);}finally{renameSave.disabled=false;}});
 async function refresh(){if(!scope)return;const old=selected,ticket=generation;branches.clear();nodes.clear();await load(root,false,true);if(ticket===generation&&old)await reveal(old);}
 async function refreshMounted(signal:AbortSignal){
  if(!scope||signal.aborted||dragging||moveDialog.open||renameDialog.open||!menu.hidden)return;
  const ticket=generation;await load(root,false,true,signal);if(signal.aborted||ticket!==generation)return;
  // Refresh only the currently expanded, already mounted path (bounded) rather
  // than clearing all nodes and refetching an arbitrarily large document tree.
  const path:TreeRef[]=[];let node=selected&&nodes.get(key(selected));while(node&&node.parentKind!=="root"&&path.length<12){const ref=parent(node);if(path.some(p=>same(p,ref)))break;path.unshift(ref);node=nodes.get(key(ref));}
  for(const ref of path){if(signal.aborted||ticket!==generation)return;if(expanded.has(key(ref))&&branches.has(key(ref)))await load(ref,false,true,signal);}
 }
 return {setRankTransport(value?:TreeRankTransport){if(scope)throw Error("Set rank transport before tree scope");ranked=value;if(ranked?.crossMove)moveDialog.insertBefore(movePlacementLabel,moveFeedback);else movePlacementLabel.remove();},setScope(value?:Scope){generation++;closeDialogs();scope=value;branches.clear();nodes.clear();selected=focused=undefined;list.replaceChildren();info("");rootDrop.hidden=!scope?.writable;if(scope){restore();void load(root);}},select(value?:TreeRef){selected=value;if(value)void reveal(value);else render();},refresh,refreshMounted,async created(value:TreeRef,parentRef:TreeRef){const ticket=generation;if(parentRef.kind!=="root"){expanded.add(key(parentRef));const node=nodes.get(key(parentRef));if(node)node.hasChildren=true;}save();await load(parentRef,false,true);if(ticket===generation)await reveal(value);},updateTitle(id:number,title:string,published:boolean){const node=nodes.get(key({kind:"document",id}));if(node&&(node.title!==title||node.published!==published)){node.title=title;node.published=published;render();}},reveal,};
}
