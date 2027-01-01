import {validFolderContents} from "./library-list.js";

// Live renderer memory only. A detached task page is never a display grant:
// an exact new authenticated conditional GET must return its own validator.
export type ScopedPageExchange<T> = {
  kind:"task"|"folder"|"document"|"editableDocument"|"version"|"taskDetail";
  tag?: string;
  notModified(tag: string | null): T;
  full(tag: string | null, data: T): void;
};
const taskDetailTag = /^"phara-task-detail-v1-[0-9a-f]{64}"$/;
const taskTag = /^"phara-task-page-v1-[0-9a-f]{64}"$/;
const folderTag = /^"phara-folder-page-v1-[0-9a-f]{64}"$/;
const documentTag = /^"phara-document-page-v1-[0-9a-f]{64}"$/;
const versionTag = /^"phara-document-version-v1-[0-9a-f]{64}"$/;
const editableDocumentTag = /^"phara-editable-document-page-v1-[0-9a-f]{64}"$/;
const taskRoute = /^\/api\/spaces\/([1-9][0-9]*)\/tasks\?[^#\s]+$/;
const folderRoute = /^\/api\/spaces\/([1-9][0-9]*)\/library(?:\?folder=([1-9][0-9]*))?$/;
const documentRoute = /^\/api\/spaces\/([1-9][0-9]*)\/documents\/([1-9][0-9]*)$/;
const versionRoute = /^\/api\/spaces\/([1-9][0-9]*)\/documents\/([1-9][0-9]*)\/versions\/([1-9][0-9]*)$/;
export const versionPageRoute = (route:string) => route.length<=160&&versionRoute.test(route);
const taskDetailRoute = /^\/api\/spaces\/([1-9][0-9]*)\/tasks\/([1-9][0-9]*)$/;
export const taskDetailPageRoute = (route:string) => route.length<=128&&taskDetailRoute.test(route);
export const taskPageRoute = (route: string) => route.length <= 8192 && taskRoute.test(route);
export const folderPageRoute = (route:string) => route.length<=128&&folderRoute.test(route);
export const documentPageRoute = (route:string) => route.length<=128&&documentRoute.test(route);
const cancelled = () => new DOMException("Request cancelled", "AbortError");
// Chromium may expose a non-null empty ReadableStream for an actual 304.
// Never accept bytes, an open stream or an absent no-store header as proof.
// Only one read is allowed; the originating fetch already has a deadline.
export async function assertEmptyScoped304(response:Pick<Response,"status"|"headers"|"body">):Promise<void>{
  if(response.status!==304||response.headers.get("Cache-Control")!=="no-store")throw Error("scoped-detail-validator");
  if(response.body===null)return;
  const reader=response.body.getReader();
  let complete=false;
  try{
    const first=await reader.read();
    complete=first.done;
    if(!complete||first.value!==undefined&&first.value.byteLength!==0)throw Error("scoped-detail-validator");
  }finally{
    if(!complete)void reader.cancel().catch(()=>{});
    reader.releaseLock();
  }
}

type Entry = { tag: string; snapshot: string; bytes: number };
// Exact manual document DTO, either published reader or server-saved
// current actor's own draft in the separate detached editor lane. Never
// retain mounted editor state, conflict generations or collaboration.
function validManualDocument(data:unknown,expected:number,editable:boolean){
  if(!data||typeof data!=="object")return false;
  const d=data as Record<string,unknown>,positive=(x:unknown)=>typeof x==="number"&&Number.isSafeInteger(x)&&x>0;
  if(!positive(expected)||d.id!==expected||typeof d.version!=="number"||!Number.isSafeInteger(d.version)||d.version<(editable?0:1)||!positive(d.generation)||d.canEdit!==editable||d.mode!=="manual"||(!editable&&d.draft!==null)||!(d.folderId===null||positive(d.folderId))||!(d.parentDocumentId===undefined||d.parentDocumentId===null||positive(d.parentDocumentId))||!(d.syncRevision===undefined||d.syncRevision===0)||!(d.retainedDrafts===undefined||Array.isArray(d.retainedDrafts)&&d.retainedDrafts.length===0)||!(d.merged===undefined||d.merged===false))return false;
  if(Object.keys(d).some(k=>!["id","folderId","parentDocumentId","version","generation","canEdit","mode","syncRevision","retainedDrafts","merged","published","draft"].includes(k)))return false;
  const content=(value:unknown,draft=false)=>{
    const p=value as {title?:unknown;body?:{type?:unknown};baseVersion?:unknown;revision?:unknown}|null;
    return !!p&&typeof p==="object"&&typeof p.title==="string"&&!!p.body&&typeof p.body==="object"&&p.body.type==="doc"&&Object.keys(p).every(k=>k==="title"||k==="body"||(draft&&(k==="baseVersion"||k==="revision")))&&(!draft||(p.baseVersion===d.version&&positive(p.revision)));
  };
  if(d.version===0 ? d.published!==null : !content(d.published))return false;
  if(!editable)return true;
  return d.draft===null?d.version>0:content(d.draft,true);

}
export function createTaskPageCache(){return createScopedPageCache("task");}
export function createFolderPageCache(){return createScopedPageCache("folder");}
export function createDocumentPageCache(){return createScopedPageCache("document");}
export function createEditableDocumentPageCache(){return createScopedPageCache("editableDocument");}
export function createDocumentVersionCache(){return createScopedPageCache("version");}
function validSavedVersion(value:unknown,expected:number){
  if(!value||typeof value!=="object"||Array.isArray(value))return false;
  const v=value as Record<string,unknown>,positive=(x:unknown)=>typeof x==="number"&&Number.isSafeInteger(x)&&x>0;
  if(!positive(expected)||v.version!==expected||typeof v.title!=="string"||typeof v.author!=="string"||typeof v.publishedAt!=="string"||!Number.isFinite(Date.parse(v.publishedAt))||!v.body||typeof v.body!=="object"||Array.isArray(v.body)||(v.body as {type?:unknown}).type!=="doc")return false;
  if(v.restoredFrom!==undefined&&!positive(v.restoredFrom)||v.agentJobId!==undefined&&!positive(v.agentJobId))return false;
  if(v.authorPerson!==null&&v.authorPerson!==undefined){
    const p=v.authorPerson as Record<string,unknown>;
    if(typeof p!=="object"||Array.isArray(p)||!positive(p.id)||typeof p.displayName!=="string"||typeof p.handle!=="string"||typeof p.avatarRevision!=="number"||!Number.isSafeInteger(p.avatarRevision)||p.avatarRevision<0||p.avatarUrl!==undefined&&typeof p.avatarUrl!=="string"||Object.keys(p).some(k=>!["id","displayName","handle","avatarRevision","avatarUrl"].includes(k)))return false;
  }
  return !Object.keys(v).some(k=>!["version","title","author","authorPerson","publishedAt","restoredFrom","agentJobId","body"].includes(k));
}
export function createTaskDetailCache(){return createScopedPageCache("taskDetail");}
// A full ordinary DTO, not a local edited model. Keep the known top-level
// fields and exact selected identity. Attachment metadata never includes bytes.
function validTaskDetail(value:unknown,expected:number){
  if(!value||typeof value!=="object"||Array.isArray(value))return false;
  const d=value as Record<string,unknown>,positive=(x:unknown)=>typeof x==="number"&&Number.isSafeInteger(x)&&x>0;
  const text=["number","title","status","description"],flags=["completed","archived","assignedToMe","createdByMe","watching","watchingManually","overdue","notificationsMuted"];
  const arrays=["documents","children","blockers","dependents","dateValues","textValues","numberValues","checkboxValues","listValues","employeeValues","statuses","history","assignees","attachments","descriptionMentions"];
  const fields=["id","statusId","version","kind","assigneeId","assigneeEmail","parentId","dueDate","assigneePerson","parent","descriptionBody","descriptionPeople","descriptionTasks","attachmentMaxBytes",...text,...flags,...arrays];
  if(!positive(expected)||d.id!==expected||!positive(d.version)||!positive(d.statusId)||(typeof d.kind!=="string"||!["task","epic","subtask"].includes(d.kind))||!text.every(k=>typeof d[k]==="string")||!flags.every(k=>typeof d[k]==="boolean")||Object.keys(d).some(k=>!fields.includes(k)))return false;
  if(!arrays.every(k=>Array.isArray(d[k])||d[k]===null))return false;
  if(![d.assigneeId,d.parentId].every(v=>v===null||positive(v))||![d.assigneeEmail,d.dueDate].every(v=>v===null||typeof v==="string"))return false;
  if(d.descriptionBody!==undefined&&d.descriptionBody!==null&&(typeof d.descriptionBody!=="object"||Array.isArray(d.descriptionBody)||(d.descriptionBody as {type?:unknown}).type!=="doc"))return false;
  if(d.attachmentMaxBytes!==undefined&&!positive(d.attachmentMaxBytes))return false;
  if(Array.isArray(d.attachments)&&!d.attachments.every(a=>a&&typeof a==="object"&&!Array.isArray(a)&&positive(a.id)&&typeof a.name==="string"&&positive(a.size)&&typeof a.preview==="boolean"&&Object.keys(a).every(k=>["id","name","size","preview"].includes(k))))return false;
  return true;
}
function createScopedPageCache(kind:"task"|"folder"|"document"|"editableDocument"|"version"|"taskDetail") {
  const routePattern=kind==="task"?taskRoute:kind==="folder"?folderRoute:kind==="version"?versionRoute:kind==="taskDetail"?taskDetailRoute:documentRoute,tagPattern=kind==="task"?taskTag:kind==="folder"?folderTag:kind==="editableDocument"?editableDocumentTag:kind==="version"?versionTag:kind==="taskDetail"?taskDetailTag:documentTag;
  const validRoute=kind==="task"?taskPageRoute:kind==="folder"?folderPageRoute:kind==="version"?versionPageRoute:kind==="taskDetail"?taskDetailPageRoute:documentPageRoute;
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
        }else if(kind==="taskDetail"){
          if(!validTaskDetail(data,Number(taskDetailRoute.exec(route)?.[2])))return;
        }else if(kind==="version"){
          if(!validSavedVersion(data,Number(versionRoute.exec(route)?.[3])))return;
        }else{
          if(!validManualDocument(data,Number(documentRoute.exec(route)?.[2]),kind==="editableDocument"))return;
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
