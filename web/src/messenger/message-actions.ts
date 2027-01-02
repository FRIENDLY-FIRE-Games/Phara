import { withIcon } from "../ui-icon.js";
import {renderEmoji} from "../emoji-picker.js";
import {messageAvatar} from "./message-chrome.js";
import {DISCUSSIONS_CAPABILITY,discussionIcon,discussionReplyCount} from "./discussions.js";
import {MessengerError} from "./api.js";
import {channelName,personName,type Channel,type Person,type Session} from "./model.js";
import {UUID,sequence,type Message} from "./message-model.js";
import {validAttachments,attachmentSummary,type MessageAttachment} from "./attachment-model.js";

export type QuoteRange={start:number;end:number};
export type MessageReferenceInput={kind:"reply"|"quote"|"forward";channelId:string;messageId:string;version:number;quote?:QuoteRange};
export type SourceReference={unavailable:true}|{kind:"reply"|"quote"|"forward";messageId:string;channelId:string;channelName:string;authorId:number;version:number;text:string};
export type MessageContext={messageId:string;reference?:SourceReference;threadCount:number;threadLastAt?:string;threadParticipantIds?:number[];threadFollowed?:boolean};
export type ActionMessage=Message & {threadRootId?:string};
type Pin={id:string;channelId:string;plainText:string;pinnedAt:string;attachments?:MessageAttachment[]};
type Mutation="pin"|"hide"|"delete";
export type VisiblePinCount={channel:Channel;accountId:number;serverScope:string;count:number};
export type PinPanelEntry={host:HTMLElement;current:()=>boolean;beforeJump:()=>boolean;focusFallback:()=>void};
export type PinDialogEntry={anchor:HTMLElement;current:()=>boolean;beforeJump:()=>boolean;unavailable:()=>void};
export type MessageActionOptions={
  request:<T>(route:string,method?:string,body?:unknown,signal?:AbortSignal)=>Promise<T>;
  channel:()=>Channel|undefined;channels:()=>readonly Channel[];session:()=>Session|undefined;
  people:()=>ReadonlyMap<number,Person>;
  quoteRange:(body:HTMLElement,range:Range,plainText:string)=>QuoteRange|undefined;
  onReference:(reference:MessageReferenceInput,targetChannelId:string,source:ActionMessage)=>void|Promise<void>;
  onForward:(reference:MessageReferenceInput,targetChannelIds:string[],source:ActionMessage)=>void|Promise<void>;
  onThread:(rootId:string)=>void;
  onJump:(channelId:string,messageId:string)=>void;
  onMutation:(ids:string[],action:Mutation)=>void;
  onContextInvalidated?:()=>void;onDiscussionChanged?:()=>void;
  onVisiblePinCount?:(receipt:VisiblePinCount|undefined)=>void;
  onReaction?:(message:ActionMessage,anchor:HTMLElement)=>void;
  canReact?:(message:ActionMessage)=>boolean;recentReactions?:()=>Promise<string[]>;onQuickReaction?:(message:ActionMessage,value:string)=>void;mountDetails?:(message:ActionMessage,host:HTMLDetailsElement)=>()=>void;
  onError:(e:unknown)=>boolean;note:(text:string)=>void;
};
const id=(value:unknown):value is string=>typeof value==="string"&&UUID.test(value);
const bounded=(value:unknown,max:number):value is string=>typeof value==="string"&&[...value].length<=max;
export function validQuote(range:QuoteRange|undefined,plainText:string):range is QuoteRange{
 return !!range&&sequence(range.start)&&sequence(range.end,1)&&range.start<range.end&&range.end<=[...plainText].length;
}
export function makeReference(message:ActionMessage,kind:MessageReferenceInput["kind"],quote?:QuoteRange):MessageReferenceInput|undefined{
 if(!id(message.id)||!id(message.channelId)||!sequence(message.version,1))return;
 if(kind==="quote"){if(!validQuote(quote,message.plainText))return;return{kind,channelId:message.channelId,messageId:message.id,version:message.version,quote:{...quote}};}
 if(quote!==undefined)return;
 return{kind,channelId:message.channelId,messageId:message.id,version:message.version};
}
export function normalizeContext(raw:unknown,requested:ReadonlySet<string>):MessageContext|undefined{
 if(!raw||typeof raw!=="object")return;
 const value=raw as Record<string,unknown>;
 if(!id(value.messageId)||!requested.has(value.messageId)||!sequence(value.threadCount))return;
 const context:MessageContext={messageId:value.messageId,threadCount:value.threadCount};if(typeof value.threadFollowed==='boolean')context.threadFollowed=value.threadFollowed;
 if(context.threadCount>0&&typeof value.threadLastAt==="string"&&Number.isFinite(Date.parse(value.threadLastAt)))context.threadLastAt=value.threadLastAt;
 if(context.threadCount>0&&Array.isArray(value.threadParticipantIds)&&value.threadParticipantIds.length<=Math.min(3,context.threadCount)&&value.threadParticipantIds.every(x=>sequence(x,1))&&new Set(value.threadParticipantIds).size===value.threadParticipantIds.length)context.threadParticipantIds=[...value.threadParticipantIds];
 if(value.reference!==undefined){
  if(!value.reference||typeof value.reference!=="object")return;
  const r=value.reference as Record<string,unknown>;
  // The unavailable marker is normalized, even if an older/malformed API
  // accidentally includes origin metadata. Never expose a hidden origin.
  if(r.unavailable===true)context.reference={unavailable:true};
  else if((r.kind==="reply"||r.kind==="quote"||r.kind==="forward")&&id(r.messageId)&&id(r.channelId)&&bounded(r.channelName,100)&&sequence(r.authorId,1)&&sequence(r.version,1)&&bounded(r.text,4001)){
    context.reference={kind:r.kind,messageId:r.messageId,channelId:r.channelId,channelName:r.channelName,authorId:r.authorId,version:r.version,text:r.text};
  }else context.reference={unavailable:true};
 }
 return context;
}
export function eligibleTargets(channels:readonly Channel[]):Channel[]{
 const seen=new Set<string>();return channels.filter(c=>c.member&&id(c.id)&&!seen.has(c.id)&&!!seen.add(c.id));
}
export function normalizePins(raw:unknown,channel:string):Pin[]{
 if(!Array.isArray(raw))return [];const seen=new Set<string>(),out:Pin[]=[];
 for(const p of raw.slice(0,100)){
  if(!p||typeof p!=="object")continue;const m=p.message;
  if(!m||!id(m.id)||m.channelId!==channel||seen.has(m.id)||!bounded(m.plainText,241)||!validAttachments(m.attachments)||typeof p.pinnedAt!=="string"||!Number.isFinite(Date.parse(p.pinnedAt)))continue;
  seen.add(m.id);out.push({id:m.id,channelId:channel,plainText:m.plainText,pinnedAt:p.pinnedAt,...(m.attachments?.length?{attachments:m.attachments}: {})});
 }
 return out;
}
/** Actual server bound is 100; a malformed list is unavailable, not empty. */
export function decodePinList(raw:unknown,channel:string):Pin[]|undefined{if(!Array.isArray(raw)||raw.length>100)return;const pins=normalizePins(raw,channel);return pins.length===raw.length?pins:undefined;}
const el=<K extends keyof HTMLElementTagNameMap>(tag:K,cls="",text=""):HTMLElementTagNameMap[K]=>{const e=document.createElement(tag);if(cls)e.className=cls;if(text)e.textContent=text;return e;};
const btn=(label:string,action:()=>void,cls="messenger-action-button")=>{const b=el("button",cls,label);b.type="button";b.addEventListener("click",action);return b;};
const blocked=(target:EventTarget|null)=>target instanceof Element&&!!target.closest("button,input,textarea,select,[contenteditable=true]");
const sourceUnavailable=(r:SourceReference):r is {unavailable:true}=>"unavailable" in r;
const copyKeys=(ids:readonly string[])=>[...new Set(ids.filter(id))].slice(0,100);
type RowSlot={row:HTMLElement,message:ActionMessage,body:HTMLElement,reference:HTMLElement,thread:HTMLElement,menu:HTMLElement;painted?:MessageContext|null;savedQuote?:QuoteRange};
export function setupMessageActions(options:MessageActionOptions){
 const pinsElement=el("section","messenger-pins-strip");pinsElement.setAttribute("aria-label","Закреплённые сообщения");pinsElement.hidden=true;
 let scope="",generation=0,fetchGeneration=0,connected=false,rev:number|undefined,visible:string[]=[],contexts=new Map<string,MessageContext|null>();
 let fetchAbort:AbortController|undefined,pinAbort:AbortController|undefined,mutationAbort=new AbortController(),timer=0,pins:Pin[]=[],pinsLoaded=false,pinsBusy=false;
 let menuCleanup:(()=>void)|undefined,activeSlot:RowSlot|undefined;let menu:HTMLElement|undefined,menuAnchor:HTMLElement|undefined,dialog:HTMLDialogElement|undefined,dialogAnchor:HTMLElement|undefined;
 let pinPanel:PinPanelEntry|undefined;
 const rows=new Set<RowSlot>();const mutating=new Set<string>(),following=new Set<string>();
 const channel=()=>options.channel()&&options.channel()!.member?options.channel():undefined;
 const key=()=>{const c=channel(),s=options.session();return c&&s&&id(c.id)&&id(s.serverScope)&&sequence(s.accountId,1)?s.serverScope+":"+s.accountId+":"+c.id:"";};
 const live=(g:number)=>g===generation&&scope!==""&&scope===key();
 function closeMenu(restore=false){const anchor=menuAnchor;menuCleanup?.();menuCleanup=undefined;menu?.remove();menu=undefined;menuAnchor=undefined;activeSlot=undefined;anchor?.setAttribute("aria-expanded","false");if(restore&&anchor?.isConnected)anchor.focus();}
 function closeDialog(restore=false){const anchor=dialogAnchor,d=dialog;dialog=undefined;dialogAnchor=undefined;if(d){if(d.open)d.close();d.remove();}if(restore&&anchor?.isConnected)anchor.focus();}
 function clearFetch(){fetchGeneration++;window.clearTimeout(timer);timer=0;fetchAbort?.abort();fetchAbort=undefined;pinAbort?.abort();pinAbort=undefined;pinsBusy=false;contexts.clear();pins=[];pinsLoaded=false;paintRows();paintPins();}
 function clear(){closePinPanel();generation++;scope="";connected=false;visible=[];rev=undefined;closeMenu();closeDialog();clearFetch();mutationAbort.abort();mutationAbort=new AbortController();mutating.clear();following.clear();rows.clear();options.onContextInvalidated?.();}
 function ensure(){const next=key();if(next!==scope){clear();scope=next;}return !!scope;}
 function failure(e:unknown){if(e instanceof MessengerError&&e.status===401&&options.onError(e))return;options.note(e instanceof MessengerError&&[403,404].includes(e.status)?"Сообщение или действие недоступно.":e instanceof MessengerError&&e.status===409?"Сообщение изменилось. Обновите список.":"Не удалось выполнить действие. Попробуйте ещё раз.");}
 function paintReference(slot:RowSlot){
  const c=contexts.get(slot.message.id);if(slot.painted===c)return;slot.painted=c;slot.reference.replaceChildren();slot.reference.hidden=!c?.reference;
  if(c?.reference){
    const r=c.reference;
    if(sourceUnavailable(r))slot.reference.append(el("span","messenger-source-unavailable","Исходное сообщение недоступно"));
    else {
      const source=btn("",()=>options.onJump(r.channelId,r.messageId),"messenger-source-preview");source.setAttribute("aria-label","Перейти к исходному сообщению");
      const heading=el("span","messenger-source-label",r.kind==="forward"?"Переслано":r.kind==="quote"?"Цитата":"Ответ");
      const label=personName(options.people().get(r.authorId),"Пользователь");
      heading.append(el("span","messenger-source-meta",r.channelName?`${r.channelName}, ${label}`:label));
      source.append(heading,el("span","messenger-source-text",r.text||"Сообщение"));slot.reference.append(source);
    }
  }
  slot.thread.replaceChildren();slot.thread.hidden=!!slot.message.threadRootId||!c?.threadCount;
  if(!slot.thread.hidden&&c){
   const count=c.threadCount,button=btn("",()=>options.onThread(slot.message.id),"messenger-thread-count");
   const avatars=el("span","messenger-thread-avatars");
   for(const account of c.threadParticipantIds??[]){const person=options.people().get(account);if(!person)continue;const avatar=messageAvatar(person,personName(person),"messenger-thread-avatar");avatar.title=personName(person);avatars.append(avatar);}
   const icon=document.createElementNS("http://www.w3.org/2000/svg","svg");icon.setAttribute("viewBox","0 0 24 24");icon.setAttribute("fill","none");icon.setAttribute("stroke","currentColor");icon.setAttribute("stroke-width","1.7");icon.setAttribute("stroke-linecap","round");icon.setAttribute("stroke-linejoin","round");icon.setAttribute("aria-hidden","true");const path=document.createElementNS("http://www.w3.org/2000/svg","path");path.setAttribute("d","M9 10V4L3 11l6 7v-6h5a6 6 0 0 1 6 6");icon.append(path);
   const label=discussionReplyCount(count);button.setAttribute("aria-label","Открыть обсуждение: "+label);button.append(avatars,icon,document.createTextNode(label));if(c.threadLastAt){const last="Последнее сообщение: "+new Date(c.threadLastAt).toLocaleString("ru-RU");button.title=last;button.setAttribute("aria-description",last);}
   slot.thread.append(button);
   if(typeof c.threadFollowed==='boolean'&&options.session()?.capabilities.includes(DISCUSSIONS_CAPABILITY)){const follow=btn('',()=>void changeDiscussionFollow(slot,c,follow),'messenger-thread-follow');follow.append(discussionIcon(),document.createTextNode(c.threadFollowed?'Отслеживается':'Отслеживать'));follow.setAttribute('aria-pressed',String(c.threadFollowed));follow.disabled=following.has(slot.message.id);slot.thread.append(follow);}
  }
 }
 function paintRows(){for(const slot of rows)paintReference(slot);}
 async function changeDiscussionFollow(slot:RowSlot,current:MessageContext,anchor:HTMLButtonElement){
  const c=channel(),root=slot.message.id;if(!c||!ensure()||!connected||slot.message.threadRootId||typeof current.threadFollowed!=="boolean"||contexts.get(root)!==current||following.has(root)||!options.session()?.capabilities.includes(DISCUSSIONS_CAPABILITY))return;
  const g=generation,desired=!current.threadFollowed,restoreFocus=document.activeElement===anchor;following.add(root);anchor.disabled=true;
  try{const response=await options.request<{followed:boolean}>(`/channels/${c.id}/threads/${root}/follow`,desired?"PUT":"DELETE",undefined,mutationAbort.signal);if(!live(g)||!connected)return;if(response?.followed!==desired)throw Error("discussion-follow");options.onDiscussionChanged?.();if(contexts.get(root)===current){fetchGeneration++;fetchAbort?.abort();fetchAbort=undefined;contexts.set(root,{...current,threadFollowed:desired});paintRows();stashRefresh();}else refreshContext([root]);}
  catch(e){if(live(g)){failure(e);refreshContext([root]);}}
  finally{if(live(g)){following.delete(root);for(const r of rows)if(r.message.id===root){r.painted=undefined;paintReference(r);}if(restoreFocus&&slot.row.isConnected)slot.thread.querySelector<HTMLButtonElement>('.messenger-thread-follow')?.focus({preventScroll:true});}}
 }
 function closePinPanel(entry=pinPanel){if(!entry||pinPanel!==entry)return;pinPanel=undefined;entry.host.replaceChildren();}
 function paintPinPanel(){
   const entry=pinPanel;if(!entry)return;if(!entry.current()||!entry.host.isConnected){closePinPanel(entry);return;}
   const focus=entry.host.contains(document.activeElement)?(document.activeElement as HTMLElement)?.dataset.pinFocus:undefined;
   const g=generation,host=entry.host;host.replaceChildren();
   const canUse=(p:Pin,button:HTMLElement)=>pinPanel===entry&&entry.current()&&host.contains(button)&&live(g)&&connected&&pinsLoaded&&!pinsBusy&&pins.includes(p);
   const status=(text:string)=>{const label=el("p","messenger-action-description",text);label.setAttribute("role","status");host.append(label);};
   if(!connected)status("Закреплённые сообщения пока недоступны.");
   else if(pinsBusy)status("Загрузка закреплённых сообщений…");
   else if(!pinsLoaded){status("Не удалось загрузить закреплённые сообщения.");const retry=btn("Повторить",()=>{if(pinPanel===entry&&entry.current()&&host.contains(retry))void refreshPins();});retry.dataset.pinFocus="retry";host.append(retry);}
   else if(!pins.length)status("Нет закреплённых сообщений.");
   else for(const p of pins){const row=el("div","messenger-pin-dialog-row"),label=[p.plainText,attachmentSummary(p.attachments)].filter(Boolean).join(" · ")||"Сообщение";
     const link=btn(label,()=>{if(canUse(p,link)&&entry.beforeJump())options.onJump(p.channelId,p.id);},"messenger-pin-dialog-link");link.dataset.pinFocus="jump:"+p.id;link.title=label;row.append(link);
     const c=channel();if(c?.canManage||c?.kind==="direct"){const remove=btn("Снять",()=>{if(canUse(p,remove))void mutation("pin",{id:p.id,channelId:p.channelId,version:1},true);});remove.dataset.pinFocus="remove:"+p.id;row.append(remove);}host.append(row);
   }
   if(focus){const target=Array.from(host.querySelectorAll<HTMLElement>("[data-pin-focus]")).find(button=>button.dataset.pinFocus===focus);if(target)target.focus({preventScroll:true});else entry.focusFallback();}
 }
 function mountPinPanel(entry:PinPanelEntry){
   closePinPanel();if(!entry.current()||!entry.host.isConnected)return ()=>{};
   const available=ensure();pinPanel=entry;
   if(available&&connected)void refreshPins();else paintPinPanel();return ()=>closePinPanel(entry);
 }
 function publishPinCount(){const c=channel(),s=options.session();options.onVisiblePinCount?.(c&&s&&live(generation)&&connected&&pinsLoaded&&!pinsBusy?{channel:c,accountId:s.accountId,serverScope:s.serverScope,count:pins.length}:undefined);}
 function paintPins(){
   publishPinCount();paintPinPanel();pinsElement.replaceChildren();pinsElement.hidden=pins.length===0;
   if(!pins.length)return;
   const latest=pins[0];const link=btn("",()=>options.onJump(latest.channelId,latest.id),"messenger-pin-preview");
   link.append(el("strong","","Закреплено"),el("span","",[latest.plainText,attachmentSummary(latest.attachments)].filter(Boolean).join(" · ")||"Сообщение"));
   const list=btn(`Все (${pins.length})`,()=>void showPins(),"messenger-pin-list-button");list.setAttribute("aria-label",`Все закреплённые сообщения (${pins.length})`);
   pinsElement.append(link,list);
 }
 function stashRefresh(){
  if(!connected||!scope||timer||fetchAbort)return;
  timer=window.setTimeout(()=>{timer=0;void fetchContexts();},20);
 }
 async function fetchContexts(){
  const c=channel();if(!connected||!c||fetchAbort||!ensure())return;
  const ask=visible.filter(x=>!contexts.has(x));if(!ask.length)return;
  const g=generation,f=fetchGeneration,current=new AbortController();fetchAbort=current;let success=false;
  try{
   const response=await options.request<{contexts:unknown[];revision:number}>(`/channels/${c.id}/message-contexts?ids=${encodeURIComponent(ask.join(","))}`,"GET",undefined,current.signal);
   if(!live(g)||f!==fetchGeneration||current.signal.aborted||!connected)return;
   if(!sequence(response?.revision)||!Array.isArray(response.contexts))throw Error("Некорректный контекст сообщений");
   if(rev!==undefined&&response.revision<rev)return;
   // A newer HTTP revision can arrive before the socket notification. Clear
   // every older projection before accepting this response.
   if(rev!==undefined&&response.revision>rev){contexts.clear();paintRows();closeMenu();closeDialog();pinAbort?.abort();pinAbort=undefined;pinsBusy=false;pins=[];pinsLoaded=false;paintPins();void refreshPins();options.onContextInvalidated?.();}
   rev=response.revision;
   const wanted=new Set(ask);for(const x of ask)contexts.set(x,null);
   for(const raw of response.contexts){const next=normalizeContext(raw,wanted);if(next)contexts.set(next.messageId,next);}
   // Never cache or display detached messages' private previews.
   const keep=new Set(visible);for(const x of contexts.keys())if(!keep.has(x))contexts.delete(x);
   paintRows();success=true;
  }catch(e){if(live(g)&&f===fetchGeneration&&!current.signal.aborted){contexts.clear();paintRows();if(e instanceof MessengerError&&e.status===401)options.onError(e);}}
  finally{if(fetchAbort===current){fetchAbort=undefined;if(success)stashRefresh();}}
 }
 function pruneRows(){for(const slot of rows)if(!slot.row.isConnected)rows.delete(slot);if(menuAnchor&&!menuAnchor.isConnected){
  // A status-only refresh replaces the DOM row without changing its message
  // version. Keep the menu and its authorized details open on the same row.
  const current=activeSlot,replacement=current&&[...rows].find(s=>s.message.id===current.message.id&&s.message.channelId===current.message.channelId&&s.message.version===current.message.version);
  if(!current||!replacement){closeMenu();return;}menuAnchor.setAttribute("aria-expanded","false");menuAnchor=replacement.row;menuAnchor.setAttribute("aria-expanded","true");current.menu=replacement.row;current.body=replacement.body;current.message=replacement.message;const summary=menu?.querySelector("summary");if(summary)summary.textContent=detailsLabel(current.message);
 }}
 function syncVisible(ids:readonly string[],isConnected:boolean){
  if(!ensure())return;const next=copyKeys(ids);pruneRows();
  visible=next;
  if(!isConnected){if(connected){connected=false;rev=undefined;closeMenu();closeDialog();clearFetch();options.onContextInvalidated?.();}return;}
  connected=true;const keep=new Set(visible);for(const x of contexts.keys())if(!keep.has(x))contexts.delete(x);paintRows();
  stashRefresh();if(!pinsLoaded&&!pinsBusy)void refreshPins(false);
 }
 function invalidate(){
  for(const slot of rows)slot.savedQuote=undefined;
  if(!ensure())return;
  closeMenu();closeDialog();clearFetch();options.onContextInvalidated?.();if(connected){stashRefresh();void refreshPins();}
 }
 function contextChanged(revision:number){
  if(!ensure()||!sequence(revision)||rev!==undefined&&revision<=rev)return;
  rev=revision;invalidate();
 }
 function refreshContext(ids:readonly string[]){
  if(!ensure())return;
  // A thread-count change is not a new account invalidation revision. Abort
  // an older response before dropping only the affected destination rows.
  fetchGeneration++;fetchAbort?.abort();fetchAbort=undefined;for(const x of ids)contexts.delete(x);paintRows();stashRefresh();
 }
 async function refreshPins(force=true){
  const c=channel();if(!ensure()||!connected||!c||pinsBusy&&!force)return;
  pinAbort?.abort();const g=generation,ctrl=new AbortController();pinAbort=ctrl;pinsBusy=true;publishPinCount();paintPinPanel();
  try{const response=await options.request<{pins:unknown[]}>(`/channels/${c.id}/pins`,"GET",undefined,ctrl.signal);if(!live(g)||pinAbort!==ctrl||ctrl.signal.aborted||!connected)return;const next=decodePinList(response?.pins,c.id);if(!next)throw Error("invalid-pins");pins=next;pinsLoaded=true;paintPins();}
  catch(e){if(live(g)&&pinAbort===ctrl&&!ctrl.signal.aborted){pins=[];pinsLoaded=false;paintPins();if(e instanceof MessengerError&&e.status===401)options.onError(e);}}
  finally{if(pinAbort===ctrl){pinAbort=undefined;pinsBusy=false;publishPinCount();paintPinPanel();}}
 }
 function openDialog(title:string,anchor?:HTMLElement){
  closeMenu();closeDialog();const d=el("dialog","messenger-action-dialog"),header=el("header","messenger-action-dialog-heading"),heading=el("h2","",title);
  const titleID="message-action-"+crypto.randomUUID();heading.id=titleID;d.setAttribute("aria-labelledby",titleID);const close=withIcon(btn("",()=>closeDialog(true),"messenger-action-close"), "close");close.setAttribute("aria-label","Закрыть");
  header.append(heading,close);d.append(header);document.body.append(d);dialog=d;dialogAnchor=anchor;
  d.addEventListener("cancel",e=>{e.preventDefault();closeDialog(true);});d.addEventListener("click",e=>{if(e.target===d)closeDialog(true);});
  try{d.showModal();}catch{closeDialog(true);options.note("Сначала закройте другое окно.");}
  return d;
 }
 async function mutation(action:Mutation,message:Pick<ActionMessage,"channelId"|"id"|"version">,unpin=false){
  if(!ensure()||!connected||!id(message.id)||message.channelId!==channel()?.id)return;
  const current=channel(),s=options.session();if(action==="delete"&&!s?.platformAdmin||action==="pin"&&!(current?.canManage||current?.kind==="direct"))return;
  const mark=action+":"+message.id;if(mutating.has(mark))return;mutating.add(mark);
  const g=generation,ctrl=mutationAbort;const route=`/channels/${message.channelId}`;
  try{
   if(action==="pin")await options.request<void>(`${route}/pins/${message.id}`,unpin?"DELETE":"PUT",undefined,ctrl.signal);
   if(action==="hide")await options.request<void>(`${route}/messages/${message.id}/hide`,"POST",undefined,ctrl.signal);
   if(action==="delete"){if(!sequence(message.version,1))return;await options.request<void>(`${route}/messages/${message.id}?version=${message.version}`,"DELETE",undefined,ctrl.signal);}
   if(!live(g)||ctrl.signal.aborted)return;
   if(action!=="pin")contexts.delete(message.id);options.onMutation([message.id],action);paintRows();pinAbort?.abort();pinAbort=undefined;pinsBusy=false;pinsLoaded=false;if(action!=="pin"){pins=pins.filter(p=>p.id!==message.id);paintPins();}await refreshPins();
  }catch(e){if(live(g)&&!ctrl.signal.aborted)failure(e);}
  finally{if(live(g))mutating.delete(mark);}
 }
 function confirmDelete(message:ActionMessage,global:boolean,anchor:HTMLElement){
  if(global&&!options.session()?.platformAdmin)return;
  const d=openDialog(global?"Удалить для всех?":"Скрыть для себя?",anchor);
  d.append(el("p","messenger-action-description",global?"Сообщение исчезнет для всех участников. Восстановить его нельзя.":"Сообщение пропадёт из вашей истории на всех устройствах. Остальные участники продолжат его видеть."));
  const footer=el("div","messenger-action-dialog-footer"),cancel=btn("Отмена",()=>closeDialog(true)),confirm=btn(global?"Удалить для всех":"Скрыть",()=>{closeDialog();void mutation(global?"delete":"hide",message);},global?"messenger-action-danger":"messenger-action-primary");
  footer.append(cancel,confirm);d.append(footer);cancel.focus();
 }
 async function showPins(entry?:PinDialogEntry){
  if(entry&&!entry.current())return;if(!ensure()||!connected){entry?.unavailable();return;}const g=generation;
  if(!pinsLoaded)await refreshPins();if(!live(g)||!connected||entry&&!entry.current())return;if(!pinsLoaded){if(entry)entry.unavailable();else options.note("Не удалось загрузить закреплённые сообщения.");return;}
  const d=openDialog("Закреплённые сообщения",entry?.anchor??pinsElement.querySelector("button")??undefined),list=el("div","messenger-pin-dialog-list");if(!d.isConnected||!d.open)return;d.append(list);
  if(!pins.length)list.append(el("p","messenger-action-description","Нет закреплённых сообщений."));
  for(const p of pins){const row=el("div","messenger-pin-dialog-row"),link=btn([p.plainText,attachmentSummary(p.attachments)].filter(Boolean).join(" · ")||"Сообщение",()=>{closeDialog();if(entry&&!entry.beforeJump())return;options.onJump(p.channelId,p.id);},"messenger-pin-dialog-link");row.append(link);
   const c=channel();if(c?.canManage||c?.kind==="direct"){const remove=btn("Снять",()=>{closeDialog();if(entry&&!entry.current())return;void mutation("pin",{id:p.id,channelId:p.channelId,version:1},true);});row.append(remove);}
   list.append(row);}
 }
 function chooseTargets(message:ActionMessage,quote:QuoteRange|undefined,forward:boolean,anchor:HTMLElement){
  const channelList=eligibleTargets(options.channels()),d=openDialog(forward?"Переслать сообщение":"Ответить в другом канале",anchor);const list=el("div","messenger-target-list"),search=el("input","messenger-target-search");
  search.type="search";search.placeholder="Найти канал";search.setAttribute("aria-label","Поиск каналов");d.append(search);
  const selected=new Set<string>();let useQuote=false;
  if(!forward&&quote){const label=el("label","messenger-target-option"),check=el("input");check.type="checkbox";check.addEventListener("change",()=>useQuote=check.checked);label.append(check,document.createTextNode("С выбранной цитатой"));d.append(label);}
  const submit=btn(forward?"Переслать":"Ответить",()=>void finalize(),"messenger-action-primary");submit.disabled=true;
  const render=()=>{list.replaceChildren();const q=search.value.toLocaleLowerCase().trim();for(const c of channelList){if(!channelName(c).toLocaleLowerCase().includes(q)||!forward&&c.id===message.channelId)continue;
   const label=el("label","messenger-target-option"),check=el("input");check.type=forward?"checkbox":"radio";check.name=forward?"forward-"+c.id:"reply-target";check.checked=selected.has(c.id);check.addEventListener("change",()=>{if(!forward)selected.clear();if(check.checked)selected.add(c.id);else selected.delete(c.id);submit.disabled=selected.size===0;if(!forward)render();});label.append(check,document.createTextNode(channelName(c)||"Канал"));list.append(label);}
   if(!list.children.length)list.append(el("p","messenger-action-description","Нет доступных каналов."));
  };
  async function finalize(){if(submit.disabled||!ensure()||!connected)return;const current=new Set(eligibleTargets(options.channels()).map(c=>c.id)),targets=[...selected].filter(x=>current.has(x));if(!targets.length){options.note("Выбранные каналы больше недоступны.");return;}
   const ref=makeReference(message,forward?"forward":useQuote?"quote":"reply",!forward&&useQuote?quote:undefined);if(!ref)return;
   const g=generation;submit.disabled=true;closeDialog();try{if(forward)await options.onForward(ref,targets,message);else await options.onReference(ref,targets[0],message);}catch(e){if(live(g))failure(e);}
  }
  search.addEventListener("input",render);render();d.append(list);const footer=el("div","messenger-action-dialog-footer");footer.append(btn("Отмена",()=>closeDialog(true)),submit);d.append(footer);search.focus();
 }
 function selection(message:ActionMessage,body:HTMLElement):QuoteRange|undefined{
  const s=window.getSelection();if(!s||s.rangeCount!==1||s.isCollapsed)return;
  const r=s.getRangeAt(0);if(!body.contains(r.startContainer)||!body.contains(r.endContainer))return;
  const range=options.quoteRange(body,r,message.plainText);return validQuote(range,message.plainText)?range:undefined;
 }
 const detailsLabel=(message:ActionMessage)=>message.authorId===options.session()?.accountId&&message.receiptSummary?.readCount?`Прочитали: ${message.receiptSummary.readCount} · Подробнее`:"Информация о сообщении";
 function openMenu(slot:RowSlot,point?:{x:number;y:number}){
  if(!ensure()||!connected||slot.message.channelId!==channel()?.id)return;
  closeMenu();const message=slot.message,quote=selection(message,slot.body)??slot.savedQuote;slot.savedQuote=undefined;
  const m=el("div","messenger-message-action-menu");m.setAttribute("role","menu");m.setAttribute("aria-label","Действия с сообщением");menu=m;activeSlot=slot;menuAnchor=slot.menu;slot.menu.setAttribute("aria-expanded","true");
  const item=(text:string,action:()=>void,danger=false)=>{const b=btn(text,()=>{closeMenu();action();},danger?"messenger-menu-item messenger-menu-danger":"messenger-menu-item");b.setAttribute("role","menuitem");m.append(b);};
  const reference=(kind:"reply"|"quote")=>{const r=makeReference(message,kind,kind==="quote"?quote:undefined);if(r){const g=generation;try{Promise.resolve(options.onReference(r,message.channelId,message)).catch(e=>{if(live(g))failure(e);});}catch(e){if(live(g))failure(e);}}};
  const react=!!options.onReaction&&(options.canReact?.(message)??true);
  if(react&&options.onQuickReaction){
    const quick=el("div","messenger-menu-reactions");
    const paint=(values:string[])=>{quick.replaceChildren();for(const value of values.slice(0,6)){const b=btn("",()=>{closeMenu();options.onQuickReaction?.(slot.message,value);},"messenger-menu-emoji");b.setAttribute("role","menuitem");b.setAttribute("aria-label","Реакция "+value);renderEmoji(b,value);quick.append(b);}const more=btn("…",()=>{closeMenu();options.onReaction?.(slot.message,slot.menu);},"messenger-menu-emoji");more.setAttribute("role","menuitem");more.setAttribute("aria-label","Все реакции");quick.append(more);};
    const fallback=["👍","❤️","😂","😮","😢","🙌"];paint(fallback);m.append(quick);
    void options.recentReactions?.().then(values=>{if(menu===m&&values.length){const focused=quick.contains(document.activeElement);paint([...new Set([...values,...fallback])]);if(focused)quick.querySelector("button")?.focus();}}).catch(()=>{});
  }
  item("Ответить",()=>reference("reply"));
  if(quote)item("Ответить с цитатой",()=>reference("quote"));
  item("Ответить в другом канале",()=>chooseTargets(message,quote,false,slot.menu));
  item("Переслать",()=>chooseTargets(message,undefined,true,slot.menu));
  item("Обсудить в треде",()=>options.onThread(message.threadRootId||message.id));
  if(react&&!options.onQuickReaction)item("Реакция",()=>options.onReaction?.(slot.message,slot.menu));
  if(!message.threadRootId&&(channel()?.canManage||channel()?.kind==="direct")){
    const pinned=pins.some(p=>p.id===message.id);item(pinned?"Снять закрепление":"Закрепить",()=>void mutation("pin",message,pinned));
  }
  const copy=(value:string)=>{if(!navigator.clipboard){options.note("Буфер обмена недоступен.");return;}void navigator.clipboard.writeText(value).then(()=>options.note("Скопировано.")).catch(()=>options.note("Не удалось скопировать."));};
  item("Копировать текст",()=>copy(quote?[...message.plainText].slice(quote.start,quote.end).join(""):message.plainText));
  item("Копировать ссылку",()=>{const url=new URL("/messenger/",location.origin);url.searchParams.set("channel",message.channelId);url.searchParams.set("message",message.id);copy(url.href);});
  if(message.plainText)item("Выделить текст",()=>{const range=document.createRange();range.selectNodeContents(slot.body);const selected=window.getSelection();selected?.removeAllRanges();selected?.addRange(range);});
  item("Скрыть для себя",()=>confirmDelete(message,false,slot.menu));
  if(options.session()?.platformAdmin)item("Удалить для всех",()=>confirmDelete(message,true,slot.menu),true);
  if(react&&options.mountDetails){const details=el("details","messenger-menu-details");const summary=el("summary","messenger-menu-item","Информация о сообщении");summary.setAttribute("role","menuitem");summary.setAttribute("aria-label","Информация о сообщении");summary.textContent=detailsLabel(message);details.append(summary);m.append(details);menuCleanup=options.mountDetails(message,details);}
  document.body.append(m);const rect=slot.menu.getBoundingClientRect();
  const resize=()=>{const width=m.offsetWidth,height=m.offsetHeight;
  m.style.left=Math.max(8,Math.min(point?.x??rect.right-width,window.innerWidth-width-8))+"px";
  m.style.top=Math.max(8,Math.min(point?.y??rect.bottom,window.innerHeight-height-8))+"px";};resize();const observer=new ResizeObserver(resize);observer.observe(m);const cleanup=menuCleanup;menuCleanup=()=>{observer.disconnect();cleanup?.();};
  const allItems=()=>Array.from(m.querySelectorAll<HTMLElement>("[role=menuitem]"));
  m.addEventListener("keydown",e=>{const items=allItems();const at=items.indexOf(document.activeElement as HTMLElement);if(e.key==="Escape"){e.preventDefault();closeMenu(true);return;}if(e.key==="Tab")return;const target=e.key==="ArrowDown"?(at+1)%items.length:e.key==="ArrowUp"?(at<1?items.length-1:at-1):e.key==="Home"?0:e.key==="End"?items.length-1:-1;if(target>=0){e.preventDefault();items[target].focus();}});
  m.addEventListener("focusout",e=>{if(e.relatedTarget instanceof Node&&!m.contains(e.relatedTarget))closeMenu();});allItems()[0]?.focus();
 }
 function attachRow(row:HTMLElement,message:ActionMessage,bodyEl:HTMLElement){
  if(!ensure()||!id(message.id)||message.channelId!==channel()?.id)return;
  // Row instances are virtualized. Contexts are weakly scoped by active row;
  // syncVisible prunes detached rows and bounds the fetch set.
  const ref=el("div","messenger-message-reference"),thread=el("div","messenger-thread-action");
  row.setAttribute("aria-haspopup","menu");row.setAttribute("aria-expanded","false");
  const slot:RowSlot={row,message,body:bodyEl,reference:ref,thread,menu:row};rows.add(slot);row.classList.add("messenger-action-row");ref.hidden=thread.hidden=true;bodyEl.before(ref);const activity=row.querySelector(".messenger-message-activity");if(activity)activity.append(thread);else bodyEl.after(thread);paintReference(slot);
  row.addEventListener("contextmenu",e=>{if(blocked(e.target))return;e.preventDefault();stop();if(menuAnchor===row&&!selection(message,bodyEl))return;openMenu(slot,{x:e.clientX,y:e.clientY});});
  row.addEventListener("keydown",e=>{if(e.key==="ContextMenu"||e.shiftKey&&e.key==="F10"){e.preventDefault();openMenu(slot);}});
  let hold=0,origin: {x:number;y:number}|undefined;
  const stop=()=>{window.clearTimeout(hold);hold=0;origin=undefined;};
  row.addEventListener("pointerdown",e=>{if(e.pointerType!=="touch"||blocked(e.target))return;stop();origin={x:e.clientX,y:e.clientY};hold=window.setTimeout(()=>{hold=0;if(row.isConnected&&origin)openMenu(slot,origin);},550);});
  row.addEventListener("pointermove",e=>{if(origin&&Math.hypot(e.clientX-origin.x,e.clientY-origin.y)>12)stop();});
  row.addEventListener("pointerup",stop);row.addEventListener("pointercancel",stop);row.addEventListener("pointerleave",stop);
 }
 function outside(e:PointerEvent){if(menu&&e.target instanceof Node&&!menu.contains(e.target))closeMenu();}
 function outsideKey(e:KeyboardEvent){if(menu&&e.key==="Escape"){e.preventDefault();closeMenu(true);}}
 document.addEventListener("pointerdown",outside,true);document.addEventListener("keydown",outsideKey);

 const onResize=()=>closeMenu();
 window.addEventListener("resize",onResize);
 return {pinsElement,mountPinPanel,attachRow,pruneRows,syncVisible,contextChanged,refreshContext,refreshPins,showPins,invalidate,clear,clearSelection(){closeMenu();window.getSelection()?.removeAllRanges();},destroy(){clear();document.removeEventListener("pointerdown",outside,true);document.removeEventListener("keydown",outsideKey);window.removeEventListener("resize",onResize);pinsElement.remove();}};
}
