import type {MessageInput,Pending} from "./message-model.js";
import {sameChannelAuthority,type Channel} from "./model.js";

export const ATTACHMENT_CAPABILITY="message-attachments-v1",IMAGE_CAPABILITY="message-images-v1";
export const MAX_ATTACHMENTS=4,MAX_ATTACHMENT_BYTES=5*1024*1024,MAX_MESSAGE_ATTACHMENT_BYTES=8*1024*1024;
export type MessageAttachment={id:string;filename:string;size:number;contentType:string;presentation?:"image"};
const uuid=/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
const contentTypes=new Set(["application/octet-stream","application/pdf","image/png","image/jpeg","image/gif","image/webp","text/plain","audio/mpeg","audio/ogg","audio/wav","video/mp4","video/webm"]);
const imageOriginals=new WeakMap<File,File>();
export function markCanonicalImage(file:File,original:File){imageOriginals.set(file,original);return file;}
export function originalAttachment(file:File){return imageOriginals.get(file)??file;}
export function isPresentedImage(file:File){return imageOriginals.has(file);}
const reserved=/^(?:CON|PRN|AUX|NUL|COM[1-9¹²³]|LPT[1-9¹²³])$/u;
export function validAttachmentFilename(name:unknown):name is string{
 return typeof name==="string"&&name.length>0&&new TextEncoder().encode(name).length<=192&&!/[\uD800-\uDFFF]/u.test(name)&&name.trim()===name&&!name.endsWith(".")&&!/[\/\\:\u0000<>|?*"\p{Cc}\p{Cf}]/u.test(name)&&!reserved.test(name.split(".")[0].trim().toUpperCase());
}
export function validAttachments(value:unknown):value is MessageAttachment[]|undefined{
 if(value===undefined)return true;
 if(!Array.isArray(value)||value.length>MAX_ATTACHMENTS)return false;
 const seen=new Set<string>();let total=0;
 for(const a of value){
  if(!a||typeof a!=="object"||typeof a.id!=="string"||!uuid.test(a.id)||seen.has(a.id)||!validAttachmentFilename(a.filename)||!Number.isSafeInteger(a.size)||a.size<1||a.size>MAX_ATTACHMENT_BYTES||!contentTypes.has(a.contentType)||a.presentation!==undefined&&(a.presentation!=="image"||!["image/png","image/jpeg"].includes(a.contentType)))return false;
  seen.add(a.id);total+=a.size;if(total>MAX_MESSAGE_ATTACHMENT_BYTES)return false;
 }
 return true;
}
export function attachmentFilesError(files:readonly File[],grouped=true):string|undefined{
 if(files.length>MAX_ATTACHMENTS)return "Можно прикрепить не более 4 файлов.";
 let total=0;
 for(const f of files){
  if(!(f instanceof File)||!validAttachmentFilename(f.name)||f.size<=0)return "Пустой файл или недопустимое имя файла.";
  if(f.size>MAX_ATTACHMENT_BYTES)return "Каждый файл должен быть не больше 5 МБ.";
  total+=f.size;if(grouped&&total>MAX_MESSAGE_ATTACHMENT_BYTES)return "Все файлы сообщения должны занимать не больше 8 МБ.";
 }
}
// Attachment bytes are memory-only and may only be resent against the exact
// selected current audience. No detached or changed-version retries.
export const MAX_PENDING_ATTACHMENT_BYTES=16*1024*1024;
export function pendingAttachmentFits(items:Iterable<readonly Pending[]>,files:readonly File[]){const retained=(f:File)=>f.size+(originalAttachment(f)===f?0:originalAttachment(f).size);let total=files.reduce((n,f)=>n+retained(f),0);for(const list of items)for(const p of list)for(const f of p.files??[])total+=retained(f);return total<=MAX_PENDING_ATTACHMENT_BYTES;}
export function attachmentAudienceCurrent(saved:Channel|undefined,current:Channel|undefined){return !!saved&&!!current&&sameChannelAuthority(saved,current);}
export function attachmentForm(message:MessageInput,files:readonly File[]):FormData{
 if(!files.length||attachmentFilesError(files))throw Error("invalid-attachment-files");
 const form=new FormData();form.append("message",JSON.stringify(message));
 // Ordered File objects and the immutable bytes/metadata are retained for
 // exact retries. No upload request is made during local selection.
 for(const file of files)form.append(isPresentedImage(file)?"images":"files",file,file.name);
 return form;
}
export function attachmentSizeLabel(size:number):string{
 if(size>=1024*1024)return new Intl.NumberFormat("ru-RU",{maximumFractionDigits:1}).format(size/(1024*1024))+" МБ";
 if(size>=1024)return new Intl.NumberFormat("ru-RU",{maximumFractionDigits:1}).format(size/1024)+" КБ";
 return size+" Б";
}
export function attachmentSummary(attachments:readonly MessageAttachment[]|undefined):string{
 return attachments?.map(a=>a.filename+" · "+attachmentSizeLabel(a.size)).join(" · ")??"";
}
export function appendAttachmentList(host:HTMLElement,items:readonly (MessageAttachment|File)[],download?:(attachment:MessageAttachment,button:HTMLButtonElement)=>void){
 if(!items.length)return;
 const list=document.createElement("div");list.className="messenger-attachments";list.setAttribute("aria-label","Вложения");
 for(const item of items){
  const confirmed="id" in item;
  const row=confirmed&&download?document.createElement("button"):document.createElement("div");row.className="messenger-attachment";
  const name=confirmed?item.filename:item.name,icon=document.createElement("span"),text=document.createElement("span"),size=document.createElement("small");
  icon.className="messenger-attachment-icon";icon.setAttribute("aria-hidden","true");icon.textContent="📎";
  text.className="messenger-attachment-filename";text.textContent=name;size.textContent=attachmentSizeLabel(item.size);row.append(icon,text,size);
  if(row instanceof HTMLButtonElement&&confirmed&&download){row.type="button";row.title="Скачать "+name;row.setAttribute("aria-label","Скачать "+name+", "+size.textContent);row.addEventListener("click",()=>download(item,row));}
  list.append(row);
 }
 host.append(list);
}
