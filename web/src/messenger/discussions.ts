import {MessengerError} from "./api.js";
import {channelName,personName,type Channel,type Person,type Session} from "./model.js";
import {UUID,sequence} from "./message-model.js";
import {messageAvatar} from "./message-chrome.js";
export const DISCUSSIONS_CAPABILITY="discussions-review-v1";
const replyForms=new Intl.PluralRules("ru");
export function discussionReplyCount(count:number){const form=replyForms.select(count);return `${count} ${form==="one"?"ответ":form==="few"?"ответа":"ответов"}`;}
export type DiscussionRow={channelId:string;rootId:string;rootDeleted:boolean;authorId?:number;rootAt?:string;text?:string;replyCount:number;lastAt?:string;participantIds?:number[];unread:number;channelVersion:number};
export type DiscussionPage={rows:DiscussionRow[];people:Person[];more:boolean};
const object=(x:unknown):x is Record<string,unknown>=>!!x&&typeof x==="object"&&!Array.isArray(x);
const date=(x:unknown):x is string=>typeof x==="string"&&Number.isFinite(Date.parse(x));
const id=(x:unknown):x is string=>typeof x==="string"&&UUID.test(x);
const text=(x:unknown,max:number):x is string=>typeof x==="string"&&[...x].length<=max;
export function decodeDiscussionPage(raw:unknown):DiscussionPage|undefined{
 if(!object(raw)||!Array.isArray(raw.rows)||raw.rows.length>50||!Array.isArray(raw.people)||raw.people.length>200||typeof raw.more!=="boolean")return;
 const rows:DiscussionRow[]=[],seen=new Set<string>(),allowed=new Set<number>();
 for(const v of raw.rows){
  if(!object(v)||!id(v.channelId)||!id(v.rootId)||seen.has(v.rootId)||typeof v.rootDeleted!=="boolean"||!sequence(v.channelVersion,1)||!sequence(v.replyCount)||!sequence(v.unread)||v.unread>v.replyCount)return;
  if(v.rootDeleted&&(v.authorId!==undefined||v.rootAt!==undefined||v.text!==undefined))return;
  if(!v.rootDeleted&&(!sequence(v.authorId,1)||!date(v.rootAt)||v.text!==undefined&&!text(v.text,240)))return;
  if(v.replyCount>0?!date(v.lastAt):v.lastAt!==undefined)return;
  if(v.participantIds!==undefined&&(!Array.isArray(v.participantIds)||v.participantIds.length>Math.min(v.replyCount,3)||!v.participantIds.every(x=>sequence(x,1))||new Set(v.participantIds).size!==v.participantIds.length))return;
  const row:DiscussionRow={channelId:v.channelId,rootId:v.rootId,rootDeleted:v.rootDeleted,replyCount:v.replyCount,unread:v.unread,channelVersion:v.channelVersion};
  if(!v.rootDeleted){row.authorId=v.authorId as number;row.rootAt=v.rootAt as string;row.text=v.text as string|undefined;allowed.add(row.authorId);}
  if(v.lastAt!==undefined)row.lastAt=v.lastAt as string;
  if(Array.isArray(v.participantIds)){row.participantIds=[...v.participantIds];for(const participant of row.participantIds)allowed.add(participant);}
  rows.push(row);seen.add(row.rootId);
 }
 const people:Person[]=[],seenPeople=new Set<number>();
 for(const v of raw.people){
  if(!object(v)||!sequence(v.accountId,1)||!allowed.has(v.accountId)||seenPeople.has(v.accountId)||!text(v.displayName,200)||!text(v.handle,100)||v.avatarUrl!==undefined&&!text(v.avatarUrl,250))return;
  people.push({accountId:v.accountId,displayName:v.displayName,handle:v.handle,...(typeof v.avatarUrl==="string"?{avatarUrl:v.avatarUrl}:{})});seenPeople.add(v.accountId);
 }
 return{rows,people,more:raw.more};
}
export function discussionAvailable(row:DiscussionRow,channel:Channel|undefined){return !!channel&&channel.member&&channel.id===row.channelId&&channel.version===row.channelVersion;}
const el=<K extends keyof HTMLElementTagNameMap>(tag:K,cls="",label=""):HTMLElementTagNameMap[K]=>{const n=document.createElement(tag);n.className=cls;n.textContent=label;return n;};
const button=(label:string,action:()=>void,cls="button-quiet")=>{const b=el("button",cls,label);b.type="button";b.addEventListener("click",action);return b;};
export function discussionIcon(){const icon=document.createElementNS("http://www.w3.org/2000/svg","svg");icon.setAttribute("viewBox","0 0 24 24");icon.setAttribute("fill","none");icon.setAttribute("stroke","currentColor");icon.setAttribute("stroke-width","1.7");icon.setAttribute("stroke-linecap","round");icon.setAttribute("stroke-linejoin","round");icon.setAttribute("aria-hidden","true");const p=document.createElementNS("http://www.w3.org/2000/svg","path");p.setAttribute("d","M3 4h15v11H9l-6 4V4zM7 8h7M7 11h5M21 7v12h-8l-3 2");icon.append(p);return icon;}
type Options={
 sidebar:HTMLElement;body:HTMLElement;chatHost:HTMLElement;
 session:()=>Session|undefined;channel:(id:string)=>Channel|undefined;
 request:<T>(path:string,method?:string,body?:unknown,signal?:AbortSignal)=>Promise<T>;
 onEnter:()=>void;onOpen:(row:DiscussionRow)=>void;onCloseSelection:()=>void;onAuthLost:()=>void;onFollowChanged?:(row:DiscussionRow)=>void;
};
export function setupDiscussions(options:Options){
 const {sidebar,body,chatHost}=options;
 let shortcuts=sidebar.querySelector<HTMLElement>("#messenger-sidebar-shortcuts");
 if(!shortcuts){shortcuts=el("div");shortcuts.id="messenger-sidebar-shortcuts";sidebar.prepend(shortcuts);}
 const nav=button("",()=>open(),"messenger-discussions-nav");nav.id="messenger-discussions-nav";nav.append(discussionIcon(),el("span","","Обсуждения"));nav.hidden=true;shortcuts.append(nav);
 const host=el("section","messenger-discussions-list"),header=el("header","messenger-discussions-list-header");host.hidden=true;host.id="messenger-discussions-list";host.setAttribute("aria-label","Обсуждения");
 const head=el("div","messenger-discussions-list-title");head.append(discussionIcon(),el("h2","","Обсуждения"));
 const refreshButton=button("↻",()=>void refresh(true),"header-icon-button messenger-discussions-refresh");refreshButton.setAttribute("aria-label","Обновить обсуждения");head.append(refreshButton);
 const tabs=el("div","messenger-discussions-tabs");tabs.setAttribute("role","group");tabs.setAttribute("aria-label","Фильтр обсуждений");
 const followed=button("Отслеживаемые обсуждения",()=>switchTab(false)),unread=button("Непрочитанное",()=>switchTab(true));tabs.append(followed,unread);header.append(head,tabs);
 const status=el("p","messenger-discussions-status");status.setAttribute("role","status");
 const list=el("div","messenger-discussions-rows");list.setAttribute("aria-label","Список обсуждений");
 const more=button("Показать ещё",()=>void load(false),"button-quiet messenger-discussions-more");more.hidden=true;
 const scroll=el("div","messenger-discussions-scroll");scroll.append(status,list,more);host.append(header,scroll);body.insertBefore(host,chatHost);
 const empty=el("div","messenger-discussions-detail-empty"),emptyTitle=el("h2","","Выберите обсуждение"),emptyNote=el("p","muted","Переписка откроется здесь.");empty.hidden=true;empty.append(discussionIcon(),emptyTitle,emptyNote);chatHost.append(empty);
 const mutations=new Map<string,AbortController>();let active=false,activeOwner="",unreadOnly=false,selected:DiscussionRow|undefined,rows:DiscussionRow[]=[],people=new Map<number,Person>(),offset=0,hasMore=false,generation=0,controller:AbortController|undefined,refreshTimer=0,loading=false;
 const supported=()=>!!options.session()?.capabilities.includes(DISCUSSIONS_CAPABILITY);
 const owner=()=>{const s=options.session();return s?s.serverScope+":"+s.accountId:"";};
 function paintMode(){nav.hidden=!supported();nav.setAttribute("aria-current",active?"page":"false");host.hidden=!active;empty.hidden=!active||!!selected;body.dataset.discussions=String(active);body.dataset.discussionSelected=String(!!selected);document.body.dataset.discussionsActive=String(active);followed.setAttribute("aria-pressed",String(!unreadOnly));unread.setAttribute("aria-pressed",String(unreadOnly));}
 function clearRequest(){generation++;controller?.abort();controller=undefined;loading=false;window.clearTimeout(refreshTimer);refreshTimer=0;}
 function close(){clearRequest();for(const request of mutations.values())request.abort();mutations.clear();active=false;activeOwner="";selected=undefined;rows=[];people.clear();offset=0;hasMore=false;status.textContent="";list.replaceChildren();more.hidden=true;paintMode();}
 function sync(){if(!supported()||active&&activeOwner!==owner()){const hadSelection=!!selected;clearRequest();for(const request of mutations.values())request.abort();mutations.clear();selected=undefined;rows=[];people.clear();activeOwner=owner();list.replaceChildren();more.hidden=true;paintMode();if(hadSelection)options.onCloseSelection();close();return;}nav.hidden=false;if(active&&selected&&!discussionAvailable(selected,options.channel(selected.channelId))){selected=undefined;paintMode();options.onCloseSelection();}if(active){rows=rows.filter(row=>discussionAvailable(row,options.channel(row.channelId)));const ids=new Set(rows.flatMap(row=>[...(row.authorId?[row.authorId]:[]),...(row.participantIds??[])]));for(const id of people.keys())if(!ids.has(id))people.delete(id);paint();}}
 function open(){if(!supported())return;if(active){void refresh(true);return;}active=true;activeOwner=owner();unreadOnly=false;selected=undefined;status.textContent="Загрузка обсуждений…";paintMode();paint();options.onEnter();void refresh(true);}
 function switchTab(value:boolean){if(value===unreadOnly)return;unreadOnly=value;clearRequest();offset=0;hasMore=false;rows=[];people.clear();status.textContent="Загрузка обсуждений…";paintMode();paint();void refresh(true);}
 function closeSelection(){if(!selected)return;selected=undefined;paintMode();paint();options.onCloseSelection();}
 const usable=(row:DiscussionRow)=>active&&supported()&&activeOwner===owner()&&rows.includes(row)&&discussionAvailable(row,options.channel(row.channelId));
 function renderRow(row:DiscussionRow){
  const c=options.channel(row.channelId);if(!discussionAvailable(row,c))return;
  const author=row.authorId?people.get(row.authorId):undefined;
  const b=button("",()=>{if(!usable(row))return;selected=row;paintMode();paint();options.onOpen(row);},"messenger-discussion-preview");
  b.dataset.rootId=row.rootId;b.setAttribute("aria-current",String(selected?.rootId===row.rootId));if(row.unread)b.dataset.unread="true";
  const avatar=row.rootDeleted?el("span","messenger-discussion-deleted-avatar","×"):messageAvatar(author,personName(author));
  const content=el("span","messenger-discussion-preview-content"),meta=el("span","messenger-discussion-preview-meta");const authorLabel=el("strong","",row.rootDeleted?"Исходное сообщение удалено":personName(author));authorLabel.title=authorLabel.textContent??"";const channel=el("small","messenger-discussion-channel",channelName(c!));channel.title=channel.textContent??"";meta.append(authorLabel,channel);
  const when=row.lastAt??row.rootAt;if(when){const time=el("time","",new Date(when).toLocaleString("ru-RU",{day:"numeric",month:"short",hour:"2-digit",minute:"2-digit"}));time.dateTime=when;time.title=new Date(when).toLocaleString("ru-RU");meta.append(time);}
  const excerpt=el("span","messenger-discussion-excerpt",row.rootDeleted?"Сообщение удалено":row.text||"Сообщение");const foot=el("span","messenger-discussion-preview-footer"),participants=el("span","messenger-thread-avatars");
  for(const id of row.participantIds??[]){const person=people.get(id);if(!person)continue;const avatar=messageAvatar(person,personName(person),"messenger-thread-avatar");avatar.title=personName(person);participants.append(avatar);}
  foot.append(participants,discussionIcon(),el("span","",discussionReplyCount(row.replyCount)));
  if(row.unread){const count=el("span","messenger-discussion-unread-count",row.unread>99?"99+":String(row.unread));count.setAttribute("aria-label","Непрочитанных ответов: "+row.unread);foot.append(count);}
  content.append(meta,excerpt,foot);b.append(avatar,content);const wrapper=el("div","messenger-discussion-preview-wrapper");const remove=button("×",()=>void unfollow(row),"messenger-discussion-unfollow");remove.dataset.rootId=row.rootId;remove.dataset.discussionAction="unfollow";remove.title="Перестать отслеживать";remove.setAttribute("aria-label","Перестать отслеживать обсуждение");remove.disabled=mutations.has(row.rootId);wrapper.append(b,remove);return wrapper;
 }
 async function unfollow(row:DiscussionRow){
  if(!usable(row)||mutations.has(row.rootId))return;
  const identity=owner(),request=new AbortController();mutations.set(row.rootId,request);paint();
  try{const response=await options.request<{followed:boolean}>(`/channels/${row.channelId}/threads/${row.rootId}/follow`,"DELETE",undefined,request.signal);
   if(request.signal.aborted||!active||owner()!==identity)return;if(response?.followed!==false)throw Error("discussion-follow");
   rows=rows.filter(item=>item.rootId!==row.rootId);options.onFollowChanged?.(row);paint();void refresh(true);
  }catch(e){if(!request.signal.aborted&&active&&owner()===identity){if(e instanceof MessengerError&&e.status===401){close();options.onAuthLost();return;}status.textContent="Не удалось изменить отслеживание. Обновите список.";}}
  finally{if(mutations.get(row.rootId)===request){mutations.delete(row.rootId);paint();}}
 }
 function paint(){
  if(active&&activeOwner!==owner()){list.replaceChildren();more.hidden=true;return;}
  const focused=host.contains(document.activeElement)?document.activeElement as HTMLElement:undefined,focus=focused?.dataset.rootId,action=focused?.dataset.discussionAction;
  list.replaceChildren(...rows.flatMap(row=>{const node=renderRow(row);return node?[node]:[];}));
  if(focus){const candidates=Array.from(list.querySelectorAll<HTMLElement>("[data-root-id]")).filter(n=>n.dataset.rootId===focus);const target=candidates.find(n=>n.dataset.discussionAction===action&&!n.hasAttribute("disabled"))??candidates.find(n=>!n.dataset.discussionAction)??(unreadOnly?unread:followed);target.focus({preventScroll:true});}
  more.hidden=!hasMore||offset>=5000;more.disabled=loading;
  if(!loading&&!rows.length&&!status.textContent&&!(hasMore&&offset<5000))status.textContent=unreadOnly?"Нет непрочитанных обсуждений.":"Нет отслеживаемых обсуждений. Нажмите «Отслеживать» под сообщением или ответьте в обсуждении.";
  const caughtUp=unreadOnly&&!loading&&!rows.length&&status.textContent==="Нет непрочитанных обсуждений.";emptyTitle.textContent=caughtUp?"Похоже, вы всё обсудили":"Выберите обсуждение";emptyNote.textContent=caughtUp?"У вас нет непрочитанных обсуждений.":"Переписка откроется здесь.";
 }
 async function load(reset:boolean,quiet=false){
  if(!active||!supported()||activeOwner!==owner()||document.hidden||loading&&!reset||!reset&&!hasMore)return;
  if(reset){clearRequest();offset=0;}
  const token=generation,identity=owner(),filter=unreadOnly,request=new AbortController();controller=request;loading=true;
  if(!quiet){status.textContent="Загрузка обсуждений…";refreshButton.disabled=true;}more.disabled=true;
  try{
   const raw=await options.request<unknown>("/discussions?unread="+Number(filter)+"&offset="+offset,"GET",undefined,request.signal);
   if(request.signal.aborted||token!==generation||!active||owner()!==identity||filter!==unreadOnly)return;
   const page=decodeDiscussionPage(raw);if(!page)throw Error("discussion-page");
   const allowed=page.rows.filter(row=>discussionAvailable(row,options.channel(row.channelId))),ids=new Set<number>();
   for(const row of allowed){if(row.authorId)ids.add(row.authorId);for(const author of row.participantIds??[])ids.add(author);}
   if(reset){rows=[];people.clear();}
   for(const p of page.people)if(ids.has(p.accountId))people.set(p.accountId,p);
   const mapped=new Map(rows.map(row=>[row.rootId,row]));for(const row of allowed)mapped.set(row.rootId,row);rows=[...mapped.values()];offset+=page.rows.length;hasMore=page.more;
   status.textContent="";
  }catch(e){if(!request.signal.aborted&&token===generation&&active&&owner()===identity){if(e instanceof MessengerError&&e.status===401){close();options.onAuthLost();return;}rows=[];people.clear();hasMore=false;status.textContent="Не удалось загрузить обсуждения. Обновите список.";}}
  finally{if(controller===request){controller=undefined;loading=false;refreshButton.disabled=false;paint();}}
 }
 function refresh(explicit=false){if(!active||!supported()||document.hidden||!explicit&&(loading||offset>50))return Promise.resolve();return load(true,!explicit);}
 function scheduleRefresh(){if(!active||document.hidden||refreshTimer||loading||offset>50)return;refreshTimer=window.setTimeout(()=>{refreshTimer=0;void refresh();},350);}
 const timer=window.setInterval(()=>{if(active&&!document.hidden)void refresh();},20_000);
 function visibility(){if(document.hidden){clearRequest();rows=[];people.clear();paint();}else if(active)void refresh();}
 document.addEventListener("visibilitychange",visibility);
 return {get active(){return active;},get selection(){return selected;},sync,open,close,closeSelection,scheduleRefresh,destroy(){close();window.clearInterval(timer);document.removeEventListener("visibilitychange",visibility);nav.remove();host.remove();empty.remove();}};
}
