import type {AuditEvent} from "./audit.js";
export const auditModules={security:"Аккаунты и безопасность",integrations:"Интеграции и CLI",workspace:"Пространства и команды",documents:"Документы",tasks:"Задачи",agents:"Агенты",emoji:"Эмодзи",other:"Другие"} as const;
export type AuditModule=keyof typeof auditModules;
export type AuditDays=1|7|30|90;
export type AuditFilters={days:AuditDays;action:string;actor:string;module:string};
export type AdminAuditEntry=AuditEvent&{module:AuditModule};
export type AdminAuditPage={events:AdminAuditEntry[];asOf:string;days:AuditDays;limit:number;scanLimit:number;nextBefore?:number;scanLimited:boolean;truncated:boolean};
const modules=Object.keys(auditModules),code=/^[a-z][a-z0-9._-]{0,99}$/;
const id=(n:unknown):n is number=>typeof n==="number"&&Number.isSafeInteger(n)&&n>0;
const record=(v:unknown):v is Record<string,unknown>=>!!v&&typeof v==="object"&&!Array.isArray(v);
const safeLabel=(v:unknown):v is string=>typeof v==="string"&&[...v].length<=160;
const optID=(v:unknown)=>v===undefined||id(v);
const optLabel=(v:unknown)=>v===undefined||safeLabel(v);
export function auditQuery(filters:AuditFilters,before?:number,exporting=false):string|undefined{
 if(![1,7,30,90].includes(filters.days)||filters.action!==""&&!code.test(filters.action)||filters.module!==""&&!modules.includes(filters.module)||before!==undefined&&!id(before)||exporting&&before!==undefined)return;
 const actor=filters.actor.trim().normalize("NFC");if([...actor].length>100||/[\p{Cc}\p{Cf}\p{Cs}]/u.test(actor))return;
 const q=new URLSearchParams({days:String(filters.days)});if(filters.action)q.set("action",filters.action);if(filters.module)q.set("module",filters.module);if(actor){if(/^\d+$/.test(actor)){const numeric=Number(actor);if(!id(numeric)||String(numeric)!==actor)return;q.set("actorId",actor);}else q.set("actorName",actor);}if(before!==undefined)q.set("before",String(before));if(exporting)q.set("export","1");return "/api/auth/admin/audit?"+q.toString();
}
export function decodeAdminAudit(raw:unknown,filters:AuditFilters,before?:number,exporting=false):AdminAuditPage|undefined{
 const limit=exporting?1000:50;if(!record(raw)||raw.days!==filters.days||raw.limit!==limit||raw.scanLimit!==10000||!Array.isArray(raw.events)||raw.events.length>limit||typeof raw.asOf!=="string"||!Number.isFinite(Date.parse(raw.asOf))||typeof raw.scanLimited!=="boolean"||typeof raw.truncated!=="boolean"||!optID(raw.nextBefore)||exporting&&raw.nextBefore!==undefined||!exporting&&raw.truncated||!exporting&&raw.scanLimited&&raw.nextBefore===undefined||exporting&&raw.scanLimited&&!raw.truncated)return;
 const events:AdminAuditEntry[]=[],until=Date.parse(raw.asOf),cutoff=until-filters.days*86400000;let last=before??Number.MAX_SAFE_INTEGER+1;
 for(const row of raw.events){if(!record(row)||!id(row.id)||row.id>=last||typeof row.at!=="string"||!Number.isFinite(Date.parse(row.at))||Date.parse(row.at)>until||Date.parse(row.at)<cutoff||typeof row.action!=="string"||!code.test(row.action)||typeof row.module!=="string"||!modules.includes(row.module)||!(["web","cli","console","agent","unknown"] as unknown[]).includes(row.origin)||!(["success","denied","unknown"] as unknown[]).includes(row.outcome)||!optID(row.actorId)||!optID(row.spaceId)||!optID(row.objectId)||!optID(row.relatedId)||!optLabel(row.actor)||!optLabel(row.space)||row.objectKind!==undefined&&(typeof row.objectKind!=="string"||!code.test(row.objectKind))||row.role!==undefined&&!(["reader","editor","leader","member"] as unknown[]).includes(row.role))return;
  last=row.id;events.push({id:row.id,at:row.at,action:row.action,module:row.module as AuditModule,origin:row.origin as AuditEvent["origin"],outcome:row.outcome as AuditEvent["outcome"],actorId:row.actorId as number|undefined,actor:row.actor as string|undefined,spaceId:row.spaceId as number|undefined,space:row.space as string|undefined,objectId:row.objectId as number|undefined,relatedId:row.relatedId as number|undefined,objectKind:row.objectKind as string|undefined,role:row.role as string|undefined});
 }
 if(raw.nextBefore!==undefined&&((before!==undefined&&Number(raw.nextBefore)>=before)||events.length>0&&Number(raw.nextBefore)>last||!raw.scanLimited&&(events.length!==limit||Number(raw.nextBefore)!==last)))return;
 return {events,asOf:raw.asOf,days:filters.days,limit,scanLimit:10000,nextBefore:raw.nextBefore as number|undefined,scanLimited:raw.scanLimited,truncated:raw.truncated};
}
// CSV is data, never a spreadsheet expression. Neutralize formula prefixes
// after whitespace/control characters, then quote all cells and escape quotes.
export function auditCSVCell(value:string|number|boolean|undefined){if(value===undefined)return '""';let text=String(value).replace(/[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]/g,"\uFFFD");if(typeof value==="string"&&(/^[\s\p{Cf}\uFFFD]*[=+\-@]/u.test(text)||/^[\t\r\n]/.test(text)))text="'"+text;return '"'+text.replaceAll('"','""')+'"';}
const columns=["id","at","module","action","actorId","actor","spaceId","space","origin","outcome","objectKind","objectId","relatedId","role"] as const;
export type AuditExportScope={kind:"filter"}|{kind:"page";before?:number};
export function auditExport(page:AdminAuditPage,filters:AuditFilters,format:"csv"|"json",scope:AuditExportScope={kind:"filter"}){
 // A current-page export is a fresh read of that cursor, never a claim to
 // contain the full filter window if rows before/after it may exist.
 const before=scope.kind==="page"?scope.before:undefined;
 const completeFilter=scope.kind==="filter"?!page.truncated:before===undefined&&page.nextBefore===undefined&&!page.scanLimited;
 const partial=!completeFilter;
 const name="phara-audit-"+new Date(page.asOf).toISOString().slice(0,10)+(scope.kind==="page"?"-page":"")+(partial?"-partial":"")+"."+format;
 // Do not copy arbitrary user-entered search text into the file. The filter
 // type and bounded date/module are enough to describe its coverage.
 const filterMetadata={days:filters.days,module:filters.module||"all",actionFiltered:!!filters.action,actorFilter:!filters.actor?"none":/^\d+$/.test(filters.actor)?"id":"name"};
 const metadata={schemaVersion:1,eventCount:page.events.length,scope:scope.kind,completeFilter,asOf:page.asOf,filters:filterMetadata,limit:page.limit,scanLimit:page.scanLimit,scanLimited:page.scanLimited,truncated:partial,before:before??null,nextBefore:scope.kind==="page"?page.nextBefore??null:null,redaction:"audit-metadata-only; labels and IDs included; no raw audit payload or credential fields"};
 // Whitelist again here: never copy unrecognized fields from a response even
 // if a caller bypasses the response decoder.
 const events=page.events.map(row=>Object.fromEntries(columns.filter(c=>row[c]!==undefined).map(c=>[c,row[c]])));
 if(format==="json")return {name,type:"application/json",text:JSON.stringify({...metadata,events},null,2)+"\n"};
 // A uniform manifest record precedes event records, even with zero matches.
 // A CSV parser can differentiate the record types without guessing from a
 // file name, and all cells use the same formula-injection guard.
 const metaColumns=["scope","completeFilter","asOf","days","moduleFilter","actionFiltered","actorFilter","limit","scanLimit","scanLimited","truncated","before","nextBefore","schemaVersion","eventCount","redaction"] as const;
 const metaValues=[metadata.scope,metadata.completeFilter,metadata.asOf,filterMetadata.days,filterMetadata.module,filterMetadata.actionFiltered,filterMetadata.actorFilter,metadata.limit,metadata.scanLimit,metadata.scanLimited,metadata.truncated,metadata.before??undefined,metadata.nextBefore??undefined,metadata.schemaVersion,metadata.eventCount,metadata.redaction];
 const csvRow=(cells:(string|number|boolean|undefined)[])=>cells.map(auditCSVCell).join(",");
 return {name,type:"text/csv;charset=utf-8",text:"\uFEFF"+[csvRow(["recordType",...metaColumns,...columns]),csvRow(["manifest",...metaValues,...columns.map(()=>undefined)]),...events.map(row=>csvRow(["event",...metaColumns.map(()=>undefined),...columns.map(c=>row[c])]))].join("\r\n")+"\r\n"};
}
