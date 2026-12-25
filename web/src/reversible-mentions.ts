import { Extension } from "@tiptap/core";
import { Plugin, PluginKey, TextSelection } from "@tiptap/pm/state";
import type { Node as PMNode } from "@tiptap/pm/model";
import type { EditorView } from "@tiptap/pm/view";

// A revealed tag is intentionally editor-local, never a document attribute or
// shared Yjs state. Its exact old atom is retained until that literal changes.
type Literal = {from:number; to:number; text:string; node?:PMNode};
type State = {revealed?:Literal; pending:Map<number,Literal>};
type Change = {reveal?:Literal|null; request?:[number,Literal]; finish?:number};
export type MentionTyping = {
  literal(node:PMNode):string|undefined;
  resolve(view:EditorView, literal:string):Promise<PMNode|undefined>;
};
const key = new PluginKey<State>("pharaReversibleMentions");
const textAt=(doc:PMNode, range:Literal)=>doc.textBetween(range.from,range.to,"\n","\uFFFC");
function matches(doc:PMNode, range:Literal) { return range.from>=0&&range.to<=doc.content.size&&textAt(doc,range)===range.text; }

export function reversibleMentionPlugin(typing:MentionTyping) {
  let sequence=0, dead=false;
  function literalBefore(view:EditorView) {
    const {selection,schema}=view.state, {$from}=selection;
    if (!view.editable||view.composing||!selection.empty||!$from.parent.isTextblock||$from.parent.type.spec.code||
        (view.state.storedMarks??$from.marks()).some(mark=>mark.type===schema.marks.code)) return;
    const text=$from.parent.textBetween(0,$from.parentOffset,"\n","\uFFFC");
    const token=/(?:^|[\s(\[{])(@[a-z0-9][a-z0-9._-]{0,31}|#[a-z][a-z0-9]{0,15}-[1-9][0-9]*)$/i.exec(text)?.[1];
    if(token) return {from:selection.from-token.length,to:selection.from,text:token};
  }
  function backspace(view:EditorView) {
    const {state}=view, {selection}=state;
    if (!view.editable||view.composing) return false;
    const prior=key.getState(state)?.revealed;
    if(prior&&selection.empty&&selection.from===prior.to&&matches(state.doc,prior)) {
      view.dispatch(state.tr.delete(prior.from,prior.to).setMeta(key,{reveal:null} satisfies Change).scrollIntoView());return true;
    }
    let from=selection.from,to=selection.to,node=selection.$from.nodeAfter;
    if(selection.empty) {
      node=selection.$from.nodeBefore;to=selection.from;
      if(node?.isText&&node.text?.endsWith(" ")) {const edge=state.doc.resolve(to-1);node=edge.nodeBefore;}
      if(!node||!typing.literal(node))return false;
      from=to-node.nodeSize-(selection.$from.nodeBefore===node?0:1);
    } else if(!node||selection.to-selection.from!==node.nodeSize) return false;
    const literal=node&&typing.literal(node);if(!literal)return false;
    const revealed={from,to:from+literal.length,text:literal,node};
    const tr=state.tr.insertText(literal,from,to);tr.setSelection(TextSelection.create(tr.doc,revealed.to)).setMeta(key,{reveal:revealed} satisfies Change);
    view.dispatch(tr.scrollIntoView());return true;
  }
  function space(view:EditorView) {
    const {state}=view;
    if (!view.editable||view.composing||!state.selection.empty) return false;
    const prior=key.getState(state)?.revealed;
    if(prior?.node&&state.selection.from===prior.to&&matches(state.doc,prior)) {
      const tr=state.tr.replaceWith(prior.from,prior.to,[prior.node,state.schema.text(" ")]);
      tr.setSelection(TextSelection.create(tr.doc,prior.from+prior.node.nodeSize+1));
      view.dispatch(tr.setMeta(key,{reveal:null} satisfies Change).scrollIntoView());return true;
    }
    const literal=literalBefore(view);if(!literal)return false;
    // Insert the space immediately, so input is not blocked by network latency.
    // The pending immutable range maps through subsequent local/remote edits.
    const id=++sequence;
    view.dispatch(state.tr.insertText(" ").setMeta(key,{request:[id,literal]} satisfies Change));
    void typing.resolve(view,literal.text).then(atom=>{
      if(dead||view.isDestroyed)return;
      const range=key.getState(view.state)?.pending.get(id);if(!range)return;
      let tr=view.state.tr.setMeta(key,{finish:id} satisfies Change);
      if(atom&&view.editable&&matches(view.state.doc,range)) tr=tr.replaceWith(range.from,range.to,atom);
      view.dispatch(tr);
    }).catch(()=>{if(!dead&&!view.isDestroyed&&key.getState(view.state)?.pending.has(id))view.dispatch(view.state.tr.setMeta(key,{finish:id} satisfies Change));});
    return true;
  }
  return new Plugin<State>({key,
    state:{init:()=>({pending:new Map()}),apply(tr,old){
      function map(range:Literal|undefined) {
        if(!range)return undefined;
        const from=tr.mapping.mapResult(range.from,1),to=tr.mapping.mapResult(range.to,-1);
        if(from.deleted||to.deleted||from.pos>to.pos)return undefined;
        const next={...range,from:from.pos,to:to.pos};return matches(tr.doc,next)?next:undefined;
      }
      const pending=new Map<number,Literal>();for(const [id,range] of old.pending){const next=map(range);if(next)pending.set(id,next);}
      const change=tr.getMeta(key) as Change|undefined;
      if(change?.request)pending.set(...change.request);
      if(change?.finish)pending.delete(change.finish);
      const revealed=change&&"reveal" in change?change.reveal??undefined:map(old.revealed);
      return {revealed,pending};
    }},
    props:{
      handleKeyDown(view,event){
        if(event.isComposing||event.altKey||event.ctrlKey||event.metaKey||event.shiftKey)return false;
        if(event.key==="Backspace")return backspace(view);
        if(event.key===" ")return space(view);
        return false;
      },
      handleDOMEvents:{beforeinput(view,event){
        if(!(event instanceof InputEvent)||event.isComposing)return false;
        const handled=event.inputType==="deleteContentBackward"?backspace(view):event.inputType==="insertText"&&event.data===" "?space(view):false;
        if(handled)event.preventDefault();return handled;
      }},
    },
    view(){return {destroy(){dead=true;}};},
  });
}

// Higher than the starter keymaps: Backspace must reveal, not delete the atom.
export const reversibleMentions = (typing:MentionTyping) => Extension.create({
  name:"pharaReversibleMentions",priority:1001,
  addProseMirrorPlugins(){return [reversibleMentionPlugin(typing)];},
});