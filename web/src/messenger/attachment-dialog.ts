import { withIcon } from "../ui-icon.js";
import {attachmentFilesError,attachmentSizeLabel,markCanonicalImage,originalAttachment,MAX_ATTACHMENT_BYTES,MAX_ATTACHMENTS} from "./attachment-model.js";

type ImageHeader={type:"image/png"|"image/jpeg";width:number;height:number};
const MAX_SOURCE_DIMENSION=8192,MAX_SOURCE_PIXELS=16_000_000,MAX_DIMENSION=2048,MAX_PIXELS=4_000_000;
export function imageHeader(bytes:Uint8Array):ImageHeader|undefined{
 const view=new DataView(bytes.buffer,bytes.byteOffset,bytes.byteLength);
 if(bytes.length>=24&&[137,80,78,71,13,10,26,10].every((v,i)=>bytes[i]===v)&&view.getUint32(8)===13&&view.getUint32(12)===0x49484452)return {type:"image/png",width:view.getUint32(16),height:view.getUint32(20)};
 if(bytes.length<4||bytes[0]!==255||bytes[1]!==216)return;
 let at=2;
 while(at+4<=bytes.length){
  if(bytes[at++]!==255)return;while(at<bytes.length&&bytes[at]===255)at++;const marker=bytes[at++];
  if(marker===0xda||marker===0xd9)return;if(marker===0xd8||marker===0x01||marker>=0xd0&&marker<=0xd7)continue;
  if(at+2>bytes.length)return;const length=view.getUint16(at);if(length<2||at+length>bytes.length)return;
  if([0xc0,0xc1,0xc2,0xc3,0xc5,0xc6,0xc7,0xc9,0xca,0xcb,0xcd,0xce,0xcf].includes(marker)&&length>=8)return {type:"image/jpeg",height:view.getUint16(at+3),width:view.getUint16(at+5)};
  at+=length;
 }
}
export function imageDimensions(header:ImageHeader):{width:number;height:number}|undefined{
 if(!header.width||!header.height||header.width>MAX_SOURCE_DIMENSION||header.height>MAX_SOURCE_DIMENSION||header.width*header.height>MAX_SOURCE_PIXELS)return;
 const scale=Math.min(1,MAX_DIMENSION/Math.max(header.width,header.height),Math.sqrt(MAX_PIXELS/(header.width*header.height)));
 return {width:Math.max(1,Math.floor(header.width*scale)),height:Math.max(1,Math.floor(header.height*scale))};
}
// APNG animation control must precede the first IDAT. Refuse an incomplete
// prefix before pixels rather than silently convert an animation to a still.
export function staticPNGBeforePixels(bytes:Uint8Array){const view=new DataView(bytes.buffer,bytes.byteOffset,bytes.byteLength);let at=8;while(at+8<=bytes.length){const size=view.getUint32(at),kind=view.getUint32(at+4);if(kind===0x6163544c||kind===0x6663544c)return false;if(kind===0x49444154)return true;if(size>bytes.length-at-12)return false;at+=12+size;}return false;}
function canvasBlob(canvas:HTMLCanvasElement,type:string,quality:number){return new Promise<Blob|undefined>(resolve=>canvas.toBlob(b=>resolve(b??undefined),type,quality));}
export async function compressImage(file:File):Promise<File|undefined>{
 if(file.size<1||file.size>MAX_ATTACHMENT_BYTES)return;
 // Read only a bounded header before handing bytes to the browser decoder.
 const prefix=new Uint8Array(await file.slice(0,256*1024).arrayBuffer());const header=imageHeader(prefix);if(!header||!imageDimensions(header)||header.type==="image/png"&&!staticPNGBeforePixels(prefix))return;
 let bitmap:ImageBitmap|undefined;
 try{
  // Type comes from signatures, not the uploaded MIME/extension. Never
  // create a URL or mount the raw input; only the resulting raster canvas.
  bitmap=await createImageBitmap(new Blob([file],{type:header.type}),{imageOrientation:"from-image"});
  const dimensions=imageDimensions({type:header.type,width:bitmap.width,height:bitmap.height});if(!dimensions)return;
  const canvas=document.createElement("canvas");let {width,height}=dimensions;
  for(let tries=0;tries<4;tries++){
   canvas.width=width;canvas.height=height;const ctx=canvas.getContext("2d");if(!ctx)return;
   ctx.drawImage(bitmap,0,0,width,height);const blob=await canvasBlob(canvas,header.type,.82);
   if(blob?.type===header.type&&blob.size>0&&blob.size<=MAX_ATTACHMENT_BYTES){
    const extension=header.type==="image/png"?".png":".jpg";const base=file.name.replace(/\.[^.]+$/u,"");let name=base||"image";while(new TextEncoder().encode(name+extension).length>192)name=[...name].slice(0,-1).join("");
    return markCanonicalImage(new File([blob],name+extension,{type:header.type,lastModified:file.lastModified}),file);
   }
   width=Math.max(1,Math.floor(width*.75));height=Math.max(1,Math.floor(height*.75));
  }
 }catch{/* Unsupported/corrupt raster remains a raw file; never preview it. */}
 finally{bitmap?.close();}
}

