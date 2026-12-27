// Reconcile only the already mounted, freshly authorized folder response.
// Nothing retained across folder/account navigation or persisted beyond DOM.
export type Folder = {id:number;parentId:number|null;parentDocumentId?:number|null;name:string};
export type FolderContents = {folder:Folder|null;folders:Folder[];documents:{id:number;title:string;published:boolean}[]};
export type LibraryEntry = {key:string;label:string;kind:"folder"|"document";id:number};
const id=(value:unknown):value is number=>typeof value==="number"&&Number.isSafeInteger(value)&&value>0;
function folder(value:unknown):value is Folder{
 if(!value||typeof value!=="object")return false;const f=value as Folder;
 return id(f.id)&&typeof f.name==="string"&&(f.parentId===null||id(f.parentId))&&(f.parentDocumentId===undefined||f.parentDocumentId===null||id(f.parentDocumentId));
}
export function validFolderContents(value:unknown,expected:number|null):value is FolderContents{
 if(!value||typeof value!=="object")return false;const r=value as FolderContents;
 if(expected===null?r.folder!==null:(!folder(r.folder)||r.folder.id!==expected))return false;
 if(!Array.isArray(r.folders)||!Array.isArray(r.documents)||r.folders.some(f=>!folder(f)||f.parentId!==expected||f.id===expected)||r.documents.some(d=>!d||!id(d.id)||typeof d.title!=="string"||typeof d.published!=="boolean"))return false;
 return new Set(r.folders.map(f=>f.id)).size===r.folders.length&&new Set(r.documents.map(d=>d.id)).size===r.documents.length;
}
export function folderEntries(result:FolderContents,quick=false):LibraryEntry[]{
 const folders=quick?result.folders.slice(0,4):result.folders,docs=quick?result.documents.slice(0,6-folders.length):result.documents;
 return [...folders.map(f=>({key:`folder:${f.id}`,label:f.name,kind:"folder" as const,id:f.id})),...docs.map(d=>({key:`document:${d.id}`,label:quick||d.published?d.title:`${d.title} · Черновик`,kind:"document" as const,id:d.id}))];
}
// Weak keys are attached only to mounted nodes; no detached content cache.
const rows=new WeakMap<Element,LibraryEntry>();
export function reconcileLibraryList(container:HTMLElement,items:readonly LibraryEntry[],reuse:boolean,create:(item:LibraryEntry)=>HTMLElement,update:(row:HTMLElement,item:LibraryEntry)=>void){
 // Duplicate object keys indicate an invalid list, never mutate partially.
 if(new Set(items.map(item=>item.key)).size!==items.length)throw Error("invalid-library-list");
 const make=(item:LibraryEntry)=>{const row=create(item);rows.set(row,item);return row;};
 if(!reuse){container.replaceChildren(...items.map(make));return;}
 const previous=new Map<string,HTMLElement>();
 for(const row of Array.from(container.children)){const item=rows.get(row);if(item&&!previous.has(item.key))previous.set(item.key,row as HTMLElement);}
 const active=container.ownerDocument.activeElement,retainedFocus=active&&container.contains(active)?active as HTMLElement:undefined;
 const desired=items.map(item=>{const row=previous.get(item.key);if(!row)return make(item);const old=rows.get(row)!;if(old.label!==item.label)update(row,item);rows.set(row,item);return row;});
 const keep=new Set<Element>(desired);
 for(const row of Array.from(container.children))if(!keep.has(row))row.remove();
 let cursor=container.firstElementChild;
 for(const row of desired){if(row===cursor)cursor=cursor.nextElementSibling;else container.insertBefore(row,cursor);}
 // Moving a retained DOM row may blur it; only restore a still-authorized
 // focused descendant if no different element received focus meanwhile.
 const focused=container.ownerDocument.activeElement;
 if(retainedFocus?.isConnected&&container.contains(retainedFocus)&&focused!==retainedFocus&&(!focused||focused===container.ownerDocument.body||focused===container.ownerDocument.documentElement))retainedFocus.focus({preventScroll:true});
}
