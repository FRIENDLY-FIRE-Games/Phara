(function(root){
  "use strict";
  const DEFAULT=120,MIN_PREFERRED=100,MAX_PREFERRED=240,MIN_TAB=44,COMPACT=72,GAP=3,PLUS=29;
  const valid=value=>Number.isSafeInteger(value)&&value>=MIN_PREFERRED&&value<=MAX_PREFERRED;
  const preferred=value=>valid(value)?value:DEFAULT;
  const countOf=value=>Number.isSafeInteger(value)&&value>0?value:0;
  function desired(count,value){count=countOf(count);return count?count*preferred(value)+count*GAP+PLUS:28+GAP+PLUS;}
  // available is the actual strip viewport budget after the pinned plus and gap.
  function layout(count,value,available){count=countOf(count);available=Math.max(0,Math.floor(Number.isFinite(available)?available:0));const ideal=preferred(value),gaps=Math.max(0,count-1)*GAP;
    if(!count)return {width:ideal,strip:Math.min(28,available),overflow:false};
    const width=Math.max(MIN_TAB,Math.min(ideal,Math.floor((available-gaps)/count))),content=count*width+gaps;
    return {width,strip:Math.min(content,available),overflow:content>available};
  }
  const api=Object.freeze({DEFAULT,MIN_TAB,COMPACT,GAP,PLUS,valid,preferred,desired,layout});
  if(typeof module!=="undefined"&&module.exports)module.exports=api;else root.PharaTabWidth=api;
})(globalThis);
