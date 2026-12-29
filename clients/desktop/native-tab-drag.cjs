const Dock=require("./dock-layout.cjs");
const number=value=>Number.isFinite(value);
const rect=(value,width,height,limit=false)=>{
 if(!value||![value.x,value.y,value.width,value.height].every(number)||value.width<=0||value.height<=0||
    value.x<0||value.y<0||value.x+value.width>width+1||value.y+value.height>height+1||
    limit&&(value.width>220||value.height>64))return null;
 return {x:value.x,y:value.y,width:value.width,height:value.height};
};
function sameOrder(original,next){const shape=layout=>Dock.groups(layout.root).map(g=>[g.id,g.tabs]);return JSON.stringify(shape(original))===JSON.stringify(shape(next));}
function candidate(original,tabId,targetId,placement,index,width,height,header){
 if(targetId===null)return null;
 try{
  const next=Dock.moveTab(original,tabId,targetId,placement,index);
  if(sameOrder(original,next)||placement!=="center"&&!Dock.fits(next,width,height-header))return null;
  const geometry=Dock.computeLayout(next,width,height,header,tabId);
  const target=geometry.panes.find(p=>p.tabs.includes(tabId));
  return {next,pane:target?.rect||null,reordering:placement==="center"&&Dock.groupForTab(original,tabId)?.id===targetId};
 }catch{return null;}
}
function visual(input,width,height,accepted,kind){
 if(!input||!number(width)||!number(height))return null;
 const source=rect(input.source,width,height,true);
 if(!source||![input.x,input.y,input.gripX,input.gripY].every(number)||
   input.x < -width||input.x > 2*width||input.y < -height||input.y > 2*height||input.gripX<0||input.gripY<0||
   input.gripX>source.width||input.gripY>source.height)return null;
 const clone={x:Math.max(0,Math.min(width-source.width,input.x-input.gripX)),y:Math.max(0,Math.min(height-source.height,input.y-input.gripY)),width:source.width,height:source.height};
 let indicator=null;
 if(accepted&&(accepted.reordering||kind==="insert")){
   const line=rect(input.indicator,width,height);
   if(line&&line.width<=6&&line.height<=64)indicator={...line,kind:"insert"};
 }else if(accepted?.pane){
   const pane=rect(accepted.pane,width,height);if(pane)indicator={...pane,kind:"pane"};
 }
 return {source,clone,indicator};
}
function requireOverlay(existing,create,cancel){
 try{const value=existing||create();if(!value)throw Error("native-drag-overlay-unavailable");return value;}
 catch(error){cancel();throw error;}
}
module.exports={candidate,visual,sameOrder,requireOverlay};
