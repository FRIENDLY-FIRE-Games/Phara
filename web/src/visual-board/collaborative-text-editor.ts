import type * as Y from "yjs";
import type {BoardTextClient,TextView} from "./collaborative-text.js";

// Standalone selected-object plain text UI. Textarea.value and canvas label are
// literal; no HTML, rich nodes, task links or external source projections.
export function mountBoardTextEditor(host:HTMLElement,client:BoardTextClient){
 const root=document.createElement("section"),field=document.createElement("textarea"),tools=document.createElement("div"),undo=document.createElement("button"),redo=document.createElement("button"),reconnect=document.createElement("button"),status=document.createElement("output");
 root.className="visual-board-text-editor";root.setAttribute("aria-label","Collaborative board label");field.setAttribute("aria-label","Board object text");field.maxLength=1000;field.rows=4;undo.type=redo.type=reconnect.type="button";undo.textContent="Undo my edit";redo.textContent="Redo my edit";reconnect.textContent="Reconnect text";status.setAttribute("aria-live","polite");tools.append(undo,redo,reconnect);root.append(field,tools,status);host.append(root);
 let visible=false,composing=false,compositionBase="",start:Y.RelativePosition|undefined,end:Y.RelativePosition|undefined;const abort=new AbortController(),listener={signal:abort.signal};
 function remember(){if(!composing){start=client.relative(field.selectionStart);end=client.relative(field.selectionEnd);}}
 function render(v:TextView){root.hidden=!visible||v.status==="revoked";field.disabled=!visible||!v.writable;undo.disabled=!visible||!v.writable||!v.canUndo;redo.disabled=!visible||!v.writable||!v.canRedo;reconnect.disabled=!visible||v.status!=="offline";status.textContent=`${v.status} · ${v.pending} pending`;
  if(v.status==="revoked"||v.status==="conflict"){composing=false;start=end=undefined;field.value="";}else if(!composing&&field.value!==v.value){const a=client.resolve(start)??field.selectionStart,b=client.resolve(end)??field.selectionEnd;field.value=v.value;field.setSelectionRange(Math.min(a,v.value.length),Math.min(Math.max(a,b),v.value.length));remember();}}
 function applyInput(){const previous=client.snapshot().value,next=field.value;if(previous===next){remember();return;}const a=Array.from(previous),b=Array.from(next);let prefix=0,suffix=0;while(prefix<a.length&&prefix<b.length&&a[prefix]===b[prefix])prefix++;while(suffix<a.length-prefix&&suffix<b.length-prefix&&a[a.length-1-suffix]===b[b.length-1-suffix])suffix++;const offset=a.slice(0,prefix).join("").length,deleted=a.slice(prefix,a.length-suffix).join("").length,insert=b.slice(prefix,b.length-suffix).join("");if(!client.edit(offset,deleted,insert)){render(client.snapshot());status.textContent="Text change not applied";}remember();}
 field.addEventListener("compositionstart",()=>{composing=true;compositionBase=client.snapshot().value;},listener);
 field.addEventListener("compositionend",()=>{composing=false;if(compositionBase!==client.snapshot().value){render(client.snapshot());status.textContent="Text changed remotely; retry composition";}else applyInput();},listener);
 field.addEventListener("input",()=>{if(!composing)applyInput();},listener);
 for(const event of ["select","keyup","pointerup","focus"])field.addEventListener(event,remember,listener);
 field.addEventListener("keydown",e=>{if(composing||!(e.ctrlKey||e.metaKey)||e.altKey)return;const key=e.key.toLowerCase();if(key==="z"||key==="y"){e.preventDefault();if(key==="y"||e.shiftKey)client.redoOwn();else client.undoOwn();remember();}},listener);
 undo.addEventListener("click",()=>{client.undoOwn();field.focus();remember();},listener);redo.addEventListener("click",()=>{client.redoOwn();field.focus();remember();},listener);reconnect.addEventListener("click",()=>void client.connect().then(ok=>{if(ok)void client.sync();}),listener);
 const unsubscribe=client.subscribe(render);client.startPolling();render(client.snapshot());return {setVisible(value:boolean){if(value===visible)return;visible=value;render(client.snapshot());},dispose(){abort.abort();unsubscribe();root.remove();}};
}
