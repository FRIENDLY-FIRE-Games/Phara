// TEST-ONLY rank algorithm. No application import or production route.
export const STEP=1024n,MAX=9_000_000_000_000_000n;
const sorted=items=>[...items].sort((a,b)=>a.rank<b.rank?-1:a.rank>b.rank?1:a.id.localeCompare(b.id));
export function reorderVisible(full,visible,source,anchor,side){
  if(!["before","after"].includes(side)||source===anchor||!visible.includes(source)||!visible.includes(anchor)||new Set(full).size!==full.length||new Set(visible).size!==visible.length||visible.some(id=>!full.includes(id)))return;
  const selected=full.filter(id=>visible.includes(id)).filter(id=>id!==source),index=selected.indexOf(anchor);
  selected.splice(index+(side==="after"?1:0),0,source);
  let i=0;return full.map(id=>visible.includes(id)?selected[i++]:id);
}
export function moveRank(buckets,{source,destination,id,anchor,side,sourceVersion,destVersion,visible}){
  const from=buckets[source],to=buckets[destination],sameBucket=source===destination,allowed=visible??(()=>true);
  if(!from||!to||!Number.isSafeInteger(sourceVersion)||!Number.isSafeInteger(destVersion)||from.version!==sourceVersion||to.version!==destVersion)return {status:"conflict"};
  if(!["before","after","append"].includes(side)||(side==="append")!==(anchor===null)||id===anchor||!allowed(id)||anchor!==null&&!allowed(anchor))return {status:"invalid"};
  // Validate persisted invariants before calculating; no duplicate IDs/ranks or
  // hidden/incompatible foreign anchors are silently reinterpreted.
  const all=[...from.items,...(sameBucket?[]:to.items)];
  if(new Set(all.map(x=>x.id)).size!==all.length||[from,to].some(b=>new Set(b.items.map(x=>x.rank)).size!==b.items.length||b.items.some(x=>typeof x.rank!=="bigint"||x.rank<=0n||x.rank>=MAX)))return {status:"invalid"};
  const item=from.items.find(x=>x.id===id);if(!item)return {status:"invalid"};
  let target=sorted(to.items).filter(x=>x.id!==id);
  const position=anchor===null?target.length:target.findIndex(x=>x.id===anchor);
  if(position<0)return {status:"invalid"};
  const index=position+(side==="after"?1:0),left=()=>target[index-1]?.rank??0n,right=()=>target[index]?.rank??MAX;
  if(sameBucket&&left()<item.rank&&item.rank<right())return {status:"noop"};
  let rebalanced=false;
  if(right()-left()<=1n){
    if(BigInt(target.length+1)*STEP>=MAX)return {status:"overflow"};
    target=target.map((x,i)=>({...x,rank:BigInt(i+1)*STEP}));rebalanced=true;
  }
  const rank=index===target.length&&left()+STEP<MAX?left()+STEP:left()+(right()-left())/2n;
  if(rank<=left()||rank>=right())return {status:"overflow"};
  target.splice(index,0,{...item,rank});
  const result={...buckets,[destination]:{version:to.version+1,items:target}};
  if(source!==destination)result[source]={version:from.version+1,items:from.items.filter(x=>x.id!==id)};
  return {status:"moved",result,rebalanced};
}
