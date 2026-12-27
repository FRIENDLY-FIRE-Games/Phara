import { pickEditorEmoji } from "./emoji-rich-text.js";
import { appendEmojiText,emojiText,type EmojiAPI } from "./emoji-picker.js";
import { Editor,type JSONContent } from "@tiptap/core";
import {richEditorExtensions,mountRichToolbar,type RichEditorActions} from "./rich-editor.js";
import {editorMediaExtensions,externalMediaURL,openExternalMedia,internalLinkPattern} from "./editor-media.js";
import { personMentionExtension,type PeopleDirectory,type PersonMentionAttrs } from "./document-person-mentions.js";
import { richTaskDirectory, taskMentionExtension,taskMentionAttrs,type TaskMentionRef } from "./task-mentions.js";
import { type PersonRef,personLabel } from "./person.js";
import {nativeAccountID,nativeSessionHeaders} from "./native-session.js";
import {referenceContextCurrent,referenceTargetMatches} from "./rich-reference-policy.js";

export type RichBody=JSONContent;
export function equalRichBody(a?:RichBody|null,b?:RichBody|null){const stable=(v:unknown):unknown=>Array.isArray(v)?v.map(stable):v&&typeof v==="object"?Object.fromEntries(Object.entries(v).filter(([k,x])=>!(["content","marks"].includes(k)&&Array.isArray(x)&&!x.length)&&!(k==="attrs"&&x&&typeof x==="object"&&!Object.keys(x).length)).sort(([a],[b])=>a.localeCompare(b)).map(([k,x])=>[k,stable(x)])):v;return JSON.stringify(stable(a??null))===JSON.stringify(stable(b??null));}
export type CompactAnchor={start:number;end:number;accountId:number;handleSnapshot:string};
export type CompactPeople=Record<string,PersonRef>;
const empty:JSONContent={type:"doc",content:[{type:"paragraph"}]};
export function compactProjection(body:JSONContent){
 let text="",blocks=0,meaningful=false; const anchors:CompactAnchor[]=[];
 function walk(node:JSONContent){
  switch(node.type){
   case "paragraph":case "heading":case "codeBlock":if(blocks++)text+="\n";if(node.type!=="paragraph"||Object.values(node.attrs??{}).some(v=>v!=null))meaningful=true;break;
   case "blockquote":case "bulletList":case "orderedList":case "listItem":case "taskList":case "taskItem":case "horizontalRule":case "table":case "tableRow":case "tableCell":case "tableHeader": meaningful=true;break;
   case "text":if(node.marks?.length)meaningful=true;text+=node.text??"";break;
   case "hardBreak":text+="\n";meaningful=true;break;
   case "userMention":{const a=node.attrs,start=[...text].length;if(!a)break;text+="@"+a.handleSnapshot;anchors.push({start,end:[...text].length,accountId:a.accountId,handleSnapshot:a.handleSnapshot});break;}
   case "taskMention":text+="#"+node.attrs?.keySnapshot;meaningful=true;break;
  }
  node.content?.forEach(walk);
 }
 walk(body);const leading=[...text].length-[...text.trimStart()].length;return {text:text.trim(),anchors:anchors.map(a=>({...a,start:a.start-leading,end:a.end-leading})),body:meaningful?body:null};
}
function fromPlain(text:string,anchors:CompactAnchor[],scope?:string):JSONContent{
 const chars=[...text],content:JSONContent[]=[];let paragraph:JSONContent[]=[];let offset=0;
 function addText(value:string){const parts=value.split("\n");parts.forEach((part,i)=>{if(i){content.push({type:"paragraph",content:paragraph});paragraph=[];}if(part)paragraph.push({type:"text",text:part});});}
 for(const a of anchors){if(!scope||a.start<offset||a.end>chars.length||chars.slice(a.start,a.end).join("")!=="@"+a.handleSnapshot)continue;addText(chars.slice(offset,a.start).join(""));paragraph.push({type:"userMention",attrs:{accountId:a.accountId,handleSnapshot:a.handleSnapshot,serverScope:scope}});offset=a.end;}
 addText(chars.slice(offset).join(""));content.push({type:"paragraph",content:paragraph});return {type:"doc",content};
}
function personDirectory(tasks:ReturnType<typeof richTaskDirectory>,lookup:(q:string)=>Promise<PersonRef[]>){
 const people=new Map<number,PersonRef>();const listeners=new Map<number,Set<(person?:PersonRef)=>void>>();
 function publish(id:number){listeners.get(id)?.forEach(fn=>fn(people.get(id)));}
 function remember(person:PersonRef){people.set(person.id,person);publish(person.id);}
 return {get scope(){return tasks.scope;},async search(q:string){if(!tasks.scope)await tasks.ensureScope();if(!tasks.scope)return [];return lookup(q);},remember,observe(attrs:PersonMentionAttrs,listener:(person?:PersonRef)=>void){const fn=(person?:PersonRef)=>listener(tasks.scope===attrs.serverScope?person:undefined);const set=listeners.get(attrs.accountId)??new Set();set.add(fn);listeners.set(attrs.accountId,set);fn(people.get(attrs.accountId));if(!tasks.scope)void tasks.ensureScope().then(()=>publish(attrs.accountId));return()=>{set.delete(fn);if(!set.size)listeners.delete(attrs.accountId);};},reset(refs?:CompactPeople){people.clear();Object.values(refs??{}).forEach(remember);listeners.forEach((_set,id)=>publish(id));},destroy(){people.clear();listeners.clear();}} satisfies PeopleDirectory&{reset(refs?:CompactPeople):void};
}

