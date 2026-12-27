export type DiagnosticProcess={state:"responding";uptimeSeconds?:number;goVersion?:string;goroutines?:number;heapBytes?:number;runtimeBytes?:number};
export type DiagnosticPool={max:number;total:number;acquired:number;idle:number;constructing:number;acquireCount?:number;canceledAcquireCount?:number};
export type DiagnosticSnapshot={asOf:string;process:DiagnosticProcess;readiness:"ready"|"unavailable"|"unknown";pool?:DiagnosticPool};
const record=(v:unknown):v is Record<string,unknown>=>!!v&&typeof v==="object"&&!Array.isArray(v);
const count=(v:unknown):v is number=>typeof v==="number"&&Number.isSafeInteger(v)&&v>=0;
const optionalCount=(v:unknown)=>v===undefined||count(v);
export function decodeDiagnostics(raw:unknown):DiagnosticSnapshot|undefined{
 if(!record(raw)||typeof raw.asOf!=="string"||raw.asOf.length>64||!Number.isFinite(Date.parse(raw.asOf))||!record(raw.process)||raw.process.state!=="responding"||!(["ready","unavailable","unknown"] as unknown[]).includes(raw.readiness))return;
 const p=raw.process;if(!optionalCount(p.uptimeSeconds)||!optionalCount(p.goroutines)||!optionalCount(p.heapBytes)||!optionalCount(p.runtimeBytes)||p.goVersion!==undefined&&(typeof p.goVersion!=="string"||!p.goVersion||p.goVersion.length>80||/[\p{Cc}\p{Cf}]/u.test(p.goVersion)))return;
 let pool:DiagnosticPool|undefined;if(raw.pool!==undefined){const v=raw.pool;if(!record(v)||!count(v.max)||v.max<1||!count(v.total)||v.total>v.max||!count(v.acquired)||!count(v.idle)||!count(v.constructing)||v.acquired+v.idle+v.constructing!==v.total||!optionalCount(v.acquireCount)||!optionalCount(v.canceledAcquireCount))return;pool={max:v.max,total:v.total,acquired:v.acquired,idle:v.idle,constructing:v.constructing,acquireCount:v.acquireCount as number|undefined,canceledAcquireCount:v.canceledAcquireCount as number|undefined};}
 return {asOf:raw.asOf,readiness:raw.readiness as DiagnosticSnapshot["readiness"],process:{state:"responding",uptimeSeconds:p.uptimeSeconds as number|undefined,goVersion:p.goVersion as string|undefined,goroutines:p.goroutines as number|undefined,heapBytes:p.heapBytes as number|undefined,runtimeBytes:p.runtimeBytes as number|undefined},pool};
}
const numberFormat=new Intl.NumberFormat("ru",{maximumFractionDigits:1});
export function diagnosticCount(value:number|undefined){return value===undefined?"Нет данных":numberFormat.format(value);}
export function diagnosticBytes(value:number|undefined){if(value===undefined)return "Нет данных";if(value<1024)return numberFormat.format(value)+" Б";if(value<1024*1024)return numberFormat.format(value/1024)+" КиБ";if(value<1024*1024*1024)return numberFormat.format(value/(1024*1024))+" МиБ";return numberFormat.format(value/(1024*1024*1024))+" ГиБ";}
export function diagnosticUptime(seconds:number|undefined){if(seconds===undefined)return "Нет данных";const days=Math.floor(seconds/86400),hours=Math.floor(seconds%86400/3600),minutes=Math.floor(seconds%3600/60),remain=seconds%60;return [days?`${days} д`:"",hours?`${hours} ч`:"",minutes?`${minutes} мин`:"",`${remain} с`].filter(Boolean).join(" ");}