export type AttachmentSelection={files:readonly File[];caption:string;group:boolean};
export function openAttachmentDialog(options:{host:HTMLElement;initial:readonly File[];canImages:boolean;hasText:boolean;onSend:(selection:AttachmentSelection)=>boolean;onClose:()=>void}){
 const dialog=document.createElement("dialog");dialog.className="messenger-attachment-dialog";dialog.setAttribute("aria-label","Отправить файлы");
 const head=document.createElement("header"),title=document.createElement("h2"),close=document.createElement("button");title.textContent="Отправить файлы";close.type="button";withIcon(close,"close");close.setAttribute("aria-label","Закрыть");close.onclick=()=>dialog.close();head.append(title,close);
 const list=document.createElement("div");list.className="messenger-attachment-preview-list";
 const input=document.createElement("input"),add=document.createElement("button");input.type="file";input.multiple=true;input.hidden=true;input.setAttribute("aria-label","Добавить файлы");add.type="button";add.className="messenger-add-attachments";add.textContent="+ Добавить файлы";add.onclick=()=>input.click();
 const caption=document.createElement("textarea");caption.placeholder=options.hasText?"Дополнить текущий текст…":"Подпись…";caption.setAttribute("aria-label","Подпись");caption.maxLength=4000;caption.rows=2;
 const group=document.createElement("input"),raw=document.createElement("input"),groupLabel=document.createElement("label"),rawLabel=document.createElement("label");group.type=raw.type="checkbox";group.checked=true;raw.checked=!options.canImages;raw.disabled=!options.canImages;groupLabel.append(group,document.createTextNode(" Сгруппировать"));rawLabel.append(raw,document.createTextNode(" Отправить как файлы"));
 const note=document.createElement("p");note.className="messenger-attachment-status";note.setAttribute("role","status");const hint=document.createElement("p");hint.className="messenger-attachment-dialog-hint";hint.textContent=options.canImages?"JPEG и PNG сжимаются; остальные форматы отправляются без изменений.":"Изображения отправляются как обычные файлы.";
 const actions=document.createElement("div"),cancel=document.createElement("button"),send=document.createElement("button");actions.className="messenger-dialog-actions";cancel.type=send.type="button";cancel.textContent="Отмена";cancel.onclick=()=>dialog.close();send.textContent="Отправить";send.disabled=true;send.className="messenger-send";actions.append(cancel,send);
 dialog.append(head,list,input,add,caption,groupLabel,rawLabel,hint,note,actions);options.host.append(dialog);
 type Entry={original:File;prepared?:File;url?:string;busy:boolean};let entries:Entry[]=[],closed=false,imagesAllowed=options.canImages;let compression:Promise<void>=Promise.resolve();
 function revoke(entry:Entry){if(entry.url){URL.revokeObjectURL(entry.url);entry.url=undefined;}}
 function selected(){return entries.map(e=>!raw.checked&&e.prepared?e.prepared:e.original);}
 function update(){
  if(closed)return;const pending=entries.some(e=>e.busy);const error=attachmentFilesError(selected(),group.checked);note.textContent=error??(pending?"Подготавливаем изображения…":"");send.disabled=!entries.length||pending||!!error;add.disabled=entries.length>=MAX_ATTACHMENTS;
  list.replaceChildren();for(const entry of entries){
   const tile=document.createElement("div");tile.className="messenger-attachment-preview-tile";if(entry.url){const img=document.createElement("img");img.src=entry.url;img.alt="Предпросмотр изображения";tile.append(img);}else{const icon=document.createElement("span");icon.className="messenger-attachment-preview-icon";icon.textContent="📎";tile.append(icon);}
   const info=document.createElement("div"),name=document.createElement("span"),size=document.createElement("small"),remove=document.createElement("button");info.className="messenger-attachment-preview-info";name.textContent=entry.original.name;name.title=entry.original.name;size.textContent=attachmentSizeLabel(!raw.checked&&entry.prepared?entry.prepared.size:entry.original.size)+(entry.busy?" · обработка":!entry.prepared&&imagesAllowed?" · как файл":"");remove.type="button";withIcon(remove,"close");remove.setAttribute("aria-label","Удалить "+entry.original.name);remove.onclick=()=>{entries=entries.filter(e=>e!==entry);revoke(entry);update();};info.append(name,size);tile.append(info,remove);list.append(tile);
  }
 }
 function addFiles(files:readonly File[]){
  if(closed)return;const originals=files.map(originalAttachment);const combined=[...entries.map(e=>e.original),...originals];const error=attachmentFilesError(combined,false);
  if(error){note.textContent=error;return;}
  for(const original of originals){
   const entry:Entry={original,busy:imagesAllowed};entries.push(entry);
   if(imagesAllowed)compression=compression.then(async()=>{if(closed||!imagesAllowed||!entries.includes(entry))return;const prepared=await compressImage(original).catch(()=>undefined);if(closed||!imagesAllowed||!entries.includes(entry))return;entry.prepared=prepared;if(prepared)entry.url=URL.createObjectURL(prepared);}).finally(()=>{entry.busy=false;if(!closed)update();});
  }
  update();
 }
 input.addEventListener("change",()=>{const files=Array.from(input.files??[]);input.value="";if(files.length)addFiles(files);});
 group.onchange=raw.onchange=()=>update();
 send.onclick=()=>{if(send.disabled||closed||!entries.length)return;const files=selected();if(attachmentFilesError(files,group.checked))return;if(options.onSend({files,caption:caption.value,group:group.checked}))dialog.close();else note.textContent="Не удалось поставить сообщение в очередь. Проверьте текст и файлы.";};
 function dispose(){if(closed)return;closed=true;for(const entry of entries)revoke(entry);entries=[];input.value="";dialog.remove();options.onClose();}
 dialog.addEventListener("close",dispose,{once:true});addFiles(options.initial);dialog.showModal();caption.focus();
 return {addFiles,close(){if(dialog.open)dialog.close();dispose();},setImagesUnavailable(){imagesAllowed=false;raw.checked=true;raw.disabled=true;for(const e of entries){revoke(e);e.prepared=undefined;e.busy=false;}update();}};
}
