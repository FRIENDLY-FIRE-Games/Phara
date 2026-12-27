import {accessFailure} from "./workspace-refresh.js";
/** Warm return is only for a currently mounted, bound account/space authority,
 * never a persisted location hint or an unverified cold request. */
export function warmTaskEntry(o:{bound:boolean;hasPage:boolean;hasCatalog:boolean;canRead:boolean;busy:boolean;settings:boolean}):boolean{
 return o.bound&&o.hasPage&&o.hasCatalog&&o.canRead&&!o.busy&&!o.settings;
}
/** Optional reads run concurrently after the current task page/role is verified.
 * Selected-object denial is delivered immediately, without waiting for catalog.
 * A transient secondary failure retains previous mounted data, never a new proof. */
export async function activeTaskReads<C,D>(o:{signal:AbortSignal;current:()=>boolean;selectedCurrent:()=>boolean;catalog?:()=>Promise<C>;detail?:()=>Promise<D>;denySelected:()=>void}){
 const still=()=>!o.signal.aborted&&o.current();
 const cat=o.catalog?.().then(value=>still()?value:undefined,error=>{if(still()&&accessFailure(error))throw error;return undefined;});
 const detail=o.detail?.().then(value=>still()?value:undefined,error=>{if(o.signal.aborted||!o.selectedCurrent())return;const status=accessFailure(error);if(status===403||status===404){o.denySelected();return;}if(status===401)throw error;return undefined;});
 const [catalog,card]=await Promise.all([cat,detail]);return still()?{catalog,card}:undefined;
}
