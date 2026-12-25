import { Editor, Extension, type JSONContent } from "@tiptap/core";
import { mountRichToolbar, richEditorExtensions, type RichEditorActions } from "../rich-editor.js";
import { pickEditorEmoji } from "../emoji-rich-text.js";
import { personMentionExtension, type PeopleDirectory, type PersonMentionAttrs } from "../document-person-mentions.js";
import type { PersonRef } from "../person.js";
import type { EmojiAPI } from "../emoji-picker.js";
import type { Person, Session } from "./model.js";
import { EMPTY_MESSAGE, MESSAGE_MAX, messageURL, prepareMessage } from "./message-model.js";
const toRef=(person:Person):PersonRef=>({id:person.accountId,displayName:person.displayName,handle:person.handle,avatarRevision:0});
function peopleDirectory(scope:string){
  let cache=new Map<number,PersonRef>();const listeners=new Map<number,Set<(person?:PersonRef)=>void>>();
  const publish=()=>listeners.forEach((callbacks,id)=>callbacks.forEach(callback=>callback(cache.get(id))));
  return {scope,async search(q:string){const query=q.trim().toLowerCase().replace(/^@/,"");return [...cache.values()].filter(p=>!query||`${p.displayName} ${p.handle}`.toLowerCase().includes(query)).slice(0,30);},
    remember(person:PersonRef){cache.set(person.id,person);listeners.get(person.id)?.forEach(callback=>callback(person));},
    observe(attrs:PersonMentionAttrs,listener:(person?:PersonRef)=>void){const callback=(person?:PersonRef)=>listener(attrs.serverScope===scope?person:undefined);const set=listeners.get(attrs.accountId)??new Set();set.add(callback);listeners.set(attrs.accountId,set);callback(cache.get(attrs.accountId));return()=>{set.delete(callback);if(!set.size)listeners.delete(attrs.accountId);};},
    reset(people:ReadonlyMap<number,Person>){cache=new Map([...people.values()].map(p=>[p.accountId,toRef(p)]));publish();},destroy(){cache.clear();listeners.clear();}
  } satisfies PeopleDirectory&{reset(people:ReadonlyMap<number,Person>):void};
}
export function setupMessageComposer(options:{host:HTMLElement;session:Session;emojiAPI:EmojiAPI;draft?:JSONContent;people:ReadonlyMap<number,Person>;onDraft:(value:JSONContent|undefined)=>void;onSend:(body:JSONContent,text:string)=>boolean}){
  const {host,session}=options;const toolbar=document.createElement("div"),surface=document.createElement("div"),actionsBar=document.createElement("div");
  toolbar.className="messenger-compose-toolbar";toolbar.setAttribute("aria-label","Форматирование сообщения");surface.className="messenger-compose-surface compact-rich-content";actionsBar.className="messenger-compose-actions";
  host.classList.add("messenger-composer");host.replaceChildren(toolbar,surface,actionsBar);
  const enterLabel=document.createElement("label"),enter=document.createElement("input");enter.type="checkbox";enter.checked=true;enterLabel.className="messenger-enter-pref";enterLabel.append(enter,document.createTextNode("Enter отправляет"));
  const enterKey=`phara:messenger:enter:${session.serverScope}:${session.accountId}`;try{enter.checked=localStorage.getItem(enterKey)!=="false";}catch{}enter.addEventListener("change",()=>{try{localStorage.setItem(enterKey,String(enter.checked));}catch{}});
  const count=document.createElement("span");count.className="messenger-compose-count";const status=document.createElement("span");status.className="messenger-compose-warning";status.setAttribute("role","status");
  const send=document.createElement("button");send.type="button";send.className="messenger-send";send.textContent="Отправить";send.title="Отправить сообщение · Ctrl+Enter";actionsBar.append(enterLabel,count,status,send);
  const directory=peopleDirectory(session.serverScope);directory.reset(options.people);
  let dead=false,enabled=false,suppress=false,editor:Editor,toolbarBinding:ReturnType<typeof mountRichToolbar>|undefined,linkDialog:HTMLDialogElement|undefined;
  let composing=false,compositionKey=false,compositionEnded=Number.NEGATIVE_INFINITY;
  const compositionStart=()=>{composing=true;};const compositionEnd=()=>{composing=false;compositionEnded=performance.now();};
  const compositionKeyDown=(event:KeyboardEvent)=>{compositionKey=event.isComposing||event.keyCode===229;queueMicrotask(()=>{compositionKey=false;});};
  const isComposing=()=>composing||compositionKey||editor.view.composing||performance.now()-compositionEnded<60;
  function update(){if(dead||!editor)return;const body=editor.getJSON();editor.view.dom.dataset.empty=String(editor.isEmpty);const result=prepareMessage(body,session.serverScope);count.textContent=`${result.length} / ${MESSAGE_MAX}`;status.textContent=result.valid||!result.text.trim()?"":result.error??"Сообщение некорректно";send.disabled=!enabled||!result.valid;if(!suppress)options.onDraft(editor.isEmpty?undefined:body);}
  function submit(){if(!enabled||dead||isComposing())return false;const prepared=prepareMessage(editor.getJSON(),session.serverScope);if(!prepared.valid){update();return true;}if(!options.onSend(prepared.body,prepared.text))return true;suppress=true;editor.commands.setContent(EMPTY_MESSAGE,{emitUpdate:false});suppress=false;options.onDraft(undefined);update();editor.commands.focus();return true;}
  function openLink(){
    if(!enabled||dead||linkDialog?.open)return;
    const dialog=document.createElement("dialog");linkDialog=dialog;dialog.className="messenger-link-dialog";dialog.setAttribute("aria-label","Ссылка");const form=document.createElement("form"),label=document.createElement("label"),input=document.createElement("input");input.type="url";input.placeholder="https://…";input.required=true;label.append(document.createTextNode("Адрес ссылки"),input);
    input.value=editor.getAttributes("link").href??"";const start=editor.state.selection.from,end=editor.state.selection.to;const note=document.createElement("p");note.setAttribute("role","status");const buttons=document.createElement("div");buttons.className="messenger-dialog-actions";
    const cancel=document.createElement("button");cancel.type="button";cancel.textContent="Отмена";cancel.onclick=()=>dialog.close();const remove=document.createElement("button");remove.type="button";remove.textContent="Удалить ссылку";remove.hidden=!editor.isActive("link");remove.onclick=()=>{dialog.close();if(!dead&&enabled)editor.chain().focus().setTextSelection({from:start,to:end}).extendMarkRange("link").unsetLink().run();};const confirm=document.createElement("button");confirm.type="submit";confirm.textContent="Вставить";buttons.append(cancel,remove,confirm);form.append(label,note,buttons);dialog.append(form);host.append(dialog);
    form.addEventListener("submit",e=>{e.preventDefault();const href=messageURL(input.value.trim());if(!href){note.textContent="Используйте обычный адрес HTTP или HTTPS.";return;}dialog.close();if(dead||!enabled)return;const chain=editor.chain().focus().setTextSelection({from:start,to:end});if(start===end&&!editor.isActive("link"))chain.insertContent({type:"text",text:href,marks:[{type:"link",attrs:{href}}]}).run();else chain.extendMarkRange("link").setLink({href}).run();});
    dialog.addEventListener("close",()=>{dialog.remove();if(linkDialog===dialog)linkDialog=undefined;},{once:true});dialog.showModal();input.focus();
  }
  const editorActions:RichEditorActions={openLink,mentionPerson:e=>{const {$from}=e.state.selection,previous=$from.parent.textBetween(0,$from.parentOffset,"\n","\uFFFC");e.chain().focus().insertContent((previous&&!/[\s(\[{]$/.test(previous)?" ":"")+"@").run();},pickEmoji:(e,anchor)=>pickEditorEmoji(e,options.emojiAPI,anchor)};
  const sendShortcut=Extension.create({name:"messengerSendShortcut",priority:900,addKeyboardShortcuts(){return {"Mod-Enter":()=>submit(),Enter:()=>{
    if(!enter.checked||isComposing()||editor.isActive("codeBlock")||editor.isActive("listItem"))return false;return submit();
  }};}});
  editor=new Editor({element:surface,editable:false,extensions:richEditorExtensions({profile:"message",actions:editorActions,linkAllowed:url=>!!messageURL(url),extra:[personMentionExtension(directory),sendShortcut]}),content:options.draft??EMPTY_MESSAGE,editorProps:{attributes:{class:"compact-prosemirror messenger-message-editor",role:"textbox","aria-label":"Сообщение","aria-multiline":"true","data-placeholder":"Написать сообщение…"}},onUpdate:()=>update()});
  editor.view.dom.addEventListener("compositionstart",compositionStart,true);editor.view.dom.addEventListener("compositionend",compositionEnd,true);editor.view.dom.addEventListener("keydown",compositionKeyDown,true);
  toolbarBinding=mountRichToolbar(toolbar,()=>editor,{profile:"message",actions:editorActions});send.addEventListener("click",()=>submit());update();
  return {setEnabled(value:boolean){enabled=value;editor.setEditable(value,false);toolbarBinding?.refresh();update();},setPeople(people:ReadonlyMap<number,Person>){directory.reset(people);},restore(body:JSONContent){if(dead)return;suppress=true;editor.commands.setContent(body,{emitUpdate:false});suppress=false;update();editor.commands.focus();},empty(){return editor.isEmpty;},focus(){editor.commands.focus();},destroy(){if(dead)return;dead=true;linkDialog?.close();toolbarBinding?.destroy();editor.view.dom.removeEventListener("compositionstart",compositionStart,true);editor.view.dom.removeEventListener("compositionend",compositionEnd,true);editor.view.dom.removeEventListener("keydown",compositionKeyDown,true);editor.destroy();host.replaceChildren();}};
}
