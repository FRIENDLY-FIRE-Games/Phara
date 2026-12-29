import {type Scope} from "./structural-client.js";
export type Policy={spaceId:number;revision:number;enabled:boolean;allowView:boolean;allowComment:boolean;allowEdit:boolean;allowCrossSpaceReferences:boolean};
export type PolicyTransport=(scope:Scope,body:Record<string,unknown>|undefined,signal:AbortSignal)=>Promise<unknown>;
function parse(raw:unknown,scope:Scope):Policy{if(!raw||typeof raw!=="object")throw Error("policy");const p=raw as Policy;if(p.spaceId!==scope.spaceId||!Number.isSafeInteger(p.revision)||p.revision<0||![p.enabled,p.allowView,p.allowComment,p.allowEdit,p.allowCrossSpaceReferences].every(v=>typeof v==="boolean")||p.enabled!==p.allowView||!p.enabled&&(p.allowComment||p.allowEdit))throw Error("policy");return p;}
export function mountWorkspaceBoardPolicy(host:HTMLElement,scope:Scope,transport:PolicyTransport,signal:AbortSignal,valid:()=>boolean,changed:()=>void){
 const root=document.createElement("fieldset"),title=document.createElement("legend"),enabled=document.createElement("input"),comment=document.createElement("input"),edit=document.createElement("input"),confirm=document.createElement("input"),save=document.createElement("button");title.textContent="Board access policy";root.append(title);root.hidden=true;
 for(const [input,text] of [[enabled,"Enable board viewing"],[comment,"Allow comments"],[edit,"Allow editors (structural editing not enabled in this release)"],[confirm,"Confirm access changes"]] as const){input.type="checkbox";const label=document.createElement("label");label.append(input,document.createTextNode(text));root.append(label);}
 save.type="button";save.textContent="Save board access";root.append(save);host.append(root);
 let current:Policy|undefined,busy=true;const alive=()=>!signal.aborted&&valid();
 function controls(){comment.disabled=edit.disabled=busy||!enabled.checked;enabled.disabled=confirm.disabled=busy;save.disabled=busy||!confirm.checked||!current;}
 function render(p:Policy){current=p;enabled.checked=p.enabled;comment.checked=p.allowComment;edit.checked=p.allowEdit;confirm.checked=false;root.hidden=false;busy=false;controls();}
 root.onchange=()=>{if(!enabled.checked){comment.checked=false;edit.checked=false;}controls();};
 save.onclick=async()=>{if(!alive()||busy||!current||!confirm.checked)return;const before=current;busy=true;controls();try{const p=parse(await transport(scope,{expectedRevision:before.revision,enabled:enabled.checked,allowView:enabled.checked,allowComment:comment.checked,allowEdit:edit.checked,confirm:true},signal),scope);if(!alive())return;if(p.revision!==before.revision&&p.revision!==before.revision+1)throw Error("policy revision");changed();}catch{if(alive())changed();}};
 void transport(scope,undefined,signal).then(raw=>{if(alive())render(parse(raw,scope));}).catch(()=>{if(alive())root.remove();});controls();return ()=>{current=undefined;root.remove();};
}