// Keep the original hidden textarea as a form adapter (value, disabled, reset),
// not a second editor. The rich editor provides the sole user-editable surface.
export function setupCompactEditor(input:HTMLTextAreaElement,space:()=>string|undefined,lookup:(q:string)=>Promise<PersonRef[]>,api:EmojiAPI){
 const accessibleLabel=input.closest("label")?.textContent?.trim()||(input.name==="description"?"Описание":"Комментарий");
 const host=document.createElement("div"),toolbar=document.createElement("div"),surface=document.createElement("div");host.className="compact-rich-editor";toolbar.className="compact-rich-toolbar";surface.className="compact-rich-content";host.append(toolbar,surface);input.insertAdjacentElement("afterend",host);input.hidden=true;input.required=false;
 const tasks=richTaskDirectory(space),people=personDirectory(tasks,lookup);let generation=0,dead=false,initial:{text:string;anchors:CompactAnchor[]}|undefined;
  const insert=(editor:Editor,trigger:string)=>{const {$from}=editor.state.selection;const previous=$from.parent.textBetween(0,$from.parentOffset,"\n","\uFFFC");editor.chain().focus().insertContent((previous&&!/[\s(\[{]$/.test(previous)?" ":"")+trigger).run();};
 const actions:RichEditorActions={mentionPerson:editor=>insert(editor,"@"),mentionTask:editor=>insert(editor,"#"),pickEmoji:(editor,anchor)=>pickEditorEmoji(editor,api,anchor)};
 const editor=new Editor({element:surface,extensions:richEditorExtensions({profile:"compact",actions,link:false,extra:[...editorMediaExtensions(),personMentionExtension(people,tasks),taskMentionExtension(tasks)]}),content:empty,editorProps:{attributes:{class:"compact-prosemirror",role:"textbox","aria-multiline":"true","aria-label":accessibleLabel}},onUpdate({transaction}){if(dead||!transaction.docChanged)return;initial=undefined;const p=compactProjection(editor.getJSON());input.value=p.text;input.dispatchEvent(new Event("input",{bubbles:true}));}});
 const richToolbar=mountRichToolbar(toolbar,()=>editor,{profile:"compact",actions});

 const syncBusy=()=>{editor.setEditable(!input.disabled&&!initial,false);host.classList.toggle("readonly",input.disabled);richToolbar.refresh();};
 const monitor=new MutationObserver(syncBusy);monitor.observe(input,{attributes:true,attributeFilter:["disabled"]});
 function set(text:string,anchors:CompactAnchor[]=[],refs?:CompactPeople,body?:RichBody|null){
  const serial=++generation;initial=undefined;people.reset(refs);input.value=text;
  if(body){editor.commands.setContent(body,{emitUpdate:false});syncBusy();return;}
  if(!anchors.length){editor.commands.setContent(fromPlain(text,[]),{emitUpdate:false});syncBusy();return;}
  initial={text,anchors};editor.commands.setContent(fromPlain(text,[]),{emitUpdate:false});syncBusy();
  void tasks.ensureScope().then(scope=>{if(dead||generation!==serial||!scope)return;editor.commands.setContent(fromPlain(text,anchors,scope),{emitUpdate:false});initial=undefined;syncBusy();});
 }
 const reset=()=>set("",[]);input.form?.addEventListener("reset",reset);
 const disposeWatch=new MutationObserver(()=>{if(!host.isConnected&&attached)destroy();else if(host.isConnected)attached=true;});let attached=host.isConnected;if(!attached)disposeWatch.observe(document.body,{childList:true,subtree:true});
 function destroy(){if(dead)return;dead=true;monitor.disconnect();disposeWatch.disconnect();input.form?.removeEventListener("reset",reset);richToolbar.destroy();editor.destroy();host.remove();}
 return {set,clear:reset,focus(){editor.commands.focus();},destroy,value(){if(initial)return {description:initial.text,descriptionMentions:initial.anchors,descriptionBody:undefined};const p=compactProjection(editor.getJSON());return {description:p.text,descriptionMentions:p.anchors,descriptionBody:p.body};}};
}

// Render compact JSON without a second live editor per comment. All nodes and
// marks are created explicitly; no untrusted innerHTML or external image URLs.
export function renderCompactBody(container:HTMLElement,body:RichBody,people:CompactPeople|undefined,space:()=>string|undefined){
 const account=nativeAccountID(),ids=new Map<number,{attrs:NonNullable<ReturnType<typeof taskMentionAttrs>>;el:HTMLElement}[]>();
 function render(node:JSONContent,literal=false):Node{
  if(node.type==="text"){
   const fragment=document.createDocumentFragment();if(literal||node.marks?.some(mark=>mark.type==="code"))fragment.append(document.createTextNode(node.text??""));else appendEmojiText(fragment,node.text??"");
   let result:Node=fragment;for(const m of [...(node.marks??[])].reverse()){
    const tag=({bold:"strong",italic:"em",strike:"s",underline:"u",code:"code",highlight:"mark",textStyle:"span",link:"a"} as Record<string,string>)[m.type];if(!tag)continue;const element=document.createElement(tag);if(m.type==="textStyle"&&/^#[a-f0-9]{6}$/i.test(m.attrs?.color??""))element.style.color=m.attrs!.color;
    if(m.type==="highlight"&&/^#[a-f0-9]{6}$/i.test(m.attrs?.color??""))element.style.backgroundColor=m.attrs!.color;
    if(element instanceof HTMLAnchorElement){const href=m.attrs?.href??"",external=externalMediaURL(href);if(internalLinkPattern.test(href)){element.href=href;}else if(external){element.href=external;element.rel="noopener noreferrer";element.target="_blank";element.title=external;element.dataset.externalLink="";if(["page","image","video"].includes(m.attrs?.preview)){element.dataset.mediaPreview=m.attrs!.preview;element.dataset.mediaHost=new URL(external).hostname;}element.addEventListener("click",event=>{event.preventDefault();openExternalMedia(external,event);});}}
    element.append(result);result=element;
   }return result;
  }
  if(node.type==="userMention"){
   const label=document.createElement("span"),person=people?.[String(node.attrs?.accountId)];label.className="person-mention-chip task-description-person";label.textContent=personLabel(person);label.title=person?"@"+person.handle:"Пользователь недоступен";return label;
  }
  if(node.type==="taskMention"){
   const span=document.createElement("span"),attrs=node.attrs&&taskMentionAttrs(node.attrs);span.className="rich-task-mention";span.textContent="Задача недоступна";
   if(attrs){const group=ids.get(attrs.taskId)??[];group.push({attrs,el:span});ids.set(attrs.taskId,group);}return span;
  }
  if(node.type==="hardBreak")return document.createElement("br");if(node.type==="horizontalRule")return document.createElement("hr");
  const tag=({doc:"div",paragraph:"p",heading:"h3",blockquote:"blockquote",bulletList:"ul",orderedList:"ol",listItem:"li",taskList:"ul",taskItem:"li",codeBlock:"pre",table:"table",tableRow:"tr",tableCell:"td",tableHeader:"th"} as Record<string,string>)[node.type??""]??"span";const el=document.createElement(tag);
  if(["left","right","center","justify"].includes(node.attrs?.textAlign))el.style.textAlign=node.attrs!.textAlign;
  if(node.type==="taskItem")el.append(document.createTextNode(node.attrs?.checked?"☑ ":"☐ "));
  el.append(...(node.content??[]).map(child=>render(child,literal||node.type==="codeBlock")));return el;
 }
 container.replaceChildren(render(body));container.classList.add("compact-rich-render");if(!ids.size)return;
 const id=space();if(!id||account===undefined)return;const current=()=>referenceContextCurrent(account,id,nativeAccountID(),space());
 void (async()=>{
  if(!current())return;const response=await fetch(`/api/spaces/${id}/rich-task-targets?ids=${[...ids.keys()].join(",")}`,{cache:"no-store",redirect:"error",headers:nativeSessionHeaders(undefined,account),signal:AbortSignal.timeout(10000)});if(!response.ok||!current())return;
  const data=await response.json() as {scope:string;tasks:{id:number;spaceId:number;number:string;title:string}[]};if(!current())return;for(const task of data.tasks)for(const {attrs,el:span} of ids.get(task.id)??[]){if(!referenceTargetMatches(attrs,data.scope,task.spaceId)||!span.isConnected)continue;const button=document.createElement("button");button.type="button";button.className="button-quiet rich-task-reference";emojiText(button,task.title);button.title="#"+task.number;button.addEventListener("click",()=>{if(current())window.dispatchEvent(new CustomEvent("phara-open-rich-task",{detail:{taskId:task.id,spaceId:task.spaceId}}));});span.replaceChildren(button);}
 })().catch(()=>{});
}
export function compactDisplayText(body:RichBody,people?:CompactPeople,tasks?:Record<string,TaskMentionRef>){
 let text="",blocks=0;function walk(node:JSONContent){if(["paragraph","heading","codeBlock"].includes(node.type??"")){if(blocks++)text+="\n";}if(node.type==="text")text+=node.text??"";if(node.type==="hardBreak")text+="\n";if(node.type==="userMention")text+=personLabel(people?.[String(node.attrs?.accountId)]);if(node.type==="taskMention")text+=tasks?.[String(node.attrs?.taskId)]?.title??"Задача недоступна";node.content?.forEach(walk);}walk(body);return text.trim();
}
