import { Node as TiptapNode } from "@tiptap/core";
import { Plugin, PluginKey } from "@tiptap/pm/state";
import type {Node as PMNode} from "@tiptap/pm/model";
import type {EditorView} from "@tiptap/pm/view";
import { nativeAccountID,nativeSessionHeaders } from "./native-session.js";

export type TaskMentionRef={id:number;spaceId:number;number:string;title:string};
export type TaskMentionAttrs={taskId:number;spaceId:number;keySnapshot:string;serverScope:string};
const keyPattern=/^[A-Z][A-Z0-9]{0,15}-[1-9]\d*$/;
export const mentionScopePattern=/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
export function taskMentionAttrs(value:Record<string,unknown>):TaskMentionAttrs|undefined{
 if(!Number.isSafeInteger(value.taskId)||Number(value.taskId)<1||!Number.isSafeInteger(value.spaceId)||Number(value.spaceId)<1||typeof value.keySnapshot!=="string"||!keyPattern.test(value.keySnapshot)||typeof value.serverScope!=="string"||!mentionScopePattern.test(value.serverScope))return;
 return value as TaskMentionAttrs;
}
const unavailable="Задача недоступна";
type Result={scope:string;tasks:TaskMentionRef[]};
export function richTaskDirectory(space:()=>string|undefined){
 let key="", scope:string|undefined,destroyed=false,ticket=0,timer=0;
 let controller=new AbortController();const cache=new Map<number,TaskMentionRef>(),pending=new Set<number>(),listeners=new Map<number,Set<(target?:TaskMentionRef)=>void>>();
 function current(){const id=space();return id?`${nativeAccountID()}:${id}`:"";}
 function resetIfNeeded(){const next=current();if(next===key)return;key=next;scope=undefined;ticket++;controller.abort();controller=new AbortController();cache.clear();pending.clear();listeners.forEach(set=>set.forEach(fn=>fn()));}
 async function request(query:string){resetIfNeeded();const id=space(),sid=ticket;
  if(!id||destroyed||!/^\d+$/.test(id))return;
  try{const response=await fetch(`/api/spaces/${id}/rich-task-targets?${query}`,{headers:nativeSessionHeaders(),cache:"no-store",redirect:"error",signal:controller.signal});if(!response.ok)return;
   const data=await response.json() as Result;if(destroyed||sid!==ticket||current()!==key||!mentionScopePattern.test(data.scope))return;
   if(scope&&scope!==data.scope)cache.clear();scope=data.scope;return data.tasks;
  }catch{return;}
 }
 async function batch(){timer=0;resetIfNeeded();const ids=[...pending].slice(0,100);ids.forEach(id=>pending.delete(id));if(!ids.length)return;
  const seq=ticket;const data=await request("ids="+ids.join(","));if(destroyed||seq!==ticket)return;
  for(const id of ids){const task=data?.find(t=>t.id===id);if(task)cache.set(id,task);else cache.delete(id);listeners.get(id)?.forEach(fn=>fn(task));}
  if(pending.size)queue();
 }
 function queue(){if(!timer&&!destroyed)timer=window.setTimeout(()=>void batch(),30);}
 const refresh=()=>{if(!document.hidden){for(const id of listeners.keys())pending.add(id);queue();}};
 const poll=window.setInterval(refresh,30_000);window.addEventListener("focus",refresh);document.addEventListener("visibilitychange",refresh);
 return {get scope(){resetIfNeeded();return scope;},async ensureScope(){await request("ids=");return scope;},async search(q:string){return await request("q="+encodeURIComponent(q))??[];},remember(task:TaskMentionRef){cache.set(task.id,task);},observe(attrs:TaskMentionAttrs,listener:(task?:TaskMentionRef)=>void){resetIfNeeded();const fn=(task?:TaskMentionRef)=>listener(scope===attrs.serverScope&&task?.spaceId===attrs.spaceId?task:undefined);const set=listeners.get(attrs.taskId)??new Set();set.add(fn);listeners.set(attrs.taskId,set);fn(cache.get(attrs.taskId));if(!cache.has(attrs.taskId)){pending.add(attrs.taskId);queue();}return()=>{set.delete(fn);if(!set.size){listeners.delete(attrs.taskId);pending.delete(attrs.taskId);}};},destroy(){destroyed=true;controller.abort();window.clearTimeout(timer);window.clearInterval(poll);window.removeEventListener("focus",refresh);document.removeEventListener("visibilitychange",refresh);cache.clear();pending.clear();listeners.clear();}};
}
export type TaskDirectory=ReturnType<typeof richTaskDirectory>;
export function taskLiteral(node:PMNode){const attrs=node.type.name==="taskMention"&&taskMentionAttrs(node.attrs);return attrs?"#"+attrs.keySnapshot:undefined;}
function taskAtom(view:EditorView,directory:TaskDirectory,target:TaskMentionRef){const scope=directory.scope;if(!scope)return;const attrs=taskMentionAttrs({taskId:target.id,spaceId:target.spaceId,keySnapshot:target.number,serverScope:scope});if(!attrs)return;directory.remember(target);return view.state.schema.nodes.taskMention.create(attrs);}
export async function resolveTaskLiteral(view:EditorView,directory:TaskDirectory,literal:string){const key=literal.slice(1).toUpperCase();if(!literal.startsWith("#")||!keyPattern.test(key))return;const targets=await directory.search(key);const target=targets.find(t=>t.number===key);return target&&taskAtom(view,directory,target);}

