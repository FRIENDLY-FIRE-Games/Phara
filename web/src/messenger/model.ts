export type Person = { accountId: number; displayName: string; handle: string; avatarUrl?: string };
export type Channel = { id: string; kind: "text" | "voice" | "direct"; visibility: "public" | "private" | "direct"; name: string; description: string; emoji: string; creatorId: number; version: number; canManage: boolean; member: boolean; unread?:number; peer?: Person };
// Channel.version advances on server-side join/remove/rejoin as well as
// metadata edits. It is not a membership receipt for a detached history.
export function validChannelAuthority(c:Channel){return Number.isSafeInteger(c.version)&&c.version>0&&Number.isSafeInteger(c.creatorId)&&c.creatorId>0&&typeof c.canManage==="boolean"&&(c.kind==="direct"?c.visibility==="direct":(c.kind==="text"||c.kind==="voice")&&(c.visibility==="public"||c.visibility==="private"));}
export function sameChannelAuthority(a:Channel,b:Channel){return a.id===b.id&&a.member===true&&b.member===true&&validChannelAuthority(a)&&validChannelAuthority(b)&&a.version===b.version&&a.kind===b.kind&&a.visibility===b.visibility&&a.creatorId===b.creatorId&&a.canManage===b.canManage&&a.peer?.accountId===b.peer?.accountId;}
export type Category = { id: string; name: string; collapsed: boolean; channelIds: string[] };
export type Preferences = { version: number; categories: Category[]; directOrder: string[] };
export type Session = { accountId: number; serverScope: string; platformAdmin: boolean; capabilities: string[] };
const TEXT = "default-text", VOICE = "default-voice";
export const defaultCategories = (): Category[] => [{id:TEXT,name:"Каналы",collapsed:false,channelIds:[]},{id:VOICE,name:"Голосовые",collapsed:false,channelIds:[]}];
// Old clients and the server use two reserved placement buckets. Untouched
// buckets are not user-facing categories; renamed categories remain intact.
export function isUngrouped(cat:Category){return defaultCategories().some(value=>value.id===cat.id&&value.name===cat.name);}
export function ungroupedDestination(p:Preferences,kind:Channel["kind"]){return p.categories.find(cat=>isUngrouped(cat)&&cat.id===(kind==="voice"?VOICE:TEXT))?.id??p.categories.find(isUngrouped)?.id;}
export const emptyPreferences = (): Preferences => ({version:0,categories:defaultCategories(),directOrder:[]});
export function reconcile(preferences: Preferences, channels: readonly Channel[]): Preferences {
  const joined = new Map(channels.filter(c=>c.member).map(c=>[c.id,c]));
  const seen = new Set<string>(), categoryIDs = new Set<string>();
  const categories: Category[] = [];
  const originalIDs=new Set<string>(),reserved=new Set(preferences.categories.map(cat=>cat.id));
  for (const source of preferences.categories) {
    if(originalIDs.has(source.id))continue;originalIDs.add(source.id);
    let cat=source;
    // A formerly renamed reserved bucket was a real user category. Keep
    // its name, order, collapse state and placements under a stable alias,
    // freeing the reserved bucket for uncategorized channels on next save.
    if(defaultCategories().some(value=>value.id===source.id)&&!isUngrouped(source)){let id=`legacy-${source.id}`,n=1;while(reserved.has(id))id=`legacy-${source.id}-${n++}`;reserved.add(id);cat={...source,id};}
    if (categoryIDs.has(cat.id)) continue;
    categoryIDs.add(cat.id);
    const channelIds = cat.channelIds.filter(id=>{
      if (seen.has(id)||!joined.has(id)||joined.get(id)!.kind==="direct") return false;
      seen.add(id);return true;
    });
    categories.push({...cat,channelIds});
  }
  for (const fallback of defaultCategories()) if(!categoryIDs.has(fallback.id))categories.push(fallback);
  const directOrder = preferences.directOrder.filter(id=>{
    if(seen.has(id)||joined.get(id)?.kind!=="direct")return false;
    seen.add(id);return true;
  });
  for(const c of joined.values()){
    if(seen.has(c.id))continue;
    if(c.kind==="direct")directOrder.push(c.id);
    else categories.find(category=>category.id===(c.kind==="voice"?VOICE:TEXT))!.channelIds.push(c.id);
  }
  return {version:preferences.version,categories,directOrder};
}
function insert<T>(items: readonly T[],item:T,before?:T):T[] {
  const next=items.filter(value=>value!==item);
  const position=before===undefined?-1:next.indexOf(before);
  next.splice(position===-1?next.length:position,0,item);return next;
}
export function moveCategory(p: Preferences, id:string, before?:string): Preferences {
  const current=p.categories.find(cat=>cat.id===id);
  const target=p.categories.find(cat=>cat.id===before);
  if(!current||id===before||(before!==undefined&&!target))return p;
  return {...p,categories:insert(p.categories,current,target)};
}
export function moveChannel(p: Preferences,id:string,target:string,before?:string):Preferences {
  if(id===before)return p;
  if(target==="direct"){
    if(!p.directOrder.includes(id)||(before!==undefined&&!p.directOrder.includes(before)))return p;
    return {...p,directOrder:insert(p.directOrder,id,before)};
  }
  const dest=p.categories.find(category=>category.id===target);
  if(!dest||!p.categories.some(cat=>cat.channelIds.includes(id))||(before!==undefined&&!dest.channelIds.includes(before)))return p;
  return {...p,categories:p.categories.map(cat=>({...cat,channelIds:cat.id===target?insert(cat.channelIds,id,before):cat.channelIds.filter(v=>v!==id)}))};
}
export function deleteCategory(p:Preferences,id:string,channels:readonly Channel[]):Preferences {
  if(id===TEXT||id===VOICE)return p;
  return reconcile({...p,categories:p.categories.filter(cat=>cat.id!==id)},channels);
}
export function shiftBefore(ids:readonly string[],id:string,direction:-1|1):string|undefined|null {
  const index=ids.indexOf(id);if(index<0||index+direction<0||index+direction>=ids.length)return null;
  return direction===-1?ids[index-1]:ids[index+2];
}
export function personName(person?:Person,fallback="Пользователь недоступен"):string{return person?.displayName||(person?.handle?"@"+person.handle:fallback);}
export function channelName(c:Channel):string{return c.kind==="direct"?personName(c.peer,c.name):c.name;}
