import {nativeExportPlan} from "./svg-export.js";
import {PresentationScene,palette} from "./presentation.js";

// Native-only export. No DOM snapshot, network, loaded image, external font,
// SVG parsing, arbitrary metadata, browser print or third-party PDF engine.
export type RasterFormat="png"|"pdf";
export const MAX_RASTER_SIDE=4096,MAX_RASTER_BYTES=32*1024*1024;
const validDimensions=(w:number,h:number)=>Number.isInteger(w)&&Number.isInteger(h)&&w>=1&&h>=1&&w<=MAX_RASTER_SIDE&&h<=MAX_RASTER_SIDE;
const encoder=new TextEncoder();
const number=(n:number)=>{if(!Number.isFinite(n)||n<=0)throw Error("Invalid PDF page");return n.toFixed(5).replace(/0+$/,"").replace(/\.$/,"");};

// Single-page raster PDF 1.4. Only script-generated fixed syntax and native
// Canvas JPEG bytes enter the file. No user text strings, annotations, links,
// scripts, metadata, attachments, fonts or remote resources are embedded.
export function rasterPDF(width:number,height:number,jpeg:Uint8Array<ArrayBuffer>):Blob{
 if(!validDimensions(width,height)||jpeg.length<4||jpeg.length>MAX_RASTER_BYTES||jpeg[0]!==255||jpeg[1]!==216||jpeg.at(-2)!==255||jpeg.at(-1)!==217)throw Error("Invalid native JPEG");
 const ratio=Math.min(1,842/Math.max(width,height)),w=number(width*ratio),h=number(height*ratio),content=`q\n${w} 0 0 ${h} 0 0 cm\n/Im0 Do\nQ\n`;
 const chunks:Uint8Array<ArrayBuffer>[]=[],offsets=[0];let length=0;
 function put(value:string|Uint8Array<ArrayBuffer>){const bytes=typeof value==="string"?encoder.encode(value):value;chunks.push(bytes);length+=bytes.length;}
 function obj(id:number,body:string){offsets[id]=length;put(`${id} 0 obj\n${body}\nendobj\n`);}
 put("%PDF-1.4\n");put(new Uint8Array([37,226,227,207,211,10]));
 obj(1,"<< /Type /Catalog /Pages 2 0 R >>");obj(2,"<< /Type /Pages /Kids [3 0 R] /Count 1 >>");obj(3,`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 ${w} ${h}] /Resources << /XObject << /Im0 4 0 R >> >> /Contents 5 0 R >>`);
 offsets[4]=length;put(`4 0 obj\n<< /Type /XObject /Subtype /Image /Width ${width} /Height ${height} /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length ${jpeg.length} >>\nstream\n`);put(jpeg);put("\nendstream\nendobj\n");
 obj(5,`<< /Length ${encoder.encode(content).length} >>\nstream\n${content}endstream`);
 const xref=length;put("xref\n0 6\n0000000000 65535 f \n");for(const offset of offsets.slice(1))put(`${String(offset).padStart(10,"0")} 00000 n \n`);put(`trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`);
 if(length>MAX_RASTER_BYTES)throw Error("PDF exceeds export limit");return new Blob(chunks,{type:"application/pdf"});
}

// Browser Canvas only, using the exact same frame/ancestor/connector inclusion
// and extent calculation as SVG. No source pixels or arbitrary rendered DOM.
export async function exportFrameRaster(model:PresentationScene,frameId:string,format:RasterFormat):Promise<Blob>{
 if(!frameId||format!=="png"&&format!=="pdf")throw Error("Invalid frame export");const p=nativeExportPlan(model,frameId);if(!validDimensions(p.width,p.height))throw Error("Frame exceeds export limit");
 const surface=document.createElement("canvas");surface.width=p.width;surface.height=p.height;
 try{const ctx=surface.getContext("2d",{alpha:false});if(!ctx)throw Error("Native Canvas unavailable");ctx.fillStyle="#ffffff";ctx.fillRect(0,0,p.width,p.height);ctx.setTransform(p.scale,0,0,p.scale,-p.x*p.scale,-p.y*p.scale);ctx.lineWidth=2;
 for(const l of p.lines){const {from:a,to:b}=l,dx=b.x-a.x,dy=b.y-a.y,len=Math.hypot(dx,dy);ctx.strokeStyle=palette[l.line.color];ctx.beginPath();ctx.moveTo(a.x,a.y);ctx.lineTo(b.x,b.y);ctx.stroke();if(l.line.arrow&&len>0){const u=dx/len,v=dy/len;ctx.beginPath();ctx.moveTo(b.x-u*10-v*5,b.y-v*10+u*5);ctx.lineTo(b.x,b.y);ctx.lineTo(b.x-u*10+v*5,b.y-v*10-u*5);ctx.stroke();}}
 for(const o of p.objects){const style=model.style(o.id),label=style?.label??o.kind;ctx.save();ctx.translate(o.x,o.y);ctx.rotate(o.angle);if(o.kind!=="group"){ctx.fillStyle=style?palette[style.color]:o.kind==="sticky"?palette.sand:"#f4f4f7";ctx.fillRect(0,0,o.width,o.height);}ctx.lineWidth=1;ctx.strokeStyle="#444854";ctx.setLineDash(o.kind==="group"?[5,4]:[]);ctx.strokeRect(0,0,o.width,o.height);ctx.beginPath();ctx.rect(0,0,o.width,o.height);ctx.clip();ctx.fillStyle="#202328";ctx.font="12px sans-serif";ctx.textBaseline="alphabetic";label.split("\n").forEach((row,i)=>ctx.fillText(row,6,17+14*i));ctx.restore();}
 const mime=format==="png"?"image/png":"image/jpeg",blob=await new Promise<Blob>((resolve,reject)=>{const timeout=setTimeout(()=>reject(Error("Encoding timed out")),15000);try{surface.toBlob(value=>{clearTimeout(timeout);if(value)resolve(value);else reject(Error("Encoding failed"));},mime,format==="pdf"?0.9:undefined);}catch(e){clearTimeout(timeout);reject(e);}});if(blob.type!==mime||!blob.size||blob.size>MAX_RASTER_BYTES)throw Error("Frame raster exceeds export limit");return format==="png"?blob:rasterPDF(p.width,p.height,new Uint8Array(await blob.arrayBuffer()));
 }finally{surface.width=0;surface.height=0;}
}
