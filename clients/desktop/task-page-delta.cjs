'use strict';
// Transport only. The caller must independently verify the full reconstructed
// exact representation against the live scoped ETag and authorize before display.
const crypto=require('node:crypto'),HEADER='X-Phara-Task-Delta',MAX_BODY=1024*1024,MAX_HINT=16384,MAX_ROWS=50;
const idOK=v=>typeof v==='string'&&/^[1-9][0-9]{0,15}$/.test(v)&&Number.isSafeInteger(Number(v))&&String(Number(v))===v;
const hash=s=>crypto.createHash('sha256').update(s,'utf8').digest('hex');
const shape=(v,required,optional=[])=>v&&typeof v==='object'&&!Array.isArray(v)&&Object.getPrototypeOf(v)===Object.prototype&&required.every(k=>Object.hasOwn(v,k))&&Object.keys(v).every(k=>required.includes(k)||optional.includes(k));
function text(raw){if(!Buffer.isBuffer(raw)||raw.length>MAX_BODY)throw Error('task-delta-size');return new TextDecoder('utf-8',{fatal:true,ignoreBOM:true}).decode(raw);}
function whitespace(s,i){while(i<s.length&&/[\x20\t\r\n]/.test(s[i]))i++;return i;}
function stringEnd(s,i){if(s[i]!=='"')throw Error('task-delta-string');for(i++;i<s.length;i++){if(s[i]==='\\'){i++;continue;}if(s[i]==='"')return i+1;}throw Error('task-delta-string');}
function valueEnd(s,i){i=whitespace(s,i);if(s[i]==='"')return stringEnd(s,i);const start=i;if(s[i]==='['||s[i]==='{'){const stack=[s[i++]];while(i<s.length&&stack.length){const c=s[i];if(c==='"'){i=stringEnd(s,i);continue;}if(c==='['||c==='{')stack.push(c);else if(c===']'||c==='}'){if(stack.pop()!==(c===']'?'[':'{'))throw Error('task-delta-nesting');}i++;}if(stack.length)throw Error('task-delta-nesting');return i;}
 while(i<s.length&&!/[\x20\t\r\n,\]}]/.test(s[i]))i++;if(i===start)throw Error('task-delta-value');return i;}
function property(s,start,end,want){let i=whitespace(s,start),found;if(s[i++]!=='{')throw Error('task-delta-object');i=whitespace(s,i);if(s[i]==='}')return;
 while(i<end){const kEnd=stringEnd(s,i),key=JSON.parse(s.slice(i,kEnd));i=whitespace(s,kEnd);if(s[i++]!==':')throw Error('task-delta-colon');const a=whitespace(s,i),b=valueEnd(s,a);if(key===want){if(found)throw Error('task-delta-duplicate');found=[a,b];}i=whitespace(s,b);if(s[i]==='}'){if(i+1!==end)throw Error('task-delta-object');return found;}if(s[i++]!==',')throw Error('task-delta-comma');i=whitespace(s,i);}
 throw Error('task-delta-object');}
function rows(s,start,end){let i=whitespace(s,start),out=new Map();if(s[i++]!=='[')throw Error('task-delta-array');i=whitespace(s,i);if(s[i]===']'&&i+1===end)return out;
 while(i<end){const stop=valueEnd(s,i),raw=s.slice(i,stop),v=JSON.parse(raw),id=String(v?.id);if(!v||typeof v.id!=='number'||!idOK(id)||out.has(id)||out.size>=MAX_ROWS)throw Error('task-delta-row');out.set(id,raw);i=whitespace(s,stop);if(s[i]===']'){if(i+1!==end)throw Error('task-delta-array');return out;}if(s[i++]!==',')throw Error('task-delta-comma');i=whitespace(s,i);}
 throw Error('task-delta-array');}
function extract(raw){const s=text(raw),tasks=property(s,0,s.length,'tasks'),board=property(s,0,s.length,'board');if(!tasks||!board)throw Error('task-delta-cohort');const cards=property(s,board[0],board[1],'cards');if(!cards||tasks[1]>cards[0])throw Error('task-delta-cohort');return {tasks:rows(s,...tasks),cards:rows(s,...cards)};}
function hints(raw){try{const prior=extract(raw),header=Buffer.from(JSON.stringify([prior.tasks,prior.cards].map(m=>[...m].map(([id,row])=>[id,hash(row)]))),'utf8').toString('base64url');return header.length<=MAX_HINT?header:undefined;}catch{return undefined;}}
function reconstruct(priorRaw,wireRaw){try{const prior=extract(priorRaw),wire=JSON.parse(text(wireRaw));if(!shape(wire,['version','parts','tasks','cards'])||wire.version!==1||!Array.isArray(wire.parts)||wire.parts.length!==3||!wire.parts.every(p=>typeof p==='string'))return;
 function ordered(list,old){if(!Array.isArray(list)||list.length>MAX_ROWS)throw Error('task-delta-rows');const seen=new Set(),out=[];for(const row of list){if(!shape(row,['id'],['body'])||!idOK(row.id)||seen.has(row.id))throw Error('task-delta-rows');seen.add(row.id);const raw=Object.hasOwn(row,'body')?row.body:old.get(row.id);if(typeof raw!=='string'||raw.length>MAX_BODY)throw Error('task-delta-row');const body=JSON.parse(raw);if(typeof body?.id!=='number'||String(body.id)!==row.id)throw Error('task-delta-row');out.push(raw);}return out.join(',');}
 const raw=Buffer.from(wire.parts[0]+ordered(wire.tasks,prior.tasks)+wire.parts[1]+ordered(wire.cards,prior.cards)+wire.parts[2],'utf8');if(raw.length>MAX_BODY)return;const current=extract(raw);if([...current.tasks.keys()].join(',')!==wire.tasks.map(x=>x.id).join(',')||[...current.cards.keys()].join(',')!==wire.cards.map(x=>x.id).join(','))return;return raw;
 }catch{return undefined;}}
module.exports={HEADER,hints,reconstruct};
