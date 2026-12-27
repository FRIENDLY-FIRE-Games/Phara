export const adminUserStatuses={active:"Активна",invited:"Ожидает активации",inactive:"Не активна"} as const;
export const adminUserRoles={admin:"Администратор сервера",member:"Участник"} as const;
export type AdminUserStatus=keyof typeof adminUserStatuses;
export type AdminUserRole=keyof typeof adminUserRoles;
export type AdminUserFilters={query:string;status:string;role:string};
export type AdminUser={id:number;email?:string;displayName?:string;handle?:string;role:AdminUserRole;status:AdminUserStatus;activatedAt?:string};
export type AdminUsersPage={users:AdminUser[];asOf:string;limit:number;scanLimit:number;nextBefore?:number;scanLimited:boolean};
const id=(n:unknown):n is number=>typeof n==="number"&&Number.isSafeInteger(n)&&n>0;
const record=(v:unknown):v is Record<string,unknown>=>!!v&&typeof v==="object"&&!Array.isArray(v);
const own=(v:object,k:string)=>Object.prototype.hasOwnProperty.call(v,k);
const optionalText=(v:unknown,max:number)=>v===undefined||typeof v==="string"&&[...v].length>0&&[...v].length<=max;
export function adminUsersQuery(filters:AdminUserFilters,before?:number):string|undefined{
 if(filters.status!==""&&!own(adminUserStatuses,filters.status)||filters.role!==""&&!own(adminUserRoles,filters.role)||before!==undefined&&!id(before))return;
 const query=filters.query.trim().normalize("NFC");if([...query].length>254||/[\p{Cc}\p{Cf}\p{Cs}]/u.test(query))return;
 const params=new URLSearchParams();if(query){if(/^\d+$/.test(query)){const value=Number(query);if(!id(value)||String(value)!==query)return;params.set("id",query);}else params.set("q",query);}if(filters.status)params.set("status",filters.status);if(filters.role)params.set("role",filters.role);if(before!==undefined)params.set("before",String(before));return "/api/auth/admin/users"+(params.size?"?"+params:"");
}
export function decodeAdminUsers(raw:unknown,before?:number):AdminUsersPage|undefined{
 if(!record(raw)||raw.limit!==50||raw.scanLimit!==10000||typeof raw.asOf!=="string"||!Number.isFinite(Date.parse(raw.asOf))||!Array.isArray(raw.users)||raw.users.length>50||typeof raw.scanLimited!=="boolean"||raw.nextBefore!==undefined&&!id(raw.nextBefore)||raw.scanLimited&&raw.nextBefore===undefined)return;
 let last=before??Number.MAX_SAFE_INTEGER+1;const users:AdminUser[]=[];
 for(const row of raw.users){if(!record(row)||!id(row.id)||row.id>=last||typeof row.role!=="string"||!own(adminUserRoles,row.role)||typeof row.status!=="string"||!own(adminUserStatuses,row.status)||!optionalText(row.email,254)||!optionalText(row.displayName,80)||!optionalText(row.handle,32)||row.activatedAt!==undefined&&(typeof row.activatedAt!=="string"||!Number.isFinite(Date.parse(row.activatedAt)))||(row.status==="active")!==(row.activatedAt!==undefined))return;last=row.id;users.push({id:row.id,email:row.email as string|undefined,displayName:row.displayName as string|undefined,handle:row.handle as string|undefined,role:row.role as AdminUserRole,status:row.status as AdminUserStatus,activatedAt:row.activatedAt as string|undefined});}
 if(raw.nextBefore!==undefined&&((before!==undefined&&Number(raw.nextBefore)>=before)||users.length>0&&Number(raw.nextBefore)>last||!raw.scanLimited&&(users.length!==50||Number(raw.nextBefore)!==last)))return;
 return {users,asOf:raw.asOf,limit:50,scanLimit:10000,nextBefore:raw.nextBefore as number|undefined,scanLimited:raw.scanLimited};
}
