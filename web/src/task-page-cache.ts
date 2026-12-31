import {validFolderContents} from "./library-list.js";

// Live renderer memory only. A detached task page is never a display grant:
// an exact new authenticated conditional GET must return its own validator.
export type ScopedPageExchange<T> = {
  kind:"task"|"folder"|"document";
  tag?: string;
  notModified(tag: string | null): T;
  full(tag: string | null, data: T): void;
};
const taskTag = /^"phara-task-page-v1-[0-9a-f]{64}"$/;
const folderTag = /^"phara-folder-page-v1-[0-9a-f]{64}"$/;
const documentTag = /^"phara-document-page-v1-[0-9a-f]{64}"$/;
const taskRoute = /^\/api\/spaces\/([1-9][0-9]*)\/tasks\?[^#\s]+$/;
const folderRoute = /^\/api\/spaces\/([1-9][0-9]*)\/library(?:\?folder=([1-9][0-9]*))?$/;
const documentRoute = /^\/api\/spaces\/([1-9][0-9]*)\/documents\/([1-9][0-9]*)$/;
export const taskPageRoute = (route: string) => route.length <= 8192 && taskRoute.test(route);
export const folderPageRoute = (route:string) => route.length<=128&&folderRoute.test(route);
export const documentPageRoute = (route:string) => route.length<=128&&documentRoute.test(route);
const cancelled = () => new DOMException("Request cancelled", "AbortError");
type Entry = { tag: string; snapshot: string; bytes: number };
// A published manual reader DTO, not editor state, collaboration, or a
// draft. The exact document id and version/generation are part of the body
// matched by the server, and any non-reader/detail shape is not retained.
function validPublishedDocument(data:unknown,expected:number){
  if(!data||typeof data!=="object")return false;
  const d=data as Record<string,unknown>,positive=(x:unknown)=>typeof x==="number"&&Number.isSafeInteger(x)&&x>0;
  if(!positive(expected)||d.id!==expected||!positive(d.version)||!positive(d.generation)||d.canEdit!==false||d.mode!=="manual"||d.draft!==null||!(d.folderId===null||positive(d.folderId))||!(d.parentDocumentId===undefined||d.parentDocumentId===null||positive(d.parentDocumentId))||!(d.syncRevision===undefined||d.syncRevision===0)||!(d.retainedDrafts===undefined||Array.isArray(d.retainedDrafts)&&d.retainedDrafts.length===0)||!(d.merged===undefined||d.merged===false))return false;
  if(Object.keys(d).some(k=>!["id","folderId","parentDocumentId","version","generation","canEdit","mode","syncRevision","retainedDrafts","merged","published","draft"].includes(k)))return false;
  const p=d.published as {title?:unknown;body?:{type?:unknown}}|null;
  return !!p&&typeof p.title==="string"&&!!p.body&&typeof p.body==="object"&&p.body.type==="doc"&&Object.keys(p).every(k=>k==="title"||k==="body");
}
export function createTaskPageCache(){return createScopedPageCache("task");}
export function createFolderPageCache(){return createScopedPageCache("folder");}
export function createDocumentPageCache(){return createScopedPageCache("document");}
function createScopedPageCache(kind:"task"|"folder"|"document") {
  const routePattern=kind==="task"?taskRoute:kind==="folder"?folderRoute:documentRoute,tagPattern=kind==="task"?taskTag:kind==="folder"?folderTag:documentTag;
  const validRoute=kind==="task"?taskPageRoute:kind==="folder"?folderPageRoute:documentPageRoute;
  let scope: string | undefined, bytes = 0;
  const entries = new Map<string, Entry>(), pending = new Map<string, object>();
  const drop = (route: string) => {const e=entries.get(route);if(e){bytes-=e.bytes;entries.delete(route);}};
  const clear = () => {scope=undefined;entries.clear();pending.clear();bytes=0;};
  const forgetSpace = (id: string) => {
    for(const route of entries.keys())if(routePattern.exec(route)?.[1]===id)drop(route);
    for(const route of pending.keys())if(routePattern.exec(route)?.[1]===id)pending.delete(route);
  };
  const prune = (authorized: ReadonlySet<string>) => {
    for(const route of [...entries.keys(),...pending.keys()]){
      const id=routePattern.exec(route)?.[1];if(id&&!authorized.has(id))forgetSpace(id);
    }
  };
  async function read<T>(bound: string, route: string, current:()=>boolean, load:(e:ScopedPageExchange<T>)=>Promise<T>):Promise<T> {
    if(!bound||!validRoute(route)||!current())throw cancelled();
    if(scope!==bound){clear();scope=bound;}
    if(pending.size>=32&&!pending.has(route)){clear();scope=bound;}
    const token={}, old=entries.get(route);pending.set(route,token);
    const valid=()=>scope===bound&&pending.get(route)===token&&current();
    const check=()=>{if(!valid())throw cancelled();};
    const exchange:ScopedPageExchange<T>={
      kind,
      tag:old?.tag,
      notModified(tag){
        check();if(!old||tag!==old.tag||!tagPattern.test(tag))throw new Error(kind+"-page-validator");
        // Refresh the LRU only after a live server match; return a fresh clone
        // so task editing/pagination cannot mutate the verified snapshot.
        if(entries.get(route)===old){entries.delete(route);entries.set(route,old);}
        return JSON.parse(old.snapshot) as T;
      },
      full(tag,data){
        check();drop(route);
        if(!tag||!tagPattern.test(tag))return;
        if(kind==="task"){
          const page=data as {role?:unknown;tasks?:unknown}|null;
          if(!page||page.role!=="reader"&&page.role!=="editor"||!Array.isArray(page.tasks))return;
        }else if(kind==="folder"){
          const id=folderRoute.exec(route)?.[2];
          if(!validFolderContents(data,id?Number(id):null))return;
        }else{
          if(!validPublishedDocument(data,Number(documentRoute.exec(route)?.[2])))return;
        }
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
