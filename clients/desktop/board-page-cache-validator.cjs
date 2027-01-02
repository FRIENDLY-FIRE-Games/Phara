"use strict";
// Exact bounded Board aggregate; no references/media/receipts/operation data.
const uuid=v=>typeof v==='string'&&/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(v)&&v!=='00000000-0000-0000-0000-000000000000';
const shape=(v,req,opt=[])=>v&&typeof v==='object'&&!Array.isArray(v)&&req.every(k=>Object.hasOwn(v,k))&&Object.keys(v).every(k=>req.includes(k)||opt.includes(k));
const integer=(v,min)=>Number.isSafeInteger(v)&&v>=min;
const bounded=(v,min,max)=>typeof v==='number'&&Number.isFinite(v)&&v>=min&&v<=max;
const colors=['sand','sky','mint','rose','slate'];
const kinds=['frame','group','sticky','text','shape','connector','stroke','media','reference','mind-map','table','kanban','timeline'];
const geo=v=>shape(v,['x','y','width','height','rotation'])&&bounded(v.x,-1e7,1e7)&&bounded(v.y,-1e7,1e7)&&bounded(v.width,0,1e7)&&v.width>0&&bounded(v.height,0,1e7)&&v.height>0&&bounded(v.rotation,-360,360);
const board=(v,space)=>shape(v,['id','spaceId','schema','generation','revision'])&&uuid(v.id)&&v.spaceId===space&&v.schema===1&&integer(v.generation,1)&&integer(v.revision,0);
const same=(a,b)=>a.id===b.id&&a.spaceId===b.spaceId&&a.schema===b.schema&&a.generation===b.generation&&a.revision===b.revision;
function boardPage(v,space){
 if(!shape(v,['snapshot','labels','lines']))return false;const s=v.snapshot;
 if(!shape(s,['board','access','objects'])||!board(s.board,space)||!shape(s.access,['canComment','canEdit'])||typeof s.access.canComment!=='boolean'||typeof s.access.canEdit!=='boolean'||!Array.isArray(s.objects)||s.objects.length>200)return false;
 const ids=new Map();let previous='';for(const o of s.objects){if(!shape(o,['id','boardId','kind','revision','geometry'],['parentId'])||!uuid(o.id)||o.id<=previous||o.boardId!==s.board.id||!kinds.includes(o.kind)||!integer(o.revision,1)||o.revision>s.board.revision||!geo(o.geometry)||Object.hasOwn(o,'parentId')&&!uuid(o.parentId))return false;previous=o.id;ids.set(o.id,o);}
 for(const o of ids.values()){let p=o,depth=0;while(p.parentId){p=ids.get(p.parentId);if(!p||++depth>16||p.id===o.id)return false;}}
 const point=x=>shape(x,['x','y'])&&bounded(x.x,-1e7,1e7)&&bounded(x.y,-1e7,1e7);
 const endpoint=x=>shape(x,['point'])&&point(x.point)||shape(x,['anchor'])&&shape(x.anchor,['objectId','side'])&&ids.has(x.anchor.objectId)&&['top','right','bottom','left'].includes(x.anchor.side);
 for(const kind of ['labels','lines']){const p=v[kind];if(!shape(p,['board','kind','labels','lines'])||p.kind!==kind||!board(p.board,space)||!same(p.board,s.board)||!Array.isArray(p.labels)||!Array.isArray(p.lines)||p[kind].length>32||p[kind==='labels'?'lines':'labels'].length!==0)return false;previous='';
  for(const item of p[kind])if(kind==='labels'){if(!shape(item,['objectId','label','color'])||!ids.has(item.objectId)||item.objectId<=previous||typeof item.label!=='string'||Array.from(item.label).length>500||Buffer.byteLength(item.label)>2000||/[\x00-\x09\x0b-\x1f\x7f-\x9f]/.test(item.label)||!colors.includes(item.color))return false;previous=item.objectId;}else{if(!shape(item,['id','revision','from','to','color','arrow'])||!uuid(item.id)||item.id<=previous||ids.has(item.id)||!integer(item.revision,1)||item.revision>s.board.revision||!endpoint(item.from)||!endpoint(item.to)||!colors.includes(item.color)||typeof item.arrow!=='boolean'||item.from.anchor&&item.to.anchor&&item.from.anchor.objectId===item.to.anchor.objectId||item.from.point&&item.to.point&&item.from.point.x===item.to.point.x&&item.from.point.y===item.to.point.y)return false;previous=item.id;}
 }
 return true;
}
module.exports={boardPage};
