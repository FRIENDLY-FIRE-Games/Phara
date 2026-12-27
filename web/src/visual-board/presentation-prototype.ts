import {camera,worldToScreen,viewportBounds,type Viewport} from "./geometry.js";
import {PresentationScene,palette,drawLine,type Color} from "./presentation.js";

// Standalone synthetic editor: no production import, network, persistence,
// structural writes or collaboration. Labels are literal text only.
export function mountPresentationFixture(host:HTMLElement,initial:PresentationScene){
 let model=initial,selected:string|undefined;
 const root=document.createElement("section"),surface=document.createElement("canvas"),form=document.createElement("form"),label=document.createElement("textarea"),color=document.createElement("select"),save=document.createElement("button"),status=document.createElement("output");
 root.className="visual-board-presentation-fixture";surface.width=800;surface.height=480;surface.style.maxWidth="100%";surface.tabIndex=0;surface.setAttribute("aria-label","Presentation board");label.setAttribute("aria-label","Object label");label.maxLength=1000;color.setAttribute("aria-label","Object color");
 for(const c of Object.keys(palette)){const option=document.createElement("option");option.textContent=c;option.value=c;color.append(option);}save.textContent="Apply presentation";status.setAttribute("aria-live","polite");form.append(label,color,save,status);root.append(surface,form);host.append(root);
 const ctx=surface.getContext("2d");if(!ctx){root.remove();throw Error("Canvas unavailable");}const c=camera(),v:Viewport={width:surface.width,height:surface.height};
 function paint(){ctx!.fillStyle="#17191d";ctx!.fillRect(0,0,v.width,v.height);for(const l of model.visibleLines(viewportBounds(c,v,16)))drawLine(ctx!,l,c,v,selected===l.line.id);
  for(const o of model.scene.visible(c,v).items){const pos=worldToScreen(c,v,o),style=model.style(o.id),w=o.width,h=o.height;ctx!.save();ctx!.translate(pos.x,pos.y);ctx!.rotate(o.angle);ctx!.fillStyle=style?palette[style.color]:palette.slate;if(o.kind!=="text")ctx!.fillRect(0,0,w,h);ctx!.strokeStyle=selected===o.id?"#ff914d":"#9da5b3";ctx!.lineWidth=selected===o.id?3:1;ctx!.strokeRect(0,0,w,h);ctx!.beginPath();ctx!.rect(0,0,w,h);ctx!.clip();ctx!.fillStyle=o.kind==="text"?palette[style?.color??"slate"]:"#202328";ctx!.font="14px system-ui";ctx!.textBaseline="top";for(const [i,line] of (style?.label??"").split("\n").slice(0,Math.floor(h/16)).entries())ctx!.fillText(line,5,4+i*16,Math.max(1,w-10));ctx!.restore();}
 }
 function select(id:string|undefined){selected=id;const style=id?model.style(id):undefined,line=model.lines.find(l=>l.line.id===id);label.value=style?.label??"";color.value=style?.color??line?.line.color??"slate";label.disabled=!style;color.disabled=save.disabled=!style&&!line;status.textContent=id?"Selected":"No selection";paint();}
 surface.addEventListener("click",e=>{const r=surface.getBoundingClientRect();select(model.hit(c,v,{x:(e.clientX-r.left)*v.width/r.width,y:(e.clientY-r.top)*v.height/r.height}));});
 form.addEventListener("submit",e=>{e.preventDefault();if(!selected)return;try{const style=model.style(selected),line=model.lines.find(l=>l.line.id===selected);if(style)model=model.withLabel({objectId:selected,label:label.value,color:color.value as Color});else if(line)model=model.withLine({...line.line,color:color.value as Color});else return;status.textContent="Applied";paint();}catch{status.textContent="Invalid presentation";}});
 select(undefined);return {snapshot:()=>({selected,data:model.data}),reflow:(objects:Parameters<PresentationScene["reflow"]>[0])=>{model=model.reflow(objects);paint();},dispose:()=>root.remove()};
}
