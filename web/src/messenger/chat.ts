import { withIcon } from "../ui-icon.js";
import {channelMentionContext,channelMentionKinds,channelMentionBodyAllowed} from "./channel-mention-client.js";
import type { JSONContent } from "@tiptap/core";
import {renderEmoji,type EmojiAPI} from "../emoji-picker.js";
import { MessengerError } from "./api.js";
import { channelName, personName, sameChannelAuthority, type Channel, type Person, type Session } from "./model.js";
import { EMPTY_MESSAGE, sequence, type MessageReferenceInput, acceptedEvents, mergeMessages, validMessage, HISTORY_LIMIT, UUID, type Message, type Pending, type EventPage, type EventBatch, type HistoryPage, type MessageResult, type TimelineItem } from "./message-model.js";
import { quoteRange, renderMessageBody, displayDate, displayTime, grouped, sameMessageDay } from "./message-render.js";
import { MessageTimeline } from "./timeline.js";
import {messageAvatar,paintMessagePresence,type MessagePresence} from "./message-chrome.js";
import { setupMessageComposer } from "./composer.js";
import {createReceiptController} from "./receipts.js";
import {setupInteractionUI} from "./interactions.js";
import {senderStatus,validSummary,type StatusItem} from "./receipt-model.js";
import {setupMessageActions,type PinDialogEntry,type PinPanelEntry,type VisiblePinCount} from "./message-actions.js";
import {setupThreadPanel} from "./thread.js";
import {setupAttachmentGallery} from "./attachment-gallery.js";
import {androidAttachmentPort,saveAndroidAttachment} from "./attachment-android.js";
import {ATTACHMENT_CAPABILITY,IMAGE_CAPABILITY,isPresentedImage,appendAttachmentList,attachmentFilesError,attachmentForm,attachmentAudienceCurrent,pendingAttachmentFits,validAttachmentFilename,type MessageAttachment} from "./attachment-model.js";
export type MessengerChatOptions={
  host:HTMLElement;request:<T>(route:string,method?:string,body?:unknown,signal?:AbortSignal,channelVersion?:number)=>Promise<T>;
  history:(channel:Channel,before?:number,signal?:AbortSignal)=>Promise<HistoryPage>;invalidateHistory:(id?:string)=>void;pruneHistory:(channels:readonly Channel[])=>void;
  session:()=>Session|undefined;verifySession:()=>Promise<Session>;emojiAPI:EmojiAPI;
  downloadAttachment:(channelId:string,messageId:string,attachmentId:string,size:number,signal?:AbortSignal)=>Promise<Blob>;
  channels:()=>readonly Channel[];onOpenChannel:(id:string)=>void;
  onAuthLost:()=>void;onChannelLost:(id:string)=>void;onUnreadChanged:()=>void;
  searchButton:HTMLButtonElement;onMembersChanged:(id:string,people:readonly Person[]|undefined)=>void;onThreadOpened:()=>void;onVisiblePinCount?:(receipt:VisiblePinCount|undefined)=>void;onFilesInvalidated?:()=>void;onDiscussionChanged?:()=>void;onThreadClosedByUser?:()=>void;isDiscussions?:()=>boolean;messagePresence?:(accountId:number,channel:Channel,identity:Session)=>MessagePresence|undefined;
};
const button=(text:string,action:()=>void)=>{const b=document.createElement("button");b.type="button";b.textContent=text;b.addEventListener("click",action);return b;};
const path=(id:string)=>{if(!UUID.test(id))throw Error("Invalid channel");return `/channels/${id}`;};
const transient=(error:unknown)=>!(error instanceof MessengerError)||error.status>=500||error.status===429;
export function setupMessengerChat(options:MessengerChatOptions){
  const {host,request}=options;host.classList.remove("messenger-empty","messenger-channel-placeholder");host.classList.add("messenger-chat-host");
  const header=document.createElement("div"),connection=document.createElement("span"),older=button("Загрузить предыдущие",()=>void loadOlder()),retry=button("Повторить",()=>void snapshot());
  header.className="messenger-chat-status";connection.setAttribute("role","status");connection.className="messenger-chat-connection visually-hidden";older.className=retry.className="messenger-chat-small";older.hidden=retry.hidden=true;const searchButton=options.searchButton;searchButton.hidden=true;searchButton.addEventListener("click",()=>interactions.openSearch(searchButton));header.append(connection,older,retry);
  const empty=document.createElement("div");empty.className="messenger-chat-empty";empty.textContent="Сообщений пока нет";empty.hidden=true;
  const newer=button("К последним сообщениям",()=>void jumpLatest());newer.className="messenger-new-messages";newer.hidden=true;
  const composeHost=document.createElement("div"),liveNote=document.createElement("p");composeHost.className="messenger-compose-host";liveNote.className="messenger-chat-note";liveNote.setAttribute("role","status");
  let channel:Channel|undefined,identity:Session|undefined,ownerKey="",generation=0,controller:AbortController|undefined,replayController:AbortController|undefined,sendController=new AbortController();
  let composer:ReturnType<typeof setupMessageComposer>|undefined,people=new Map<number,Person>(),messages:Message[]=[],before:number|undefined,more=false,cursor=0,ready=false,loading=false,loadingOlder=false,tailDetached=false,newBelow=0;
  let socket:WebSocket|undefined,reconnectTimer=0,replayTimer=0,handshakeTimer=0,memberTimer=0,reconnectAttempts=0,replayBusy=false,noteTimer=0;
  const drafts=new Map<string,{body?:JSONContent;files:readonly File[]}>(),pending=new Map<string,Pending[]>(),inFlight=new Map<string,{channelId:string;controller:AbortController}>();let flushing=false,memberRevision=0;let receipts:ReturnType<typeof createReceiptController>|undefined,statusTimer=0,proofRefreshes=0;let statusChain=Promise.resolve();const statusIDs=new Set<string>();
  const anchors=new Map<string,{channel:Channel;anchor:ReturnType<MessageTimeline["captureAnchor"]>}>();
  const timeline=new MessageTimeline(renderRow,()=>{if(!tailDetached&&timeline.nearBottom()&&newBelow){newBelow=0;updateNewer();}});
  const mainPane=document.createElement("section"),threadHost=document.createElement("aside");mainPane.className="messenger-chat-main";
  const voiceRailHeader=document.createElement("header"),voiceRailTitle=document.createElement("h2"),voiceRailClose=withIcon(button("",()=>document.getElementById("messenger-voice-chat-toggle")?.click()), "close");voiceRailHeader.className="messenger-voice-chat-heading";voiceRailClose.className="header-icon-button";voiceRailClose.setAttribute("aria-label","Скрыть чат канала");voiceRailClose.title="Скрыть чат канала";voiceRailHeader.append(voiceRailTitle,voiceRailClose);
  let connected=false,mainReference:MessageReferenceInput|undefined,transitionRef:{reference:MessageReferenceInput;target:string}|undefined,transitionJump:{id:string;target:string}|undefined,referenceRevision=0;
  const removedIDs=new Set<string>(),hiddenRoots=new Set<string>();
  let uploadCapability=false,imageUploadCapability=false,attachmentRejected=false,imageRejected=false;const downloads=new Map<string,{ctrl:AbortController;messageId:string;threadRootId?:string}>(),objectURLs=new Set<string>();
  const gallery=setupAttachmentGallery({load:options.downloadAttachment,active:m=>!!channel&&!!identity&&m.channelId===channel.id&&!removedIDs.has(m.id)&&!(m.threadRootId&&hiddenRoots.has(m.threadRootId)),onAuthLost:loseAuth});
  const actionsEnabled=()=>!!identity?.capabilities.includes("message-actions-v1");
  const thread=setupThreadPanel({host:threadHost,request,session:()=>identity,channel:()=>channel?.id,channelLabel:()=>channel?channelName(channel):"",people:()=>people,emojiAPI:options.emojiAPI,renderRow,pending:root=>channel?outgoing(channel.id).filter(p=>p.threadRootId===root):[],onSend:(root,body,text,files,group)=>{if(!channel)return false;const accepted=enqueueDelivery(channel.id,body,text,thread.reference,root,files,group);if(accepted)thread.setReference();return accepted;},onOpen:root=>{host.dataset.threadOpen=String(!!root);if(root)options.onThreadOpened();syncVisible();},onCloseRequested:options.onThreadClosedByUser,onVisible:()=>syncVisible(),onReceived:reconcilePending,onUnread:options.onUnreadChanged,onAuthLost:loseAuth,onUnavailable:()=>{options.onThreadClosedByUser?.();note("Обсуждение больше недоступно.");void snapshot();},note});
  const actions=setupMessageActions({request,channel:()=>channel,channels:options.channels,session:()=>identity,people:()=>people,quoteRange,onReference:applyReference,onForward:forwardTo,onThread:root=>void thread.open(root),onJump:jumpByID,onMutation:(ids,action)=>{if(action==="pin")void actions.refreshPins();else removeMessages(ids,action);},onContextInvalidated:invalidateReferences,onVisiblePinCount:options.onVisiblePinCount,onDiscussionChanged:options.onDiscussionChanged,onReaction:(m,anchor)=>interactions.pickReaction(m,anchor),canReact:m=>receiptsEnabled()&&!!m.receiptSummary,recentReactions:()=>interactions.recentReactions(),onQuickReaction:(m,value)=>void interactions.toggleReaction(m,value,true),mountDetails:(m,host)=>interactions.mountDetails(m,host),onError:e=>{if(e instanceof MessengerError&&e.status===401){loseAuth();return true;}return false;},note});
  mainPane.append(voiceRailHeader,header,actions.pinsElement,timeline.viewport,empty,newer,liveNote,composeHost);host.replaceChildren(mainPane,threadHost);
  let syncScheduled=false,lastVisible="";function syncVisible(){if(syncScheduled)return;syncScheduled=true;queueMicrotask(()=>{syncScheduled=false;gallery.prune();if(!actionsEnabled())return;const ids=[...new Set([...(options.isDiscussions?.()?threadHost:host).querySelectorAll<HTMLElement>(".messenger-message-row:not([data-pending])")].map(row=>row.dataset.messageId!).filter(Boolean))].slice(0,100);const key=channel?.id+":"+connected+":"+ids.join(",");if(key===lastVisible){actions.pruneRows();return;}lastVisible=key;actions.syncVisible(ids,connected);});}
  const actionObserver=new MutationObserver(syncVisible);actionObserver.observe(timeline.viewport,{childList:true,subtree:true});actionObserver.observe(threadHost,{childList:true,subtree:true});
  const receiptsEnabled=()=>!!identity?.capabilities.includes("receipts-v1");
  const interactions=setupInteractionUI({request,emojiAPI:options.emojiAPI,channel:()=>channel?.id,people:()=>people,account:()=>identity?.accountId,onReceived:list=>receipts?.received(list),onJump:m=>void jumpToMessage(m),onReaction:id=>refreshStatus([id]),onError:e=>channel?messageFailure(e,channel.id):true,note});
  function alive(token:number,id:string){return generation===token&&channel?.id===id&&!controller?.signal.aborted;}
  function status(text:string,quiet=false){connection.classList.toggle("visually-hidden",quiet||!text);if(connection.textContent!==text)connection.textContent=text;}
  function note(text:string){liveNote.textContent=text;window.clearTimeout(noteTimer);noteTimer=window.setTimeout(()=>liveNote.textContent="",6000);}

  function abortDownloads(ids?:ReadonlySet<string>,hide=false){gallery.clear(ids);for(const [key,value] of downloads){if(!ids||ids.has(value.messageId)||hide&&value.threadRootId&&ids.has(value.threadRootId)){value.ctrl.abort();downloads.delete(key);}}for(const url of objectURLs){URL.revokeObjectURL(url);objectURLs.delete(url);}}
  function updateAttachmentCapability(value:boolean,images=false){
    images=value&&images;
    if(identity&&(!value||!images))identity={...identity,capabilities:identity.capabilities.filter(c=>(value||c!==ATTACHMENT_CAPABILITY)&&(images||c!==IMAGE_CAPABILITY))};
    const changed=value!==uploadCapability||images!==imageUploadCapability;if(!changed)return;
    uploadCapability=value;imageUploadCapability=images;
    if(!value||!images){
      abortDownloads();
      for(const [id,draft] of drafts){const files=value?draft.files.filter(f=>!isPresentedImage(f)):[];if(draft.body||files.length)drafts.set(id,{body:draft.body,files});else drafts.delete(id);}
      for(const [id,list] of pending){const next=list.flatMap(p=>{const revoked=p.files?.length&&(!value||p.files.some(isPresentedImage));if(!revoked)return [p];inFlight.get(p.clientMessageId)?.controller.abort();return p.plainText||p.reference?[{...p,files:undefined,attachmentAuthority:undefined,status:"failed" as const,retryable:false,error:"Загрузка вложений отключена. Отредактируйте сообщение."}]:[];});if(next.length)pending.set(id,next);else pending.delete(id);}
    }
    composer?.setAttachmentEnabled(value,images);thread.setAttachmentEnabled(value,images);if(channel){render(false);timeline.refreshRows();thread.refreshRows();}
  }
  async function saveAttachment(message:Pick<Message,"id"|"channelId"|"threadRootId">,file:MessageAttachment,anchor:HTMLButtonElement,guard:()=>boolean=()=>true,panelSignal?:AbortSignal){
    if(!guard()||panelSignal?.aborted||!channel||!identity||message.channelId!==channel.id||removedIDs.has(message.id)||message.threadRootId&&hiddenRoots.has(message.threadRootId)||!validAttachmentFilename(file.filename))return;
    const nativeAndroid=Boolean((window as Window&{pharaShellAndroid?:unknown}).pharaShellAndroid),nativePort=androidAttachmentPort();if(nativeAndroid&&!nativePort){note("\u041e\u0431\u043d\u043e\u0432\u0438\u0442\u0435 \u043f\u0440\u0438\u043b\u043e\u0436\u0435\u043d\u0438\u0435 Android.");return;}
    const id=channel.id,token=generation,scopeKey=ownerKey,key=message.id+":"+file.id;if(downloads.has(key))return;
    // Native SAF deliberately backgrounds the WebView while the explicit save
    // is in progress. Actual account/channel generation and hide/delete still
    // cancel it through the existing download registry; transient panel
    // visibility must not cancel the native picker itself.
    const ctrl=new AbortController(),panelAbort=()=>ctrl.abort(),viewSignal=nativeAndroid?undefined:panelSignal;viewSignal?.addEventListener("abort",panelAbort,{once:true});const downloadCurrent=()=>!ctrl.signal.aborted&&alive(token,id)&&scopeKey===ownerKey&&!removedIDs.has(message.id)&&!(message.threadRootId&&hiddenRoots.has(message.threadRootId));downloads.set(key,{ctrl,messageId:message.id,threadRootId:message.threadRootId});anchor.disabled=true;const timeout=window.setTimeout(()=>ctrl.abort(),nativeAndroid?185000:30000);
    try{
      if(nativeAndroid&&nativePort){const saved=await saveAndroidAttachment(nativePort,file,identity.accountId,()=>downloadCurrent()?options.downloadAttachment(id,message.id,file.id,file.size,ctrl.signal):Promise.reject(Error("stale-attachment-scope")),ctrl.signal);if(alive(token,id)&&scopeKey===ownerKey&&!ctrl.signal.aborted)note(saved?"\u0424\u0430\u0439\u043b \u0441\u043e\u0445\u0440\u0430\u043d\u0451\u043d.":"\u0421\u043e\u0445\u0440\u0430\u043d\u0435\u043d\u0438\u0435 \u043e\u0442\u043c\u0435\u043d\u0435\u043d\u043e \u0438\u043b\u0438 \u043d\u0435 \u0443\u0434\u0430\u043b\u043e\u0441\u044c.");return;}
      const blob=await options.downloadAttachment(id,message.id,file.id,file.size,ctrl.signal);
      if(!guard()||ctrl.signal.aborted||!alive(token,id)||scopeKey!==ownerKey||removedIDs.has(message.id)||message.threadRootId&&hiddenRoots.has(message.threadRootId)||blob.size!==file.size||blob.type!=="application/octet-stream")return;
      const url=URL.createObjectURL(blob);objectURLs.add(url);const link=document.createElement("a");link.href=url;link.download=file.filename;link.rel="noopener";document.body.append(link);try{link.click();}finally{link.remove();window.setTimeout(()=>{if(objectURLs.delete(url))URL.revokeObjectURL(url);},1000);}
    }catch(e){if(!ctrl.signal.aborted&&alive(token,id)&&scopeKey===ownerKey){if(e instanceof MessengerError&&e.status===401)loseAuth();else {if(panelSignal&&e instanceof MessengerError&&[403,404,409].includes(e.status))options.onFilesInvalidated?.();note(e instanceof MessengerError&&e.status===404?"Вложение больше недоступно.":e instanceof MessengerError&&e.status===429?"Слишком много загрузок. Повторите позже.":"Не удалось скачать вложение.");}}}
    finally{viewSignal?.removeEventListener("abort",panelAbort);window.clearTimeout(timeout);if(downloads.get(key)?.ctrl===ctrl)downloads.delete(key);anchor.disabled=false;}
  }
  function updateNewer(){newer.hidden=!tailDetached&&!newBelow;newer.textContent=newBelow?`Новые сообщения (${newBelow>99?"99+":newBelow})`:"К последним сообщениям";}
  function userLabel(author:number){return personName(people.get(author),author===identity?.accountId?"Вы":"Пользователь недоступен");}
  function renderRow(item:TimelineItem,previous?:TimelineItem){
    const row=document.createElement("article");row.className="messenger-message-row";row.tabIndex=0;const local=!("id" in item);row.dataset.messageId=local?item.clientMessageId:item.id;if(local)row.dataset.pending=item.status;const own=item.authorId===identity?.accountId;row.dataset.own=String(own);
    if(!previous||!sameMessageDay(item,previous)){const day=document.createElement("div");day.className="messenger-message-day";day.textContent=displayDate(item.createdAt);row.append(day);}
    const line=document.createElement("div");line.className="messenger-message-line";const avatar=messageAvatar(people.get(item.authorId),userLabel(item.authorId));row.dataset.authorId=String(item.authorId);
    const groupedRow=grouped(item,previous);if(groupedRow)avatar.classList.add("messenger-avatar-placeholder");
    const content=document.createElement("div");content.className="messenger-message-content";const meta=document.createElement("div");meta.className="messenger-message-meta";const author=document.createElement("strong");author.textContent=userLabel(item.authorId);if(groupedRow)author.classList.add("visually-hidden");const time=document.createElement("time");time.dateTime=item.createdAt;time.textContent=displayTime(item.createdAt);time.title=new Date(item.createdAt).toLocaleString("ru-RU");meta.append(author,time);if(groupedRow)meta.classList.add("messenger-message-grouped");else if(channel&&identity)paintMessagePresence(avatar,meta,options.messagePresence?.(item.authorId,channel,identity));const footer=document.createElement("div");footer.className="messenger-message-footer";const activity=document.createElement("div");activity.className="messenger-message-activity";const stamp=document.createElement("div");stamp.className="messenger-message-stamp";footer.append(activity,stamp);
    if(own){
      if(!local&&receiptsEnabled()&&item.receiptSummary){const indicator=senderStatus(item.receiptSummary);const state=button(indicator.symbol,()=>interactions.openDetails(item,state));state.className="messenger-receipt-indicator";state.dataset.readAll=String(indicator.readAll);state.title=indicator.label;state.setAttribute("aria-label",indicator.label);stamp.append(state);}
      else{const state=document.createElement("span");state.className="messenger-send-state";state.textContent=local?item.status==="pending"?"Отправляется…":item.status==="queued"?"Ожидает сети":"Не отправлено":senderStatus(undefined).symbol;if(!local)state.setAttribute("aria-label",senderStatus(undefined).label);stamp.append(state);}
    }
    const bodyElement=renderMessageBody(item.body,people,identity?.serverScope??"");content.append(meta,bodyElement);if(local&&item.files?.length)appendAttachmentList(content,item.files);else if(!local&&item.attachments?.length)gallery.mount(content,item,(file,anchor)=>void saveAttachment(item,file,anchor));
    if(!local&&receiptsEnabled()&&item.receiptSummary?.reactions.length){
      const reactions=document.createElement("div");reactions.className="messenger-reactions";
      for(const reaction of item.receiptSummary.reactions){const chip=button("",()=>void interactions.toggleReaction(item,reaction.emoji));chip.className="messenger-reaction-chip";chip.setAttribute("aria-pressed",String(reaction.reacted));chip.setAttribute("aria-label",`${reaction.reacted?"Убрать":"Добавить"} реакцию ${reaction.emoji}, ${reaction.count}`);const icon=document.createElement("span");renderEmoji(icon,reaction.emoji);const count=document.createElement("span");count.textContent=String(reaction.count);chip.append(icon,count);reactions.append(chip);}
      activity.append(reactions);
    }
    content.append(footer);
    if(local&&item.status==="failed"){
      const failure=document.createElement("div");failure.className="messenger-send-failure";const description=document.createElement("span");description.textContent=item.error||"Не удалось отправить сообщение";failure.append(description);
      if(item.retryable)failure.append(button("Повторить",()=>void transmit(item.channelId,item.clientMessageId)));
      else failure.append(button("Редактировать",()=>{if(item.threadRootId){if(thread.rootId!==item.threadRootId||!thread.restoreFailed(item.body,item.files??[])){note("Откройте пустой редактор треда.");return;}removePending(item.channelId,item.clientMessageId);thread.renderPending();return;}if(!composer?.empty()){note("Сначала завершите текущий черновик.");return;}if(!composer.restore(item.body,item.files??[])){note("Не удалось восстановить вложения.");return;}removePending(item.channelId,item.clientMessageId);render(false);}));content.append(failure);
    }
    line.append(avatar,content);row.append(line);if(!local&&actionsEnabled())actions.attachRow(row,item,bodyElement);return row;
  }
  function outgoing(id:string){return pending.get(id)??[];}
  function putPending(item:Pending){const list=outgoing(item.channelId);pending.set(item.channelId,[...list.filter(p=>p.clientMessageId!==item.clientMessageId),item].sort((a,b)=>a.createdAt.localeCompare(b.createdAt)));}
  function removePending(id:string,clientID:string){const list=outgoing(id).filter(p=>p.clientMessageId!==clientID);if(list.length)pending.set(id,list);else pending.delete(id);}
  function render(jump=false){if(!channel)return;const items:TimelineItem[]=[...messages,...(tailDetached?[]:outgoing(channel.id).filter(p=>!p.threadRootId))];timeline.setItems(items,jump);empty.hidden=items.length>0||!ready;older.hidden=!ready||!more;older.disabled=loadingOlder;older.textContent=loadingOlder?"Загрузка…":"Загрузить предыдущие";updateNewer();thread.renderPending();syncVisible();}
  function clearTransport(){connected=false;if(actionsEnabled())actions.syncVisible([],false);syncVisible();window.clearTimeout(reconnectTimer);window.clearTimeout(replayTimer);window.clearTimeout(handshakeTimer);reconnectTimer=replayTimer=handshakeTimer=0;replayController?.abort();replayController=undefined;replayBusy=false;const old=socket;socket=undefined;if(old){old.onopen=old.onmessage=old.onclose=old.onerror=null;try{old.close(1000,"channel");}catch{}}}
  function teardownView(){voiceRailTitle.textContent="";if(channel&&ready){anchors.delete(channel.id);anchors.set(channel.id,{channel,anchor:timeline.captureAnchor()});while(anchors.size>8)anchors.delete(anchors.keys().next().value!);}generation++;abortDownloads();if(channel){const draft=drafts.get(channel.id);if(draft?.body)drafts.set(channel.id,{body:draft.body,files:[]});else drafts.delete(channel.id);thread.discardAttachmentDrafts(channel.id);}lastVisible="";actions.clear();thread.close();removedIDs.clear();hiddenRoots.clear();receipts?.clear();receipts=undefined;interactions.clear();window.clearTimeout(statusTimer);statusTimer=0;proofRefreshes=0;statusChain=Promise.resolve();statusIDs.clear();searchButton.hidden=true;controller?.abort();controller=undefined;clearTransport();window.clearInterval(memberTimer);memberTimer=0;composer?.destroy();composer=undefined;people.clear();timeline.clear();messages=[];before=undefined;more=false;cursor=0;ready=false;loading=false;loadingOlder=false;tailDetached=false;newBelow=0;reconnectAttempts=0;empty.hidden=true;older.hidden=retry.hidden=newer.hidden=true;status("");note("");channel=undefined;}
  function dropPending(id:string){const had=pending.delete(id);for(const attempt of inFlight.values())if(attempt.channelId===id)attempt.controller.abort();return had;}
  function clear(){teardownView();anchors.clear();options.invalidateHistory();thread.clear();uploadCapability=false;imageUploadCapability=false;attachmentRejected=false;imageRejected=false;transitionRef=transitionJump=undefined;sendController.abort();sendController=new AbortController();pending.clear();drafts.clear();inFlight.clear();flushing=false;ownerKey="";identity=undefined;}
  function loseAuth(){clear();options.onAuthLost();}
  function loseChannel(id:string){const active=channel?.id===id;if(active)teardownView();anchors.delete(id);options.invalidateHistory(id);dropPending(id);drafts.delete(id);thread.prune(new Set(options.channels().filter(c=>c.id!==id&&c.member).map(c=>c.id)));if(transitionRef&&(transitionRef.target===id||transitionRef.reference.channelId===id))transitionRef=undefined;if(transitionJump?.target===id)transitionJump=undefined;if(active)options.onChannelLost(id);}
  function backendFailure(error:unknown,id:string){if(error instanceof MessengerError){if(error.status===401){loseAuth();return true;}if(error.status===403||error.status===404){loseChannel(id);return true;}}return false;}
  function prune(ids:ReadonlySet<string>){options.pruneHistory(options.channels());for(const [id,list] of pending){const current=options.channels().find(c=>c.id===id);for(const p of list)if(p.files?.length&&!attachmentAudienceCurrent(p.attachmentAuthority,current)){inFlight.get(p.clientMessageId)?.controller.abort();removePending(id,p.clientMessageId);}}if(channel&&!ids.has(channel.id))teardownView();for(const [id,saved] of anchors){const current=options.channels().find(c=>c.id===id);if(!ids.has(id)||!current||!sameChannelAuthority(saved.channel,current))anchors.delete(id);}thread.prune(ids);if(transitionRef&&(!ids.has(transitionRef.target)||!ids.has(transitionRef.reference.channelId)))transitionRef=undefined;if(transitionJump&&!ids.has(transitionJump.target))transitionJump=undefined;for(const id of drafts.keys())if(!ids.has(id))drafts.delete(id);for(const id of pending.keys())if(!ids.has(id))dropPending(id);}
  function setChannel(value?:Channel){
    const session=options.session();const key=session?`${session.serverScope}:${session.accountId}`:"";if(ownerKey&&ownerKey!==key)clear();ownerKey=key;identity=session;updateAttachmentCapability(!attachmentRejected&&!!session?.capabilities.includes(ATTACHMENT_CAPABILITY),!imageRejected&&!!session?.capabilities.includes(IMAGE_CAPABILITY));
    if(!session||!value||!value.member){if(channel)teardownView();return;}
    const previous=channel?.id===value.id?channel:undefined;
    if(previous&&sameChannelAuthority(previous,value)){channel=value;thread.refreshHeading();voiceRailTitle.textContent=value.kind==="voice"?value.name:"";if(receiptsEnabled()&&!options.isDiscussions?.()&&!receipts)startReceiptController(value.id,generation,session.accountId).received(messages);return;}
    // An observed new version may be leave+rejoin while the channel stays
    // listed. Its old receipt/rows and references are no longer authority.
    // Preserve only manually typed top-level draft in the same actor/channel
    // and audience; never automatically replay queued old-generation sends.
    let dropped=false;
    if(previous){dropped=dropPending(value.id);transitionRef=transitionJump=undefined;const draft=drafts.get(value.id);if(draft?.body)drafts.set(value.id,{body:draft.body,files:[]});else drafts.delete(value.id);}
    if(transitionRef&&transitionRef.target!==value.id)transitionRef=undefined;if(transitionJump&&transitionJump.target!==value.id)transitionJump=undefined;teardownView();if(previous){anchors.delete(value.id);options.invalidateHistory(value.id);thread.prune(new Set(options.channels().filter(c=>c.id!==value.id&&c.member).map(c=>c.id)));if(previous.kind!==value.kind||previous.visibility!==value.visibility||previous.peer?.accountId!==value.peer?.accountId)drafts.delete(value.id);}channel=value;voiceRailTitle.textContent=value.kind==="voice"?value.name:"";controller=new AbortController();const current=generation;
    composer=setupMessageComposer({host:composeHost,session:identity??session,mentionContext:()=>channelMentionContext(identity,channel,generation,ready&&navigator.onLine,mainReference),emojiAPI:options.emojiAPI,draft:drafts.get(value.id)?.body,files:drafts.get(value.id)?.files,people,onDraft:(body,files)=>{if(generation!==current)return;if(body||files.length){drafts.delete(value.id);drafts.set(value.id,{body,files:[...files]});while(drafts.size>50)drafts.delete(drafts.keys().next().value!);}else drafts.delete(value.id);},onSend:(body,text,files,group)=>queueSend(body,text,files,group)});
    searchButton.hidden=!receiptsEnabled();if(receiptsEnabled()&&!options.isDiscussions?.())startReceiptController(value.id,current,session.accountId);
    status("Загрузка…");void snapshot();if(dropped)note("Доступ к каналу изменился. Ожидающие отправки не повторяются.");void loadPeople(value.id,current);memberTimer=window.setInterval(()=>{if(!document.hidden)void loadPeople(value.id,current);},30_000);
  }
  async function loadPeople(id:string,token:number){
    const revision=++memberRevision;try{const result=await request<{people:Person[]}>(`${path(id)}/members`,"GET",undefined,controller?.signal);if(!alive(token,id)||memberRevision!==revision)return;const next=new Map(result.people.filter(p=>Number.isSafeInteger(p.accountId)&&p.accountId>0).map(p=>[p.accountId,p]));
      options.onMembersChanged(id,[...next.values()]);
      if(next.size!==people.size||[...next].some(([id,p])=>{const before=people.get(id);return !before||before.displayName!==p.displayName||before.handle!==p.handle||before.avatarUrl!==p.avatarUrl;})){people=next;composer?.setPeople(people);thread.setPeople();thread.refreshRows();timeline.refreshRows();interactions.closeDetails();}
    }catch(e){if(alive(token,id)&&memberRevision===revision&&!backendFailure(e,id)){options.onMembersChanged(id,undefined);note("Не удалось обновить участников");}}
  }
  function reconcilePending(incoming:readonly Message[]){for(const m of incoming)if(m.clientMessageId)removePending(m.channelId,m.clientMessageId);}
  async function snapshot(){
    if(!channel||loading)return;const currentChannel=channel,id=channel.id,token=generation,saved=ready?{channel:currentChannel,anchor:timeline.captureAnchor()}:anchors.get(id);loading=true;ready=false;clearTransport();thread.close();composer?.setEnabled(false);retry.hidden=true;status("Загрузка истории…");
    try{const data=await options.history(currentChannel,undefined,controller?.signal);if(!alive(token,id))return;messages=data.messages.filter(m=>!m.threadRootId&&!removedIDs.has(m.id));reconcilePending(messages);cursor=data.serverCursor;before=data.before??messages[0]?.messageSeq;more=data.more;tailDetached=false;newBelow=0;ready=true;receipts?.received(messages);render(true);if(saved&&sameChannelAuthority(saved.channel,currentChannel))timeline.restoreAnchor(saved.anchor);composer?.setEnabled(true);connect();options.onUnreadChanged();void completeTransition(id,token);void flushPending();}
    catch(e){if(alive(token,id)&&!backendFailure(e,id)){status("История недоступна");retry.hidden=false;note("Не удалось загрузить канал. Повторите подключение.");}}
    finally{if(alive(token,id))loading=false;}
  }
  async function loadOlder(){
    if(!channel||!ready||!more||!before||loadingOlder)return;const currentChannel=channel,id=channel.id,token=generation,anchor=before;loadingOlder=true;render();
    try{
      const data=await options.history(currentChannel,anchor,controller?.signal);if(!alive(token,id))return;if(data.messages.some(m=>m.messageSeq>=anchor))throw Error("История не продвигается");
      const rows=data.messages.filter(m=>!m.threadRootId&&!removedIDs.has(m.id));receipts?.received(rows);messages=mergeMessages(messages,rows);before=data.before??messages[0]?.messageSeq;more=data.more;
      if(messages.length>HISTORY_LIMIT){messages=messages.slice(0,HISTORY_LIMIT);tailDetached=true;}render();
    }catch(e){if(alive(token,id)&&!backendFailure(e,id))note("Не удалось загрузить предыдущие сообщения.");}
    finally{if(alive(token,id)){loadingOlder=false;render();}}
  }
  async function jumpLatest(){newBelow=0;if(tailDetached){await snapshot();return;}timeline.jumpBottom();updateNewer();}

  function startReceiptController(id:string,token:number,accountId:number){
    receipts?.clear();receipts=createReceiptController({viewport:timeline.viewport,channelId:id,accountId,request,active:()=>alive(token,id)&&ready&&!options.isDiscussions?.(),message:messageId=>messages.find(m=>m.id===messageId),onRead:options.onUnreadChanged,onError:e=>messageFailure(e,id),onProofExpired:()=>{
      if(!alive(token,id))return;receipts?.clear();receipts=undefined;interactions.clear();if(proofRefreshes++===0){startReceiptController(id,token,accountId);void snapshot();}else note("Не удалось подтвердить прочтение. Обновите канал.");
    }});return receipts;
  }
  function queueStatus(ids:readonly string[]){if(!receiptsEnabled())return;for(const id of ids)statusIDs.add(id);if(statusTimer)return;statusTimer=window.setTimeout(()=>{statusTimer=0;const batch=[...statusIDs];statusIDs.clear();void refreshStatus(batch);},140);}
  function refreshStatus(ids:readonly string[]):Promise<void>{
    if(!channel||!receiptsEnabled())return Promise.resolve();const id=channel.id,token=generation;const run=async()=>{
      if(!alive(token,id))return;const loaded=new Set([...messages.map(m=>m.id),...thread.ids()]);const batch=[...new Set(ids)].filter(messageId=>loaded.has(messageId));
      try{for(let i=0;i<batch.length;i+=100){const part=batch.slice(i,i+100),q=new URLSearchParams({ids:part.join(",")});const result=await request<{statuses:StatusItem[]}>(`${path(id)}/message-status?${q}`,"GET",undefined,controller?.signal);if(!alive(token,id))return;if(!Array.isArray(result.statuses)||result.statuses.length!==part.length||new Set(result.statuses.map(item=>item.messageId)).size!==part.length||result.statuses.some(item=>!part.includes(item.messageId)||!validSummary(item.receiptSummary)))throw Error("message status");const map=new Map(result.statuses.map(item=>[item.messageId,item.receiptSummary]));messages=messages.map(m=>map.has(m.id)?{...m,receiptSummary:map.get(m.id)}:m);thread.updateStatuses(map);}
        if(alive(token,id)){if(batch.length)render();interactions.refreshDetails(ids);}
      }catch(e){if(alive(token,id)&&!messageFailure(e,id))note("Не удалось обновить статусы сообщений.");}
    };const next=statusChain.then(run,run);statusChain=next;return next;
  }
  async function jumpToMessage(target:Message){
    if(!channel||target.channelId!==channel.id||!ready)return;if(target.threadRootId&&actionsEnabled()){await thread.open(target.threadRootId,target);return;}const id=channel.id,token=generation;if(timeline.jumpTo(target.id)){timeline.viewport.focus({preventScroll:true});return;}
    try{
      const position=target.messageSeq<Number.MAX_SAFE_INTEGER?target.messageSeq+1:undefined;const data=await options.history(channel,position,controller?.signal);if(!alive(token,id))return;if(!data.messages.some(m=>m.id===target.id)){note("Сообщение больше недоступно.");return;}
      receipts?.received(data.messages);messages=data.messages.filter(m=>!m.threadRootId&&!removedIDs.has(m.id));reconcilePending(messages);before=data.before??messages[0]?.messageSeq;more=data.more;tailDetached=true;render();timeline.jumpTo(target.id);timeline.viewport.focus({preventScroll:true});
    }catch(e){if(alive(token,id)&&!backendFailure(e,id))note("Не удалось открыть найденное сообщение.");}
  }
  function messageFailure(e:unknown,id:string){if(e instanceof MessengerError){if(e.status===401){loseAuth();return true;}if(e.status===403||e.status===404){options.invalidateHistory(id);anchors.delete(id);if(channel?.id===id){actions.invalidate();void snapshot();}return true;}}return false;}
  function invalidateReferences(){options.onFilesInvalidated?.();interactions.closeReactionPicker();interactions.closeDetails();referenceRevision++;mainReference=undefined;composer?.setReference();thread.setReference();}
  function removeMessages(ids:readonly string[],kind:"hide"|"delete"){
    if(channel){options.invalidateHistory(channel.id);const saved=anchors.get(channel.id);if(saved?.anchor.key&&ids.includes(saved.anchor.key))anchors.delete(channel.id);}
    abortDownloads(new Set(ids),kind==="hide");
    const set=new Set(ids);ids.forEach(id=>{removedIDs.add(id);if(kind==="hide")hiddenRoots.add(id);});while(removedIDs.size>4000)removedIDs.delete(removedIDs.values().next().value!);while(hiddenRoots.size>4000)hiddenRoots.delete(hiddenRoots.values().next().value!);
    messages=messages.filter(m=>!set.has(m.id));receipts?.forget(ids);thread.invalidate(ids,kind);actions.invalidate();if(channel&&kind==="hide")for(const item of outgoing(channel.id))if(item.threadRootId&&set.has(item.threadRootId)){if(item.files?.length)inFlight.get(item.clientMessageId)?.controller.abort();removePending(channel.id,item.clientMessageId);}render();
  }
  async function applyReference(reference:MessageReferenceInput,target:string,source:Message){
    if(!options.channels().some(c=>c.id===target&&c.member))return;
    if(channel?.id!==target){transitionRef={reference,target};options.onOpenChannel(target);return;}
    if(!connected||!ready||source.id!==reference.messageId||source.version!==reference.version)return;
    const label=reference.kind==="quote"?"Цитата":reference.kind==="forward"?"Пересылка":"Ответ";
    const text=reference.quote?[...source.plainText].slice(reference.quote.start,reference.quote.end).join(""):[...source.plainText].slice(0,240).join("");
    if(source.threadRootId&&thread.rootId===source.threadRootId){thread.setReference(reference,{label,text,allowEmpty:reference.kind==="forward",onCancel:()=>thread.setReference()});}
    else{mainReference=reference;composer?.setReference({label,text,allowEmpty:reference.kind==="forward",onCancel:()=>{mainReference=undefined;composer?.setReference();}});}
  }
  async function fetchMessage(cid:string,id:string){if(!options.channels().some(c=>c.id===cid&&c.member)||!UUID.test(id))return;const result=await request<{message:Message}>(`${path(cid)}/messages/${id}`,"GET",undefined,controller?.signal);if(validMessage(result.message,cid)&&result.message.id===id)return result.message;}
  async function jumpByID(cid:string,id:string){if(!options.channels().some(c=>c.id===cid&&c.member))return;if(!UUID.test(id))return;if(channel?.id!==cid){transitionJump={id,target:cid};options.onOpenChannel(cid);return;}if(!connected){transitionJump={id,target:cid};return;}const token=generation;try{const m=await fetchMessage(cid,id);if(alive(token,cid)&&m)await jumpToMessage(m);}catch(e){if(alive(token,cid)){if(e instanceof MessengerError&&e.status===401)loseAuth();else note("Сообщение больше недоступно.");}}}
  async function completeTransition(id:string,token:number){if(!connected||!alive(token,id))return;const ref=transitionRef?.target===id?transitionRef:undefined,jump=transitionJump?.target===id?transitionJump:undefined;if(ref){transitionRef=undefined;const revision=referenceRevision;try{const source=await fetchMessage(ref.reference.channelId,ref.reference.messageId);if(alive(token,id)&&connected&&revision===referenceRevision&&source)await applyReference(ref.reference,id,source);}catch(e){if(alive(token,id)){if(e instanceof MessengerError&&e.status===401)loseAuth();else note("Исходное сообщение недоступно.");}}}if(jump&&alive(token,id)){transitionJump=undefined;await jumpByID(id,jump.id);}}
  function forwardTo(reference:MessageReferenceInput,targets:string[],_source:Message){if(!connected||reference.kind!=="forward")return;const allowed=[...new Set(targets)].filter(id=>options.channels().some(c=>c.id===id&&c.member));if(allowed.length!==new Set(targets).size)return;const capacity=50-[...pending.values()].reduce((n,list)=>n+list.length,0);if(allowed.length>capacity){note("Слишком много ожидающих сообщений.");return;}for(const id of allowed)enqueue(id,EMPTY_MESSAGE,"",reference);note("Пересылка поставлена в очередь.");}
  function accept(page:EventPage,id:string){
    const result=acceptedEvents(page,id,cursor);if(result.hiddenIDs.length)removeMessages(result.hiddenIDs,"hide");if(result.deletedIDs.length)removeMessages(result.deletedIDs,"delete");if(result.pinChanged)void actions.refreshPins();
    const incoming=result.messages.filter(m=>!removedIDs.has(m.id)&&!(m.threadRootId&&hiddenRoots.has(m.threadRootId)));if(incoming.some(m=>!!m.attachments?.length))options.onFilesInvalidated?.();
    const main=incoming.filter(m=>!m.threadRootId),replies=incoming.filter(m=>!!m.threadRootId),known=new Set(messages.map(m=>m.id)),fresh=main.filter(m=>!known.has(m.id)),pinned=timeline.nearBottom()&&!tailDetached;
    receipts?.received([...main,...replies.filter(m=>m.threadRootId!==thread.rootId)]);reconcilePending(incoming);thread.apply(replies);cursor=result.cursor;
    if(replies.length)void actions.refreshContext([...new Set(replies.map(m=>m.threadRootId!))]);
    if(!tailDetached){messages=mergeMessages(messages,main);if(messages.length>HISTORY_LIMIT){if(pinned){messages=messages.slice(-HISTORY_LIMIT);before=messages[0]?.messageSeq;more=true;}else{messages=messages.slice(0,HISTORY_LIMIT);tailDetached=true;}}}
    if(!pinned||tailDetached)newBelow=Math.min(1000,newBelow+fresh.filter(m=>m.authorId!==identity?.accountId).length);
    if(incoming.length||result.removedIDs.length)render(pinned&&!tailDetached);else updateNewer();if(result.statusIDs.length)queueStatus(result.statusIDs);if(incoming.length||result.statusIDs.length||result.removedIDs.length)options.onUnreadChanged();
  }
  function connect(){
    if(!channel||!identity||!ready||socket)return;if(!navigator.onLine){status("Нет сети. Черновик доступен.");return;}
    window.clearTimeout(replayTimer);replayController?.abort();replayController=undefined;replayBusy=false;const id=channel.id,token=generation,accountId=identity.accountId;let ws:WebSocket;
    try{const url=new URL("/api/messenger/v1/ws",location.origin);url.protocol=url.protocol==="https:"?"wss:":"ws:";ws=new WebSocket(url);socket=ws;}
    catch{scheduleReconnect();return;}
    status("Подключение к каналу…");let received=false,contextReady=!actionsEnabled();
    handshakeTimer=window.setTimeout(()=>{if(socket===ws&&!received)try{ws.close(4000,"timeout");}catch{}},8000);
    ws.onopen=()=>{if(!alive(token,id)||socket!==ws)return;ws.send(JSON.stringify({type:"subscribe",version:1,channelId:id,accountId,after:cursor}));};
    ws.onmessage=event=>{
      if(!alive(token,id)||socket!==ws)return;
      try{
        // The server sends an initial context revision after the first event batch.
        // Revalidate cross-channel references only after that invalidation, never before it.
        if(typeof event.data!=="string"||event.data.length>4_500_000)throw Error("message frame");const frame=JSON.parse(event.data);
        if(frame.channelId!==id)throw Error("channel mismatch");
        if(frame.type==="events"){
          accept(frame as EventBatch,id);received=true;connected=true;syncVisible();if(contextReady)void completeTransition(id,token);window.clearTimeout(handshakeTimer);reconnectAttempts=0;status("Подключено",true);
          // ACK only after the actual batch validates and updates the local
          // rendered model. No ACK when history/cursor was not applied.
          if(ws.readyState===WebSocket.OPEN)ws.send(JSON.stringify({type:"ack",version:1,channelId:id,accountId,cursor:frame.cursor}));void flushPending();
        }else if(frame.type==="context.changed"&&received&&actionsEnabled()&&sequence(frame.revision)){actions.contextChanged(frame.revision);contextReady=true;void completeTransition(id,token);}
        else if(frame.type==="presence"&&received&&Number.isSafeInteger(frame.count)&&frame.count>=0){status("Подключено",true);}
        else throw Error("unsupported frame");
      }catch{try{ws.close(4009,"resync");}catch{}}
    };
    ws.onerror=()=>{if(socket===ws)status("Восстанавливаем соединение…");};
    ws.onclose=event=>{
      if(socket!==ws||!alive(token,id))return;socket=undefined;connected=false;if(actionsEnabled())actions.syncVisible([],false);syncVisible();window.clearTimeout(handshakeTimer);
      if(event.code===4003){loseAuth();return;}if(event.code===4004){loseChannel(id);return;}
      if(event.code===4009){status("Обновляем историю после разрыва…");window.clearTimeout(reconnectTimer);reconnectTimer=window.setTimeout(()=>{if(alive(token,id))void snapshot();},500);return;}
      scheduleReconnect(event.code===4001?100:undefined);
    };
  }
  function scheduleReconnect(override?:number){
    if(!channel||!ready||socket)return;window.clearTimeout(reconnectTimer);if(!navigator.onLine){status("Нет сети. Черновик доступен.");return;}
    const id=channel.id,token=generation;status("Восстанавливаем соединение…");const delay=override??Math.min(15_000,500*2**Math.min(reconnectAttempts++,5))+Math.floor(Math.random()*250);
    reconnectTimer=window.setTimeout(async()=>{
      if(!alive(token,id)||socket||!navigator.onLine)return;
      try{const fresh=await options.verifySession();if(alive(token,id)){identity=fresh;attachmentRejected=false;imageRejected=false;updateAttachmentCapability(fresh.capabilities.includes(ATTACHMENT_CAPABILITY),fresh.capabilities.includes(IMAGE_CAPABILITY));connect();}}
      catch(e){if(alive(token,id)&&!backendFailure(e,id))scheduleReconnect();}
    },delay);scheduleReplay();
  }
  function scheduleReplay(){if(replayTimer||replayBusy||socket||!channel||!navigator.onLine||!ready)return;replayTimer=window.setTimeout(()=>{replayTimer=0;void replay();},1200);}
  async function replay(){
    if(!channel||socket||replayBusy||!ready||!navigator.onLine)return;const id=channel.id,token=generation,current=new AbortController();replayBusy=true;replayController=current;
    try{
      for(let page=0;page<4;page++){
        const result=await request<EventPage>(`${path(id)}/events?after=${cursor}&limit=100`,"GET",undefined,current.signal);if(!alive(token,id)||socket||current.signal.aborted)return;accept(result,id);if(!result.more)break;
      }
      if(alive(token,id)){status("Восстанавливаем связь с чатом…");void flushPending();}
    }catch(e){if(alive(token,id)&&!current.signal.aborted){if(backendFailure(e,id))return;if(e instanceof MessengerError&&e.status===409){await snapshot();return;}}}
    finally{if(replayController===current){replayController=undefined;replayBusy=false;if(alive(token,id))scheduleReplay();}}
  }
  function queueSend(body:JSONContent,text:string,files:readonly File[],group=true){if(!channel||!ready)return false;if(channelMentionKinds(body).length&&(!navigator.onLine||!channelMentionBodyAllowed(body,channelMentionContext(identity,channel,generation,ready&&navigator.onLine,mainReference))))return false;const ok=enqueueDelivery(channel.id,body,text,mainReference,undefined,files,group);if(ok){mainReference=undefined;composer?.setReference();}return ok;}
  function enqueueDelivery(id:string,body:JSONContent,text:string,reference?:MessageReferenceInput,threadRootId?:string,files:readonly File[]=[],group=true){if(group||files.length<=1)return enqueue(id,body,text,reference,threadRootId,files);if(!uploadCapability||attachmentFilesError(files,false)||!pendingAttachmentFits(pending.values(),files)||!attachmentAudienceCurrent(channel,options.channels().find(c=>c.id===id))||files.some(isPresentedImage)&&!imageUploadCapability||!identity||!options.channels().some(c=>c.id===id&&c.member)||[...pending.values()].reduce((n,list)=>n+list.length,0)+files.length>50){note("Не удалось поставить все вложения в очередь.");return false;}for(const [index,file] of files.entries())enqueue(id,index?EMPTY_MESSAGE:body,index?"":text,index?undefined:reference,threadRootId,[file],true);void flushPending();return true;}
  function enqueue(id:string,body:JSONContent,text:string,reference?:MessageReferenceInput,threadRootId?:string,files:readonly File[]=[],deferSend=false){
    if(files.length&&(!uploadCapability||attachmentFilesError(files)||!pendingAttachmentFits(pending.values(),files)||!attachmentAudienceCurrent(channel,options.channels().find(c=>c.id===id))||files.some(isPresentedImage)&&!imageUploadCapability)){note("Вложения недоступны или превышен допустимый размер.");return false;}
    if(!identity||!options.channels().some(c=>c.id===id&&c.member))return false;
    if([...pending.values()].reduce((n,list)=>n+list.length,0)>=50){note("Слишком много ожидающих сообщений.");return false;}
    const item:Pending={clientMessageId:crypto.randomUUID(),channelId:id,authorId:identity.accountId,createdAt:new Date().toISOString(),body:structuredClone(body),plainText:text,status:navigator.onLine&&!deferSend?"pending":"queued",attempts:0,retryable:true,reference,threadRootId,files:files.length?[...files]:undefined,attachmentAuthority:files.length?structuredClone(channel):undefined};putPending(item);if(channel?.id===id){if(tailDetached&&!threadRootId)void snapshot();else render(!threadRootId);}if(navigator.onLine&&!deferSend)void transmit(id,item.clientMessageId);return true;
  }
  async function transmit(id:string,clientID:string){
    const item=outgoing(id).find(p=>p.clientMessageId===clientID),currentController=sendController,key=ownerKey;if(!identity||!item||inFlight.has(clientID)||!item.retryable||item.files?.length&&(!uploadCapability||item.files.some(isPresentedImage)&&!imageUploadCapability))return;
    if(item.files?.length&&!attachmentAudienceCurrent(item.attachmentAuthority,options.channels().find(c=>c.id===id))){removePending(id,clientID);if(channel?.id===id)render();return;}
    if(channelMentionKinds(item.body).length&&(!navigator.onLine||!channelMentionBodyAllowed(item.body,channelMentionContext(identity,options.channels().find(c=>c.id===id),generation,true,item.reference)))){putPending({...item,status:"failed",retryable:false,error:"Special mention unavailable"});if(channel?.id===id)render();return;}
    if(!navigator.onLine){putPending({...item,status:"queued"});if(channel?.id===id)render();return;}
    putPending({...item,status:"pending",attempts:item.attempts+1,error:undefined});if(channel?.id===id)render();
    const attempt=new AbortController(),abort=()=>attempt.abort();inFlight.set(clientID,{channelId:id,controller:attempt});currentController.signal.addEventListener("abort",abort,{once:true});if(currentController.signal.aborted)abort();const timeout=window.setTimeout(abort,20_000);
    try{
      const attemptSignal=attempt.signal;
      const input={clientMessageId:clientID,schemaVersion:1 as const,body:item.body,reference:item.reference,threadRootId:item.threadRootId};const payload=item.files?.length?attachmentForm(input,item.files):input;const result=await request<MessageResult>(`${path(id)}/messages`,"POST",payload,attemptSignal,item.attachmentAuthority?.version);
      if(currentController!==sendController||ownerKey!==key||!outgoing(id).some(p=>p.clientMessageId===clientID))return;
      if(!validMessage(result?.message,id)||result.message.clientMessageId!==clientID||result.message.authorId!==identity?.accountId)throw Error("Не получено подтверждение сообщения");
      removePending(id,clientID);if(result.message.threadRootId)options.onDiscussionChanged?.();if(channel?.id===id&&result.message.threadRootId){thread.apply([result.message]);thread.renderPending();void actions.refreshContext([result.message.threadRootId]);}else if(channel?.id===id&&!tailDetached&&!removedIDs.has(result.message.id)){messages=mergeMessages(messages,[result.message]);if(messages.length>HISTORY_LIMIT){messages=messages.slice(-HISTORY_LIMIT);more=true;before=messages[0]?.messageSeq;}render(timeline.nearBottom());}
      // Do not advance event cursor from POST response: intervening messages
      // belong to the independently replayed WS/HTTP stream.
    }catch(e){
      if(currentController!==sendController||ownerKey!==key||!outgoing(id).some(p=>p.clientMessageId===clientID)||item.files?.length&&(!uploadCapability||item.files.some(isPresentedImage)&&!imageUploadCapability))return;if(item.files?.length&&e instanceof MessengerError&&e.status===409&&e.code==="attachment-audience-changed"){removePending(id,clientID);if(channel?.id===id){render();note("Доступ к каналу изменился. Выберите вложения заново.");}return;}if(item.files?.length&&e instanceof MessengerError&&e.status===503&&e.code.includes("disabled")){if(e.code.includes("image")){imageRejected=true;updateAttachmentCapability(uploadCapability,false);note("Отображение изображений отключено на сервере.");}else{attachmentRejected=true;imageRejected=true;updateAttachmentCapability(false,false);note("Загрузка вложений отключена на сервере.");}return;}if(item.reference||item.threadRootId){if(e instanceof MessengerError&&e.status===401){loseAuth();return;}}else if(backendFailure(e,id))return;
      const retryable=transient(e)&&!channelMentionKinds(item.body).length;const queued=!navigator.onLine&&retryable;let error=e instanceof MessengerError&&e.status===400?"Сервер отклонил формат, тег или эмодзи.":e instanceof MessengerError&&e.status===409?"Идентификатор сообщения уже связан с другой отправкой.":"Подтверждение не получено. Повторная отправка использует тот же идентификатор.";
      if(item.files?.length&&e instanceof MessengerError){if(e.status===413)error="Файлы превышают допустимый размер или количество.";else if(e.status===429)error="Слишком много загрузок. Повторите позже"+(e.retryAfterSeconds?" через "+e.retryAfterSeconds+" с":"")+".";else if(e.status===507)error="На сервере недостаточно места или исчерпана квота вложений.";else if(e.status===400)error="Сервер отклонил файл или его имя.";else if(e.status===503)error="Загрузка вложений временно недоступна.";}
      putPending({...item,attempts:item.attempts+1,status:queued?"queued":"failed",retryable,error});if(channel?.id===id)render();
    }finally{window.clearTimeout(timeout);currentController.signal.removeEventListener("abort",abort);if(inFlight.get(clientID)?.controller===attempt)inFlight.delete(clientID);}
  }
  async function flushPending(){
    if(flushing||!identity||!navigator.onLine)return;flushing=true;const key=ownerKey,ctrl=sendController;
    try{for(const [id,list] of pending)for(const item of list){if(ctrl!==sendController||key!==ownerKey||!navigator.onLine)return;if(item.status==="queued"&&item.retryable)await transmit(id,item.clientMessageId);}}
    finally{if(ctrl===sendController)flushing=false;}
  }
  function online(){if(channel&&ready){timeline.refreshRows();thread.refreshRows();}if(channel&&ready&&!socket){window.clearTimeout(reconnectTimer);connect();}void flushPending();}
  function offline(){abortDownloads();if(channel){clearTransport();status("Нет сети. Отправим после подключения.");}}
  window.addEventListener("online",online);window.addEventListener("offline",offline);
  function refreshMessagePresence(){for(const row of host.querySelectorAll<HTMLElement>(".messenger-message-row[data-author-id]")){const avatar=row.querySelector<HTMLElement>(".messenger-message-avatar"),meta=row.querySelector<HTMLElement>(".messenger-message-meta");if(avatar&&meta&&!meta.classList.contains("messenger-message-grouped"))paintMessagePresence(avatar,meta,channel&&identity?options.messagePresence?.(Number(row.dataset.authorId),channel,identity):undefined);}}
 return {setChannel,openThread:(root:string)=>thread.open(root),refreshDiscussionContext:(cid:string,root:string)=>{if(channel?.id===cid)actions.refreshContext([root]);},refreshMessagePresence,savePanelAttachment:saveAttachment,openMessageLink:jumpByID,clear,prune,closeThread:()=>thread.close(),mountPinPanel:(entry:PinPanelEntry)=>{if(actionsEnabled())return actions.mountPinPanel(entry);if(entry.current()){const status=document.createElement("p");status.setAttribute("role","status");status.className="messenger-action-description";status.textContent="Закреплённые сообщения пока недоступны.";entry.host.replaceChildren(status);return ()=>status.remove();}return ()=>{};},showPins:(entry?:PinDialogEntry)=>{if(actionsEnabled())void actions.showPins(entry);else if(entry?.current())entry.unavailable();},focusSearch:()=>{if(!searchButton.hidden&&channel){interactions.openSearch(searchButton);return true;}return false;},hasUnsent(){return drafts.size>0||pending.size>0||thread.hasDrafts();},refreshPeople(){if(channel)void loadPeople(channel.id,generation);},destroy(){clear();actionObserver.disconnect();actions.destroy();gallery.destroy();thread.destroy();timeline.destroy();window.removeEventListener("online",online);window.removeEventListener("offline",offline);host.replaceChildren();}};
}
