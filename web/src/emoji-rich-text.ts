
import { Extension, type Editor } from "@tiptap/core";
import type { Node as ProseMirrorNode } from "@tiptap/pm/model";
import { Plugin, PluginKey, TextSelection } from "@tiptap/pm/state";
import { Decoration, DecorationSet } from "@tiptap/pm/view";
import { emojiImage,emojiTokens,openEmojiPicker,type EmojiAPI } from "./emoji-picker.js";

type EmojiRange={from:number;to:number;value:string};
const key=new PluginKey<EmojiRange[]>("phara-custom-emoji");
function ranges(doc:ProseMirrorNode):EmojiRange[]{
  const result:EmojiRange[]=[];
  doc.descendants((node,pos,parent)=>{
    if(!node.isText||parent?.type.name==="codeBlock"||node.marks.some(mark=>mark.type.name==="code"))return;
    for(const match of emojiTokens(node.text??"")){
      const from=pos+match.index!;result.push({from,to:from+match[0].length,value:match[0]});
    }
  });
  return result;
}

// Visual atoms without a new persistent schema: Markdown, JSON, Yjs and old
// clients retain the exact opaque shortcode. A caret inside one reveals its text.
export const CustomEmojiText=Extension.create({
  name:"pharaCustomEmojiText",
  addProseMirrorPlugins(){
    const editor=this.editor;
    return [new Plugin<EmojiRange[]>({
      key,
      state:{init:(_,state)=>ranges(state.doc),apply:(tr,previous)=>tr.docChanged?ranges(tr.doc):previous},
      props:{
        decorations(state){
          const decorations:Decoration[]=[];
          for(const range of key.getState(state)??[]){
            const {from,to,value}=range;
            const inside=(at:number)=>at>from&&at<to;
            if(editor.isEditable&&(inside(state.selection.from)||inside(state.selection.to)))continue;
            decorations.push(Decoration.inline(from,to,{class:"emoji-token-text","aria-hidden":"true"}));
            decorations.push(Decoration.widget(to,()=>{
              const span=document.createElement("span");span.className="emoji-token-widget";span.contentEditable="false";
              span.append(emojiImage(value)??document.createTextNode(value));return span;
            },{side:-1,ignoreSelection:true,key:value+":"+from}));
          }
          return DecorationSet.create(state.doc,decorations);
        },
        handleKeyDown(view,event){
          if(!editor.isEditable||event.ctrlKey||event.metaKey||event.altKey||event.shiftKey||!view.state.selection.empty)return false;
          const at=view.state.selection.from;
          const backward=event.key==="ArrowLeft"||event.key==="Backspace";
          const forward=event.key==="ArrowRight"||event.key==="Delete";
          if(!backward&&!forward)return false;
          const range=key.getState(view.state)?.find(value=>backward?value.to===at:value.from===at);
          if(!range)return false;
          const tr=view.state.tr;
          if(event.key==="Backspace"||event.key==="Delete")tr.delete(range.from,range.to);
          else tr.setSelection(TextSelection.create(tr.doc,backward?range.from:range.to));
          view.dispatch(tr.scrollIntoView());return true;
        }
      }
    })];
  }
});

export function pickEditorEmoji(editor:Editor,api:EmojiAPI,anchor?:HTMLElement){
  if(editor.isDestroyed||!editor.isEditable)return;
  let virtual:HTMLElement|undefined;
  if(!anchor){
    const rect=editor.view.coordsAtPos(editor.state.selection.from);
    virtual=document.createElement("span");virtual.className="emoji-virtual-anchor";virtual.tabIndex=-1;
    virtual.style.left=rect.left+"px";virtual.style.top=rect.top+"px";virtual.style.height=Math.max(1,rect.bottom-rect.top)+"px";
    (editor.view.dom.closest("dialog[open]")??document.body).append(virtual);anchor=virtual;
  }
  let dispose=()=>{};const destroy=()=>dispose();
  dispose=openEmojiPicker({anchor,api,onClose(focus){
    editor.off("destroy",destroy);
    virtual?.remove();if(virtual&&focus&&!editor.isDestroyed)editor.commands.focus(undefined,{scrollIntoView:false});
  },onSelect(value){
    if(!editor.isDestroyed&&editor.isEditable)editor.chain().focus().insertContent(value).run();
  }});
  editor.on("destroy",destroy);
}
