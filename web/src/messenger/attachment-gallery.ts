import {MessengerError} from "./api.js";
import {appendAttachmentList,attachmentSizeLabel,type MessageAttachment} from "./attachment-model.js";
import {imageHeader} from "./attachment-dialog.js";
import type {Message} from "./message-model.js";

type Entry={message:Message;file:MessageAttachment;tile:HTMLButtonElement;image:HTMLImageElement;status:HTMLElement;ctrl?:AbortController;url?:string;queued:boolean;visible:boolean;attempts:number;timer?:number};
export function setupAttachmentGallery(options:{load:(channel:string,message:string,attachment:string,size:number,signal:AbortSignal)=>Promise<Blob>;active:(message:Message)=>boolean;onAuthLost:()=>void;}){
 const entries=new Map<Element,Entry>(),queue:Entry[]=[];let running=0,dead=false;
 const observer=typeof IntersectionObserver!=="undefined"?new IntersectionObserver(changes=>{for(const change of changes){const e=entries.get(change.target);if(!e)continue;e.visible=change.isIntersecting;if(e.visible&&!e.url&&!e.ctrl&&!e.timer&&e.attempts<2)enqueue(e);}},{rootMargin:"80px"}):undefined;
 function remove(e:Entry){observer?.unobserve(e.tile);entries.delete(e.tile);e.ctrl?.abort();window.clearTimeout(e.timer);if(e.url)URL.revokeObjectURL(e.url);e.image.removeAttribute("src");e.image.hidden=true;e.status.hidden=false;e.url=undefined;e.queued=false;}
 function prune(){for(const e of entries.values())if(!e.tile.isConnected||!options.active(e.message))remove(e);}
 function clear(ids?:ReadonlySet<string>){for(const e of entries.values())if(!ids||ids.has(e.message.id))remove(e);for(let i=queue.length-1;i>=0;i--)if(!entries.has(queue[i].tile))queue.splice(i,1);}
 function enqueue(e:Entry){if(dead||e.queued||e.ctrl||e.url||!e.tile.isConnected||!options.active(e.message))return;e.queued=true;queue.push(e);pump();}
 function pump(){if(dead)return;while(running<2&&queue.length){const e=queue.shift()!;e.queued=false;if(!entries.has(e.tile)||!e.visible||!e.tile.isConnected||!options.active(e.message))continue;void load(e);}}
 async function load(e:Entry){
  running++;e.attempts++;const ctrl=new AbortController();e.ctrl=ctrl;e.status.textContent="Загрузка изображения…";let timeout=window.setTimeout(()=>ctrl.abort(),30000);
  try{
   const blob=await options.load(e.message.channelId,e.message.id,e.file.id,e.file.size,ctrl.signal);
   if(ctrl.signal.aborted||dead||!entries.has(e.tile)||!e.tile.isConnected||!options.active(e.message)||blob.type!=="application/octet-stream"||blob.size!==e.file.size)return;
   const header=imageHeader(new Uint8Array(await blob.slice(0,256*1024).arrayBuffer()));
   if(!header||header.type!==e.file.contentType||!header.width||!header.height||header.width>2048||header.height>2048||header.width*header.height>4_000_000)throw Error("invalid-canonical-image");
   if(ctrl.signal.aborted||!entries.has(e.tile)||!options.active(e.message))return;
   const url=URL.createObjectURL(new Blob([blob],{type:e.file.contentType}));e.url=url;e.image.src=url;e.image.hidden=false;e.status.hidden=true;
   e.image.onerror=()=>{if(e.url===url){URL.revokeObjectURL(url);e.url=undefined;e.image.removeAttribute("src");e.image.hidden=true;e.status.hidden=false;e.status.textContent="Изображение недоступно";}};
  }catch(error){
   if(!ctrl.signal.aborted&&entries.has(e.tile)&&options.active(e.message)){
    if(error instanceof MessengerError&&error.status===401){options.onAuthLost();return;}
    if(error instanceof MessengerError&&error.status===429&&e.attempts<2){e.status.textContent="Ожидает загрузки…";e.timer=window.setTimeout(()=>{e.timer=undefined;if(e.visible)enqueue(e);},Math.max(1000,Math.min(5000,(error.retryAfterSeconds??1)*1000)));}
    else e.status.textContent="Изображение недоступно";
   }
  }finally{window.clearTimeout(timeout);e.ctrl=undefined;running--;pump();}
 }
 function mount(host:HTMLElement,message:Message,download:(attachment:MessageAttachment,anchor:HTMLButtonElement)=>void){
  const files=message.attachments??[],images=files.filter(f=>f.presentation==="image"&&["image/png","image/jpeg"].includes(f.contentType));
  const raw=files.filter(f=>!images.includes(f));if(images.length){
   const gallery=document.createElement("div");gallery.className="messenger-image-gallery";gallery.dataset.count=String(images.length);gallery.setAttribute("aria-label","Изображения");
   for(const file of images){const tile=document.createElement("button"),img=document.createElement("img"),status=document.createElement("span"),caption=document.createElement("small");tile.type="button";tile.className="messenger-image-tile";tile.title="Скачать "+file.filename;tile.setAttribute("aria-label","Скачать "+file.filename);img.alt=file.filename;img.hidden=true;img.decoding="async";status.className="messenger-image-status";status.textContent="Изображение";caption.textContent=file.filename+" · "+attachmentSizeLabel(file.size);tile.append(img,status,caption);tile.onclick=()=>download(file,tile);gallery.append(tile);
    const entry:Entry={message,file,tile,image:img,status,queued:false,visible:false,attempts:0};entries.set(tile,entry);
    if(observer)observer.observe(tile);else queueMicrotask(()=>{entry.visible=true;enqueue(entry);});
   }host.append(gallery);
  }
  appendAttachmentList(host,raw,download);
 }
 return{mount,prune,clear,destroy(){dead=true;clear();observer?.disconnect();}};
}
