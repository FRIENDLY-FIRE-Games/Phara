const {randomUUID}=require("node:crypto");
const MAX_GROUPS=8, GAP=7, PANE_HEADER=34, MIN_WIDTH=230, MIN_HEIGHT=180;
const uuid=value=>typeof value==="string"&&/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/.test(value);
function stack(tabs=[],activeTabId=tabs[0]||null,id=randomUUID()){return {kind:"group",id,tabs:[...tabs],activeTabId:tabs.includes(activeTabId)?activeTabId:tabs[0]||null};}
function defaultLayout(tabs,active){const root=stack(tabs,active);return {primaryGroupId:root.id,root};}
function groups(node){return node.kind==="group"?[node]:[...groups(node.first),...groups(node.second)];}
function groupById(layout,id){return groups(layout.root).find(group=>group.id===id);}
function groupForTab(layout,id){return groups(layout.root).find(group=>group.tabs.includes(id));}
function splitById(node,id){if(node.kind==="group")return;return node.id===id?node:splitById(node.first,id)||splitById(node.second,id);}
function setActive(layout,id){const group=groupForTab(layout,id);if(!group)throw new Error("unknown-tab");group.activeTabId=id;}
function sanitizeLayout(input,tabs,active){
  // Old registries have no layout. Invalid/corrupted layout resets only the arrangement,
  // never existing server identities, cookie profiles, nor tab descriptors.
  try{
    if(!input||!uuid(input.primaryGroupId))throw new Error();
    const nodes=new Set(),seenTabs=new Set(),known=new Set(tabs);let count=0;
    function read(node,depth){
      if(!node||depth>MAX_GROUPS||!uuid(node.id)||nodes.has(node.id))throw new Error();nodes.add(node.id);
      if(node.kind==="group"){
        if(++count>MAX_GROUPS||!Array.isArray(node.tabs)||node.tabs.length>tabs.length||(!node.tabs.length&&node.id!==input.primaryGroupId))throw new Error();
        for(const id of node.tabs){if(!known.has(id)||seenTabs.has(id))throw new Error();seenTabs.add(id);}
        return stack(node.tabs,node.activeTabId,node.id);
      }
      if(node.kind!=="split"||!["x","y"].includes(node.axis)||!Number.isFinite(node.ratio)||node.ratio<0.05||node.ratio>0.95)throw new Error();
      return {kind:"split",id:node.id,axis:node.axis,ratio:node.ratio,first:read(node.first,depth+1),second:read(node.second,depth+1)};
    }
    const root=read(input.root,1),layout={primaryGroupId:input.primaryGroupId,root};
    if(!groupById(layout,input.primaryGroupId)||seenTabs.size!==known.size)throw new Error();
    if(active)setActive(layout,active);return layout;
  }catch{return defaultLayout(tabs,active);}
}
function replace(node,id,replacement){if(node.id===id)return replacement;if(node.kind==="group")return node;node.first=replace(node.first,id,replacement);node.second=replace(node.second,id,replacement);return node;}
function removeEmpty(node,primaryId){
  if(node.kind==="group")return node.tabs.length||node.id===primaryId?node:null;
  node.first=removeEmpty(node.first,primaryId);node.second=removeEmpty(node.second,primaryId);
  return !node.first?node.second:!node.second?node.first:node;
}
function removeFrom(group,id){const at=group.tabs.indexOf(id);if(at<0)throw new Error("unknown-tab");group.tabs.splice(at,1);if(group.activeTabId===id)group.activeTabId=group.tabs[Math.min(at,group.tabs.length-1)]||null;}
function addTab(layout,id){const group=groupById(layout,layout.primaryGroupId);if(groupForTab(layout,id))throw new Error("duplicate-tab");group.tabs.push(id);group.activeTabId=id;}
function removeTab(layout,id){const group=groupForTab(layout,id);if(!group)throw new Error("unknown-tab");removeFrom(group,id);layout.root=removeEmpty(layout.root,layout.primaryGroupId);return group;}
function moveTab(original,tabId,targetId,placement,index){
  if(!["center","left","right","top","bottom"].includes(placement))throw new Error("invalid-dock");
  const layout=structuredClone(original),source=groupForTab(layout,tabId),target=groupById(layout,targetId);
  if(!source||!target)throw new Error("unknown-tab");
  if(placement==="center"){
    if(!Number.isSafeInteger(index)||index<0||index>target.tabs.length)throw new Error("invalid-dock");
    const before=source===target?source.tabs.indexOf(tabId):-1;
    removeFrom(source,tabId);const offset=before>=0&&before<index?index-1:index;
    target.tabs.splice(Math.min(offset,target.tabs.length),0,tabId);target.activeTabId=tabId;
    layout.root=removeEmpty(layout.root,layout.primaryGroupId);return layout;
  }
  if(source===target&&source.tabs.length===1&&source.id!==layout.primaryGroupId)throw new Error("dock-same-pane");
  removeFrom(source,tabId);layout.root=removeEmpty(layout.root,layout.primaryGroupId);
  if(groups(layout.root).length>=MAX_GROUPS)throw new Error("dock-limit");
  const docked=stack([tabId],tabId),side=placement==="left"||placement==="top",axis=placement==="left"||placement==="right"?"x":"y";
  const split={kind:"split",id:randomUUID(),axis,ratio:.5,first:side?docked:target,second:side?target:docked};
  layout.root=replace(layout.root,target.id,split);return layout;
}
function minSize(node){if(node.kind==="group")return {width:MIN_WIDTH,height:MIN_HEIGHT};const a=minSize(node.first),b=minSize(node.second);return node.axis==="x"?{width:a.width+b.width+GAP,height:Math.max(a.height,b.height)}:{width:Math.max(a.width,b.width),height:a.height+b.height+GAP};}
function fits(layout,width,height){const min=minSize(layout.root);return width>=min.width&&height>=min.height;}
function computeLayout(layout,width,height,header,active){
  const bounds={x:0,y:header,width:Math.max(0,Math.floor(width)),height:Math.max(0,Math.floor(height-header))};
  const all=groups(layout.root),collapsed=all.length>1&&!fits(layout,bounds.width,bounds.height);
  const panes=[],splitters=[],showHeaders=all.length>1;
  function leaf(group,rect){const h=showHeaders?PANE_HEADER:0;panes.push({id:group.id,tabs:[...group.tabs],activeTabId:group.activeTabId,rect,content:{x:rect.x,y:rect.y+h,width:rect.width,height:Math.max(0,rect.height-h)},
      primary:group.id===layout.primaryGroupId,focused:group.tabs.includes(active),header:h});}
  function walk(node,rect){
    if(node.kind==="group"){leaf(node,rect);return;}
    const horizontal=node.axis==="x",extent=(horizontal?rect.width:rect.height)-GAP,a=minSize(node.first),b=minSize(node.second);
    const minA=horizontal?a.width:a.height,minB=horizontal?b.width:b.height;
    const lower=Math.min(1,minA/extent),upper=Math.max(0,1-minB/extent),ratio=Math.max(lower,Math.min(upper,node.ratio));
    const first=Math.max(0,Math.round(extent*ratio)),second=Math.max(0,extent-first);
    const r1=horizontal?{...rect,width:first}:{...rect,height:first};
    const r2=horizontal?{x:rect.x+first+GAP,y:rect.y,width:second,height:rect.height}:{x:rect.x,y:rect.y+first+GAP,width:rect.width,height:second};
    splitters.push({id:node.id,axis:node.axis,ratio,minRatio:lower,maxRatio:upper,container:rect,rect:horizontal?{x:rect.x+first,y:rect.y,width:GAP,height:rect.height}:{x:rect.x,y:rect.y+first,width:rect.width,height:GAP}});
    walk(node.first,r1);walk(node.second,r2);
  }
  if(collapsed)leaf(groupForTab(layout,active)||groupById(layout,layout.primaryGroupId),bounds);else walk(layout.root,bounds);
  return {primaryGroupId:layout.primaryGroupId,groups:all.map(group=>({id:group.id,tabs:[...group.tabs],activeTabId:group.activeTabId,primary:group.id===layout.primaryGroupId})),panes,splitters,collapsed,bounds,gap:GAP,minPaneWidth:MIN_WIDTH,minPaneHeight:MIN_HEIGHT};
}
function resizeSplit(layout,id,ratio,geometry){
  if(!Number.isFinite(ratio))throw new Error("invalid-dock");const split=splitById(layout.root,id),visible=geometry.splitters.find(item=>item.id===id);
  if(!split||!visible)throw new Error("unknown-split");split.ratio=Math.max(.05,Math.min(.95,Math.max(visible.minRatio,Math.min(visible.maxRatio,ratio))));
}
function selections(layout){return Object.fromEntries(groups(layout.root).map(group=>[group.id,group.activeTabId]));}
function restoreSelections(layout,values){for(const group of groups(layout.root))if(group.tabs.includes(values[group.id]))group.activeTabId=values[group.id];}
module.exports={defaultLayout,sanitizeLayout,groupById,groupForTab,groups,setActive,addTab,removeTab,moveTab,minSize,fits,computeLayout,resizeSplit,selections,restoreSelections,MIN_WIDTH,MIN_HEIGHT,GAP,PANE_HEADER,MAX_GROUPS};
