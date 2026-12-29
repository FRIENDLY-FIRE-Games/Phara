import {nativeSessionHeaders} from "./native-session.js";
import type {TreeRankTransport,TreeRef} from "./document-tree.js";
import type {RailTransport} from "./workspace-rail-order.js";
import type {BoardRankPage,BoardRankCommand,BoardCrossRankCommand,BoardCrossRankResult} from "./task-board.js";
export type RankAuthority={account:number;epoch:number};
type Cap={version:1;personalRail:boolean;treeSibling:boolean;treeCross:boolean;kanbanSibling:boolean;kanbanCross:boolean};
function parse(v:unknown):Cap|undefined{
 if(!v||typeof v!=="object")return;const p=v as Partial<Cap>;
 if(p.version!==1||[p.personalRail,p.treeSibling,p.treeCross,p.kanbanSibling,p.kanbanCross].some(x=>typeof x!=="boolean")||p.treeCross&&!p.treeSibling||p.kanbanCross&&!p.kanbanSibling)return;
 return p as Cap;
}
class RankError extends Error{constructor(readonly status:number,code:string){super(code);}}
const validId=(x:string)=>/^[1-9][0-9]*$/.test(x)&&Number.isSafeInteger(Number(x));
const spacePath=(space:string)=>{if(!validId(space))throw Error("rank-scope");return `/api/spaces/${space}`;};
/** Only server-authenticated, explicit v1 capabilities enable a feature. No URL,
 * storage or runtime client override. Requests bind the captured identity. */
export function createRankClient(current:()=>RankAuthority|undefined,onUnauthorized:()=>void){
 let bound:RankAuthority|undefined,cap:Cap|undefined,generation=0;
 function same(a:RankAuthority|undefined){const now=current();return !!a&&!!now&&now.account===a.account&&now.epoch===a.epoch;}
 const enabled=(key:Exclude<keyof Cap,"version">)=>same(bound)&&cap?.[key]===true;
 async function request<T>(a:RankAuthority,route:string,body?:object,signal?:AbortSignal,timeout=10000):Promise<T>{
  if(!same(a)||signal?.aborted)throw new DOMException("Rank authority changed","AbortError");
  const r=await fetch(route,{method:body===undefined?"GET":"PUT",headers:nativeSessionHeaders(body===undefined?undefined:{"Content-Type":"application/json"},a.account),body:body===undefined?undefined:JSON.stringify(body),cache:"no-store",redirect:"error",signal:signal?AbortSignal.any([signal,AbortSignal.timeout(timeout)]):AbortSignal.timeout(timeout)});
  if(!same(a)||signal?.aborted)throw new DOMException("Rank authority changed","AbortError");
  if(r.status===401){onUnauthorized();throw new RankError(401,"auth");}
  const data=await r.json().catch(()=>undefined);
  if(!same(a)||signal?.aborted)throw new DOMException("Rank authority changed","AbortError");
  if(!r.ok)throw new RankError(r.status,typeof data?.error==="string"?data.error:"rank-unavailable");
  return data as T;
 }
 function authority(account:string|number,key:Exclude<keyof Cap,"version">){if(!bound||String(account)!==String(bound.account)||!enabled(key))throw Error("rank-scope");return bound;}
 const rail:RailTransport={read:account=>request(authority(account,"personalRail"),"/api/auth/navigation/tabs-order"),move:(cmd,account)=>request(authority(account,"personalRail"),"/api/auth/navigation/tabs-order",cmd)};
 const tree:TreeRankTransport={async read(scope,parent:TreeRef,signal){if(!enabled("treeSibling")||!scope.accountId||parent.kind==="root")return;
  try{return await request(authority(scope.accountId,"treeSibling"),spacePath(scope.space)+"/library/tree/order?"+new URLSearchParams({kind:parent.kind,id:String(parent.id)}),undefined,signal);}catch(e){if(e instanceof RankError&&(e.message==="tree-rank-unavailable"||e.status===503))return;throw e;}
 },move:(scope,cmd)=>request(authority(scope.accountId??0,"treeSibling"),spacePath(scope.space)+"/library/tree/order",cmd),crossMove:(scope,cmd)=>request(authority(scope.accountId??0,"treeCross"),spacePath(scope.space)+"/library/tree/cross-order",cmd)};
 return {enabled,rail,tree,clear(){generation++;bound=undefined;cap=undefined;},async start(a:RankAuthority){const run=++generation;bound=undefined;cap=undefined;try{const p=parse(await request<unknown>(a,"/api/auth/rank-capabilities",undefined,undefined,2000));if(run===generation&&same(a)&&p){bound=a;cap=p;return p;}}catch{/* capability absent/unavailable is OFF */}},
  boardRead:(account:number,space:string,status:number)=>request<BoardRankPage>(authority(account,"kanbanSibling"),spacePath(space)+"/task-board-order?"+new URLSearchParams({status:String(status)})),
  boardMove:(account:number,space:string,cmd:BoardRankCommand)=>request<BoardRankPage>(authority(account,"kanbanSibling"),spacePath(space)+"/task-board-order",cmd),
  boardCross:(account:number,space:string,cmd:BoardCrossRankCommand)=>request<BoardCrossRankResult>(authority(account,"kanbanCross"),spacePath(space)+"/task-board-cross-order",cmd)};
}
export type RankClient=ReturnType<typeof createRankClient>;
