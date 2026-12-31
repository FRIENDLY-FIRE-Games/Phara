import { messageID, prefixHeights, positionAt, visibleRange, type TimelineItem } from "./message-model.js";
export type RowRenderer=(item:TimelineItem,previous?:TimelineItem)=>HTMLElement;
// Variable-height virtual feed. Keep a measured anchor when older pages are
// prepended or wrapped messages resize. Only visible + overscan rows exist.
export class MessageTimeline {
  readonly viewport=document.createElement("div");
  private top=document.createElement("div");private rows=document.createElement("div");private bottom=document.createElement("div");
  private items:TimelineItem[]=[];private keys:string[]=[];private prefix=[0];private heights=new Map<string,number>();
  private live=new Map<string,{node:HTMLElement,item:TimelineItem,previous?:TimelineItem}>();private frame=0;private observer:ResizeObserver;
  private tail=false;private dead=false;
  constructor(private renderRow:RowRenderer,private onScroll:()=>void){
    this.viewport.className="messenger-timeline";this.viewport.tabIndex=0;this.viewport.setAttribute("role","region");this.viewport.setAttribute("aria-label","История сообщений");
    this.top.className=this.bottom.className="messenger-timeline-spacer";this.top.setAttribute("aria-hidden","true");this.bottom.setAttribute("aria-hidden","true");this.rows.className="messenger-timeline-rows";this.viewport.append(this.top,this.rows,this.bottom);
    this.viewport.addEventListener("scroll",this.scrolled,{passive:true});
    this.observer=new ResizeObserver(entries=>{
      if(this.dead)return;const anchor=this.anchor();const pinned=this.tail||this.nearBottom();let changed=false;
      for(const entry of entries){const node=entry.target as HTMLElement,key=node.dataset.timelineKey;if(!key)continue;const height=entry.borderBoxSize?.[0]?.blockSize??node.getBoundingClientRect().height;if(height>0&&Math.abs((this.heights.get(key)??76)-height)>0.5){this.heights.set(key,height);changed=true;}}
      if(changed)this.rebuild();if(changed||entries.some(e=>e.target===this.viewport)){this.paint();if(pinned)this.pinBottom();else this.restore(anchor);}
    });this.observer.observe(this.viewport);
  }
  private scrolled=()=>{if(!this.nearBottom())this.tail=false;this.schedule();this.onScroll();};
  private anchor(){const index=positionAt(this.prefix,this.viewport.scrollTop);return {key:this.keys[index],offset:this.viewport.scrollTop-(this.prefix[index]??0)};}
  private restore(anchor:{key?:string;offset:number}){if(!anchor.key)return;const index=this.keys.indexOf(anchor.key);if(index>=0)this.viewport.scrollTop=Math.max(0,this.prefix[index]+anchor.offset);}
  captureAnchor(){return {...this.anchor(),pinned:this.tail||this.nearBottom()};}
  restoreAnchor(anchor:ReturnType<MessageTimeline["captureAnchor"]>){if(anchor.pinned||!anchor.key||!this.keys.includes(anchor.key))return false;this.tail=false;this.restore(anchor);this.paint();this.restore(anchor);this.schedule();return true;}
  private rebuild(){this.prefix=prefixHeights(this.keys,this.heights);}
  nearBottom(){return this.viewport.scrollHeight-this.viewport.clientHeight-this.viewport.scrollTop<80;}
  setItems(items:readonly TimelineItem[],jump=false){
    const anchor=this.anchor();const pinned=jump||this.tail||this.nearBottom();this.items=[...items];this.keys=this.items.map(messageID);
    const valid=new Set(this.keys);for(const key of this.heights.keys())if(!valid.has(key))this.heights.delete(key);this.rebuild();
    if(pinned){this.tail=true;this.viewport.scrollTop=Math.max(0,this.prefix.at(-1)!-this.viewport.clientHeight);}else this.restore(anchor);
    this.paint();if(pinned)this.pinBottom();else this.restore(anchor);this.schedule();
  }
  private schedule(){if(!this.frame&&!this.dead)this.frame=requestAnimationFrame(()=>{this.frame=0;this.paint();if(this.tail)this.pinBottom();});}
  private pinBottom(){this.viewport.scrollTop=this.viewport.scrollHeight-this.viewport.clientHeight;}
  jumpTo(id:string){const index=this.keys.indexOf(id);if(index<0)return false;this.tail=false;this.viewport.scrollTop=Math.max(0,this.prefix[index]-this.viewport.clientHeight/3);this.paint();this.schedule();return true;}
  jumpBottom(){this.tail=true;this.viewport.scrollTop=this.prefix.at(-1)!;this.paint();this.pinBottom();this.schedule();}
  // Refresh current author/mention names without rerendering thousands of rows.
  refreshRows(){for(const value of this.live.values())this.observer.unobserve(value.node);this.live.clear();this.paint();}
  clear(){this.tail=false;this.items=[];this.keys=[];this.prefix=[0];this.heights.clear();for(const value of this.live.values())this.observer.unobserve(value.node);this.live.clear();this.rows.replaceChildren();this.top.style.height=this.bottom.style.height="0px";this.viewport.scrollTop=0;}
  private paint(){
    if(this.dead)return;const {start,end}=visibleRange(this.prefix,this.viewport.scrollTop,this.viewport.clientHeight);const keep=new Set(this.keys.slice(start,end));
    for(const [key,value] of this.live)if(!keep.has(key)){this.observer.unobserve(value.node);value.node.remove();this.live.delete(key);}
    // Keyed DOM insertion avoids replacing a selected text node on every replay.
    let next:ChildNode|null=this.rows.firstChild;
    for(let i=start;i<end;i++){
      const item=this.items[i],previous=this.items[i-1],key=this.keys[i];let value=this.live.get(key);
      if(!value||value.item!==item||value.previous!==previous){if(value){this.observer.unobserve(value.node);if(next===value.node)next=value.node.nextSibling;value.node.remove();}
        const node=this.renderRow(item,previous);node.dataset.timelineKey=key;value={node,item,previous};this.live.set(key,value);this.observer.observe(node);
      }
      if(value.node!==next)this.rows.insertBefore(value.node,next);next=value.node.nextSibling;
    }
    while(next){const following=next.nextSibling;next.remove();next=following;}
    this.top.style.height=`${this.prefix[start]}px`;this.bottom.style.height=`${this.prefix.at(-1)!-this.prefix[end]}px`;
  }
  destroy(){this.dead=true;cancelAnimationFrame(this.frame);this.observer.disconnect();this.viewport.removeEventListener("scroll",this.scrolled);this.clear();this.viewport.remove();}
}
