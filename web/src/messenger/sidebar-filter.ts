import {channelName,type Channel} from "./model.js";
export type SidebarFilter={query:string;unreadOnly:boolean};
const normalize=(value:string)=>value.normalize("NFKC").toLocaleLowerCase().trim();
export const sidebarFilterActive=(filter:SidebarFilter)=>!!normalize(filter.query)||filter.unreadOnly;
export function matchesSidebarChannel(channel:Channel,filter:SidebarFilter):boolean{
 if(!channel.member)return false;
 if(filter.unreadOnly&&(!Number.isSafeInteger(channel.unread)||channel.unread!<=0))return false;
 const words=normalize(filter.query).split(/\s+/).filter(Boolean);if(!words.length)return true;
 const searchable=normalize([channelName(channel),channel.name,channel.kind==="direct"?channel.peer?.handle??"":"",channel.kind==="direct"&&channel.peer?.handle?"@"+channel.peer.handle:""].join(" "));
 return words.every(word=>searchable.includes(word));
}
