// Device-local geometry only. No native window, task dock, view, server or
// account information is present in the portable file.
export type WorkspaceLayout={width:number;collapsed:boolean};
export type MessengerLayout={left:number;right:number};
export type PanelLayout={module:"workspace";values:WorkspaceLayout}|{module:"messenger";values:MessengerLayout};
export type PanelModule=PanelLayout["module"];
export type PanelLayoutSnapshot={scope:string;raw:string|null;layout:PanelLayout};
export type LayoutApplyError="unverified"|"invalid"|"stale"|"storage";
export const portablePanelLayoutMax=512;
const exact=(value:unknown,keys:readonly string[]):value is Record<string,unknown>=>!!value&&typeof value==="object"&&!Array.isArray(value)&&Object.keys(value).length===keys.length&&keys.every(key=>Object.hasOwn(value,key));
const integer=(value:unknown,min:number,max:number):value is number=>typeof value==="number"&&Number.isSafeInteger(value)&&value>=min&&value<=max;
const decimal=(raw:string)=>/^[1-9][0-9]*$/.test(raw)&&Number.isSafeInteger(Number(raw));
function validScope(module:PanelModule,scope:string){
 if(module==="workspace")return scope.startsWith("phara:sidebar-layout:id:")&&decimal(scope.slice("phara:sidebar-layout:id:".length));
 const match=/^phara:messenger:panes:([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}):([1-9][0-9]*)$/.exec(scope);return !!match&&match[1]!=="00000000-0000-0000-0000-000000000000"&&decimal(match[2]);
}
function values(module:PanelModule,value:unknown):PanelLayout|undefined{
 if(module==="workspace"&&exact(value,["width","collapsed"])&&integer(value.width,192,420)&&typeof value.collapsed==="boolean")return {module,values:{width:value.width,collapsed:value.collapsed}};
 if(module==="messenger"&&exact(value,["left","right"])&&integer(value.left,180,460)&&integer(value.right,220,640))return {module,values:{left:value.left,right:value.right}};
}
function canonicalJSON(raw:string):unknown{
 if(!raw||raw.length>portablePanelLayoutMax)return;
 try{const parsed=JSON.parse(raw);if(raw.replace(/[\t\r\n ]/g,"")===JSON.stringify(parsed))return parsed;}catch{}
}
function stored(module:PanelModule,raw:string|null):PanelLayout|undefined{
 if(raw===null)return module==="workspace"?{module,values:{width:240,collapsed:false}}:{module,values:{left:240,right:360}};
 return values(module,canonicalJSON(raw));
}
export function exportPanelLayout(layout:PanelLayout):string|undefined{
 const clean=values(layout.module,layout.values);if(clean)return JSON.stringify({schemaVersion:1,...clean},null,2);
}
export function parsePanelLayout(raw:string,module:PanelModule):PanelLayout|undefined{
 const parsed=canonicalJSON(raw);if(exact(parsed,["schemaVersion","module","values"])&&parsed.schemaVersion===1&&parsed.module===module)return values(module,parsed.values);
}
export function readPanelLayout(storage:Pick<Storage,"getItem">,module:PanelModule,bound:string|undefined,requested:string|undefined):PanelLayoutSnapshot|undefined{
 if(!bound||bound!==requested||!validScope(module,bound))return;
 try{const raw=storage.getItem(bound),layout=stored(module,raw);if(layout)return {scope:bound,raw,layout};}catch{}
}
// Compare the exact saved value and authorized current scope before writing one
// existing local key. An observed mismatch or failed readback is not success;
// localStorage does not provide an atomic cross-tab transaction.
export function applyPanelLayout(storage:Pick<Storage,"getItem"|"setItem">,module:PanelModule,bound:string|undefined,requested:string|undefined,before:PanelLayoutSnapshot,desired:PanelLayout):LayoutApplyError|undefined{
 if(!bound||bound!==requested||bound!==before.scope||!validScope(module,bound))return "unverified";
 if(before.layout.module!==module||desired.module!==module||!stored(module,before.raw))return "invalid";
 const clean=values(module,desired.values);if(!clean)return "invalid";
 try{if(storage.getItem(bound)!==before.raw)return "stale";const next=JSON.stringify(clean.values);storage.setItem(bound,next);if(storage.getItem(bound)!==next)return "stale";}catch{return "storage";}
}
