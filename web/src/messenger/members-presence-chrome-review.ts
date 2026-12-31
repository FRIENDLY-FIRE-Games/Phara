import {parsePresenceReviewCapabilities} from "../presence-composition-review.js";
import {createMembersPresenceReviewModel,type MembersPresenceSelection,type MemberPresenceSnapshot} from "../presence-members-review.js";
type Transport=(selection:MembersPresenceSelection,signal:AbortSignal)=>Promise<unknown>;
const statusText={online:"Онлайн",away:"Нет на месте",offline:"Офлайн"};
// Selected open participant panel only. No global Person enrichment or poll.
export function createMembersPresenceChromeReview(list:HTMLElement,host:HTMLElement,transport:Transport){
 let selection:MembersPresenceSelection|undefined,key="",refreshButton:HTMLButtonElement|undefined;
 const visible=()=>document.visibilityState==="visible"&&!list.closest("[hidden]");
 function paint(rows:readonly MemberPresenceSnapshot[]){
  for(const node of list.querySelectorAll("[data-members-presence]"))node.remove();
  for(const node of list.querySelectorAll("[data-members-presence-anchor]")){node.classList.remove("own-presence-review-anchor");node.removeAttribute("data-members-presence-anchor");}
  if(!selection||!visible())return;
  const map=new Map(rows.map(r=>[String(r.accountId),r]));
  for(const row of list.querySelectorAll<HTMLElement>("[data-member-id]")){
   const value=map.get(row.dataset.memberId??"");if(!value)continue;
   const avatar=row.querySelector<HTMLElement>(".messenger-avatar"),identity=row.querySelector<HTMLElement>(".messenger-participant-identity");
   if(value.status&&avatar){avatar.classList.add("own-presence-review-anchor");avatar.setAttribute("data-members-presence-anchor","");const dot=document.createElement("span");dot.className="own-presence-review-badge";dot.dataset.status=value.status;dot.dataset.membersPresence="";dot.title=statusText[value.status];avatar.append(dot);}
   if(value.status&&identity){const spoken=document.createElement("span");spoken.className="messenger-member-presence-accessible";spoken.dataset.membersPresence="";spoken.textContent=statusText[value.status];identity.append(spoken);}
   if(value.label&&identity){const label=document.createElement("small");label.dataset.membersPresence="";label.className="messenger-member-presence-label";label.textContent=value.label.emoji+" "+value.label.name;identity.append(label);}
  }
 }
 const model=createMembersPresenceReviewModel(()=>visible()?selection:undefined,transport,paint);
 function clear(){selection=undefined;key="";model.clear();refreshButton?.remove();refreshButton=undefined;}
 function sync(owner:unknown,messenger:boolean,next:MembersPresenceSelection|undefined){const cap=next&&parsePresenceReviewCapabilities(owner,next.serverScope);if(!cap?.members||!messenger||!next||!visible()){clear();return;}
  const nextKey=JSON.stringify(next);if(nextKey===key){paint(model.snapshot());return;}
  clear();selection={...next,visibleAccounts:[...next.visibleAccounts]};key=nextKey;refreshButton=document.createElement("button");refreshButton.type="button";refreshButton.className="messenger-quiet messenger-members-presence-refresh";refreshButton.textContent="Обновить статусы";refreshButton.addEventListener("click",()=>void model.refresh());host.append(refreshButton);void model.refresh();
 }
 function visibility(){if(!visible()){model.clear();return;}if(selection)void model.refresh();}
 return {sync,clear,visibility};
}
