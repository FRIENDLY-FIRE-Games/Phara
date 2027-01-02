import {MessengerError} from "./api.js";
import {channelName,type Channel,type Session} from "./model.js";
import {decodeMentionInbox,mentionInboxRoute,mentionRowAvailable,MENTION_INBOX_CAPABILITY,type MentionCursor,type MentionRow} from "./mention-inbox-model.js";
const el=<K extends keyof HTMLElementTagNameMap>(tag:K,cls="",label=""):HTMLElementTagNameMap[K]=>{const n=document.createElement(tag);n.className=cls;n.textContent=label;return n;};
const button=(label:string,action:()=>void,cls="button-quiet")=>{const b=el("button",cls,label);b.type="button";b.addEventListener("click",action);return b;};
type Options={sidebar:HTMLElement;session:()=>Session|undefined;epoch:()=>number;channel:(id:string)=>Channel|undefined;request:(path:string,signal:AbortSignal)=>Promise<unknown>;onOpen:(row:MentionRow)=>void;onAuthLost:()=>void};
export function setupMentionInbox(o:Options){
 const shortcut=o.sidebar.querySelector<HTMLElement>("#messenger-sidebar-shortcuts")!;const badge=el("span","messenger-discussion-unread-count");
 const nav=button("",()=>{if(!supported())return;if(document.querySelector("dialog[open]"))return;dialog.showModal();void load(false);},"messenger-discussions-nav");nav.id="messenger-mentions-nav";nav.hidden=true;
 nav.append(el("span","messenger-mention-symbol","@"),el("span","","Упоминания"),badge);badge.hidden=true;shortcut.append(nav);
 const dialog=el("dialog","messenger-mentions-dialog");dialog.setAttribute("aria-label","Непрочитанные упоминания");const section=el("section");
 const heading=el("header","messenger-dialog-heading"),title=el("h2","","Непрочитанные упоминания"),refresh=button("Обновить",()=>void load(false)),close=button("Закрыть",()=>dialog.close());
 heading.append(title,refresh,close);const status=el("p","muted");status.setAttribute("role","status");const list=el("div","messenger-mention-rows"),more=button("Показать ещё",()=>void load(true));more.hidden=true;
 section.append(heading,status,list,more);dialog.append(section);document.body.append(dialog);
 let owner="",rows:MentionRow[]=[],cursor:MentionCursor|undefined,baseCount="",generation=0,flight:AbortController|undefined,timer=0,last=0;
 const supported=()=>!!o.session()?.capabilities.includes(MENTION_INBOX_CAPABILITY);
 const identity=()=>{const s=o.session();return s?s.serverScope+":"+s.accountId+":"+o.epoch():"";};
 function clear(){generation++;flight?.abort();flight=undefined;window.clearTimeout(timer);timer=0;last=0;owner="";rows=[];cursor=undefined;baseCount="";list.replaceChildren();more.hidden=true;badge.hidden=true;nav.hidden=true;if(dialog.open)dialog.close();}
 function paint(){badge.textContent=baseCount;badge.hidden=!baseCount;list.replaceChildren();for(const row of rows){const c=o.channel(row.channelId);if(!mentionRowAvailable(row,c))continue;const b=button("",()=>{if(owner!==identity()||!supported()||!rows.includes(row)||!mentionRowAvailable(row,o.channel(row.channelId)))return;if(dialog.open)dialog.close();o.onOpen(row);},"messenger-discussion-preview");b.dataset.mentionMessage=row.messageId;
 const meta=el("span","messenger-discussion-preview-meta");meta.append(el("strong","",channelName(c!)),el("small","muted",row.reasons===3?"@all · @here":row.reasons===1?"@all":"@here"));
 const time=el("time","muted",new Date(row.createdAt).toLocaleString("ru-RU",{day:"numeric",month:"short",hour:"2-digit",minute:"2-digit"}));time.dateTime=row.createdAt;const content=el("span","messenger-discussion-preview-content");content.append(meta,el("span","messenger-discussion-excerpt",row.text||"Сообщение"),time);b.append(content);list.append(b);}
 if(dialog.open)status.textContent=rows.length?"":"Нет непрочитанных упоминаний.";more.hidden=!cursor;more.disabled=!!flight;
 }
 function sync(){if(!supported()){if(owner)clear();return;}const id=identity();if(id!==owner){clear();owner=id;nav.hidden=false;void load(false);return;}nav.hidden=false;if(rows.some(row=>!mentionRowAvailable(row,o.channel(row.channelId)))){rows=rows.filter(row=>mentionRowAvailable(row,o.channel(row.channelId)));baseCount="";cursor=undefined;paint();schedule();}}
 function schedule(){if(!supported()||document.hidden||owner!==identity()||timer)return;timer=window.setTimeout(()=>{timer=0;if(!flight&&owner===identity()&&supported())void load(false);},Math.max(300,1000-(performance.now()-last)));}
 async function load(append:boolean){const s=o.session(),id=identity();if(!s||!supported()||!id||id!==owner||document.hidden||append&&!cursor)return;if(append&&flight)return;
 flight?.abort();const g=++generation,ctrl=new AbortController(),requested=append?cursor:undefined;flight=ctrl;last=performance.now();more.disabled=true;if(dialog.open)status.textContent="Загрузка…";
 try{const page=decodeMentionInbox(await o.request(mentionInboxRoute(requested),ctrl.signal),s,requested);
 if(ctrl.signal.aborted||g!==generation||id!==identity()||owner!==id||!supported())return;
 // A stale local channel list cannot display even an authorized prior preview.
 if(page.rows.some(row=>!mentionRowAvailable(row,o.channel(row.channelId)))){rows=[];cursor=undefined;baseCount="";paint();if(dialog.open)status.textContent="Список каналов изменился. Обновите.";return;}
 const ids=new Set((append?rows:[]).map(r=>r.messageId));rows=append?[...rows,...page.rows.filter(r=>!ids.has(r.messageId))]:page.rows;
 cursor=page.next;if(!append)baseCount=page.more?"50+":page.rows.length?String(page.rows.length):"";paint();
 }catch(e){if(!ctrl.signal.aborted&&g===generation&&owner===id&&id===identity()){rows=[];cursor=undefined;baseCount="";paint();if(e instanceof MessengerError&&e.status===401){clear();o.onAuthLost();return;}if(dialog.open)status.textContent="Не удалось обновить упоминания.";}}
 finally{if(flight===ctrl){flight=undefined;more.disabled=false;}}}
 dialog.addEventListener("close",()=>{if(rows.length>50){rows=rows.slice(0,50);cursor=undefined;}});
 document.addEventListener("visibilitychange",()=>{if(document.hidden){flight?.abort();rows=[];cursor=undefined;baseCount="";paint();}else schedule();});
 return {sync,schedule,clear};
}