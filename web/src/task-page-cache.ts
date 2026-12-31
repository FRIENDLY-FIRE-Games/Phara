// Live renderer memory only. A detached task page is never a display grant:
// an exact new authenticated conditional GET must return its own validator.
export type TaskPageExchange<T> = {
  tag?: string;
  notModified(tag: string | null): T;
  full(tag: string | null, data: T): void;
};
const tagPattern = /^"phara-task-page-v1-[0-9a-f]{64}"$/;
const routePattern = /^\/api\/spaces\/([1-9][0-9]*)\/tasks\?[^#\s]+$/;
export const taskPageRoute = (route: string) => route.length <= 8192 && routePattern.test(route);
const cancelled = () => new DOMException("Request cancelled", "AbortError");
type Entry = { tag: string; snapshot: string; bytes: number };
export function createTaskPageCache() {
  let scope: string | undefined, bytes = 0;
  const entries = new Map<string, Entry>(), pending = new Map<string, object>();
  const drop = (route: string) => {const e=entries.get(route);if(e){bytes-=e.bytes;entries.delete(route);}};
  const clear = () => {scope=undefined;entries.clear();pending.clear();bytes=0;};
  const forgetSpace = (id: string) => {
    const prefix=`/api/spaces/${id}/tasks?`;
    for(const route of entries.keys())if(route.startsWith(prefix))drop(route);
    for(const route of pending.keys())if(route.startsWith(prefix))pending.delete(route);
  };
  const prune = (authorized: ReadonlySet<string>) => {
    for(const route of [...entries.keys(),...pending.keys()]){
      const id=routePattern.exec(route)?.[1];if(id&&!authorized.has(id))forgetSpace(id);
    }
  };
  async function read<T>(bound: string, route: string, current:()=>boolean, load:(e:TaskPageExchange<T>)=>Promise<T>):Promise<T> {
    if(!bound||!taskPageRoute(route)||!current())throw cancelled();
    if(scope!==bound){clear();scope=bound;}
    if(pending.size>=32&&!pending.has(route)){clear();scope=bound;}
    const token={}, old=entries.get(route);pending.set(route,token);
    const valid=()=>scope===bound&&pending.get(route)===token&&current();
    const check=()=>{if(!valid())throw cancelled();};
    const exchange:TaskPageExchange<T>={
      tag:old?.tag,
      notModified(tag){
        check();if(!old||tag!==old.tag||!tagPattern.test(tag))throw new Error("task-page-validator");
        // Refresh the LRU only after a live server match; return a fresh clone
        // so task editing/pagination cannot mutate the verified snapshot.
        if(entries.get(route)===old){entries.delete(route);entries.set(route,old);}
        return JSON.parse(old.snapshot) as T;
      },
      full(tag,data){
        check();drop(route);
        const page=data as {role?:unknown;tasks?:unknown}|null;
        if(!tag||!tagPattern.test(tag)||!page||page.role!=="reader"&&page.role!=="editor"||!Array.isArray(page.tasks))return;
        const snapshot=JSON.stringify(data), cost=2*(route.length+tag.length+snapshot.length);
        if(cost>2*1024*1024)return;
        while(entries.size>=8||bytes+cost>2*1024*1024){const first=entries.keys().next().value;if(first===undefined)return;drop(first);}
        entries.set(route,{tag,snapshot,bytes:cost});bytes+=cost;
      },
    };
    try{const data=await load(exchange);check();return data;}
    catch(e){if(valid())drop(route);throw e;}
    finally{if(pending.get(route)===token)pending.delete(route);}
  }
  return {read,clear,forgetSpace,prune};
}
