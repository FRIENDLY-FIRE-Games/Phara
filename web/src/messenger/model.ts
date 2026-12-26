export type Person = { accountId: number; displayName: string; handle: string; avatarUrl?: string };
export type Channel = { id: string; kind: "text" | "voice" | "direct"; visibility: "public" | "private" | "direct"; name: string; description: string; emoji: string; creatorId: number; version: number; canManage: boolean; member: boolean; unread?:number; peer?: Person };
export type Category = { id: string; name: string; collapsed: boolean; channelIds: string[] };
export type Preferences = { version: number; categories: Category[]; directOrder: string[] };
export type Session = { accountId: number; serverScope: string; platformAdmin: boolean; capabilities: string[] };
const TEXT = "default-text", VOICE = "default-voice";
export const defaultCategories = (): Category[] => [{id:TEXT,name:"Каналы",collapsed:false,channelIds:[]},{id:VOICE,name:"Голосовые",collapsed:false,channelIds:[]}];
export const emptyPreferences = (): Preferences => ({version:0,categories:defaultCategories(),directOrder:[]});
export function reconcile(preferences: Preferences, channels: readonly Channel[]): Preferences {
  const joined = new Map(channels.filter(c=>c.member).map(c=>[c.id,c]));
  const seen = new Set<string>(), categoryIDs = new Set<string>();
  const categories: Category[] = [];
  for (const cat of preferences.categories) {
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
export function channelEmoji(c:Channel):string{return c.emoji||(c.kind==="voice"?"🔊":c.visibility==="private"?"🔒":"#");}