type Query={from:number;to:number;query:string};
function queryAt(view:EditorView):Query|undefined{
 const {selection,schema}=view.state,{$from}=selection;if(!view.editable||!selection.empty||!$from.parent.isTextblock||$from.parent.type.spec.code||view.composing|| (view.state.storedMarks??$from.marks()).some(mark=>mark.type===schema.marks.code))return;
 const before=$from.parent.textBetween(0,$from.parentOffset,"\n","\uFFFC");const token=/(?:^|[\s(\[{])(#(?:[^#@\n\uFFFC]{0,100}))$/u.exec(before)?.[1];
 if(!token||token.endsWith(" "))return;return {from:selection.from-token.length,to:selection.from,query:token.slice(1)};
}
function taskPicker(directory:TaskDirectory){
 let popup:HTMLDivElement, ticket=0,timer=0,selected=0,results:TaskMentionRef[]=[],current:Query|undefined;
 const same=(a?:Query,b?:Query)=>a?.from===b?.from&&a?.to===b?.to&&a?.query===b?.query;
 function close(){ticket++;window.clearTimeout(timer);if(popup){popup.hidden=true;popup.replaceChildren();}results=[];current=undefined;}
 function highlight(index:number){selected=index;[...popup.children].forEach((row,i)=>row.setAttribute("aria-selected",String(i===index)));popup.children[index]?.scrollIntoView({block:"nearest"});}
 function accept(view:EditorView,index:number){const target=results[index],range=current;const node=target&&taskAtom(view,directory,target);if(!node||!range||!same(queryAt(view),range)){close();return;}close();view.dispatch(view.state.tr.replaceWith(range.from,range.to,[node,view.state.schema.text(" ")]).scrollIntoView());view.focus();}
 function render(view:EditorView,data:TaskMentionRef[]){const layer=view.dom.closest("dialog[open]")??document.body;if(popup.parentElement!==layer)layer.append(popup);results=data;popup.replaceChildren(...data.map((task,i)=>{const row=document.createElement("button");row.type="button";row.tabIndex=-1;row.setAttribute("role","option");const label=document.createElement("span"),title=document.createElement("strong"),key=document.createElement("small");title.textContent=task.title;key.textContent="#"+task.number;label.append(title,key);row.append(label);row.addEventListener("pointerdown",e=>e.preventDefault());row.addEventListener("click",()=>accept(view,i));return row;}));if(!data.length)return;popup.hidden=false;const pos=view.coordsAtPos(current!.from);popup.style.left=`${Math.max(4,Math.min(pos.left,innerWidth-popup.offsetWidth-8))}px`;popup.style.top=`${Math.max(4,pos.bottom+popup.offsetHeight<innerHeight?pos.bottom+5:pos.top-popup.offsetHeight-5)}px`;highlight(0);}
 function update(view:EditorView){const range=queryAt(view);if(!range){close();return;}if(same(range,current))return;close();current=range;const seq=ticket;timer=window.setTimeout(()=>void directory.search(range.query).then(data=>{if(seq===ticket&&same(queryAt(view),range)&&view.hasFocus())render(view,data);}).catch(()=>{if(seq===ticket)close();}),150);}
 return new Plugin({key:new PluginKey("pharaRichTaskPicker"),props:{handleKeyDown(view,event){if(popup.hidden||!results.length)return false;if(event.key==="Escape"){close();return true;}if(event.key==="ArrowDown"||event.key==="ArrowUp"){highlight((selected+(event.key==="ArrowDown"?1:results.length-1))%results.length);return true;}if(event.key==="Enter"||event.key==="Tab"){accept(view,selected);return true;}return false;}},view(view){popup=document.createElement("div");popup.className="person-mention-picker document-person-picker task-mention-picker";popup.setAttribute("role","listbox");popup.hidden=true;document.body.append(popup);const blur=()=>close();view.dom.addEventListener("blur",blur);return {update,destroy(){close();popup.remove();view.dom.removeEventListener("blur",blur);}};}});
}
export function taskMentionExtension(directory:TaskDirectory){return TiptapNode.create({name:"taskMention",group:"inline",inline:true,atom:true,selectable:true,marks:"",addAttributes(){return {taskId:{default:null},spaceId:{default:null},keySnapshot:{default:null},serverScope:{default:null}};},parseHTML(){return [{tag:"span[data-phara-task]",getAttrs(el){const attrs=taskMentionAttrs({taskId:Number(el.getAttribute("data-phara-task")),spaceId:Number(el.getAttribute("data-phara-space")),keySnapshot:el.getAttribute("data-phara-key"),serverScope:el.getAttribute("data-phara-scope")});return attrs&&attrs.serverScope===directory.scope?attrs:false;}}];},renderHTML({node}){const attrs=taskMentionAttrs(node.attrs);return attrs?["span",{"data-phara-task":String(attrs.taskId),"data-phara-space":String(attrs.spaceId),"data-phara-key":attrs.keySnapshot,"data-phara-scope":attrs.serverScope,class:"rich-task-mention"},"#"+attrs.keySnapshot]:["span",{},unavailable];},renderText({node}){return taskLiteral(node)??unavailable;},addNodeView(){return ({node})=>{const dom=document.createElement("span");dom.className="rich-task-mention";dom.contentEditable="false";let unsubscribe=()=>{};function paint(target?:TaskMentionRef){if(!target){dom.textContent=unavailable;dom.removeAttribute("title");return;}const button=document.createElement("button");button.type="button";button.className="button-quiet rich-task-reference";button.textContent=target.title;button.title="#"+target.number;button.addEventListener("pointerdown",e=>e.preventDefault());button.addEventListener("click",()=>window.dispatchEvent(new CustomEvent("phara-open-rich-task",{detail:{spaceId:target.spaceId,taskId:target.id}})));dom.replaceChildren(button);}function bind(next:PMNode){unsubscribe();paint();const attrs=taskMentionAttrs(next.attrs);if(attrs)unsubscribe=directory.observe(attrs,paint);}bind(node);return {dom,update(next){if(next.type.name!=="taskMention")return false;bind(next);return true;},destroy(){unsubscribe();},ignoreMutation(){return true;},stopEvent(event){return event.target instanceof Element&&Boolean(event.target.closest("button"));}};};},addProseMirrorPlugins(){return [taskPicker(directory)];},onDestroy(){directory.destroy();}});}