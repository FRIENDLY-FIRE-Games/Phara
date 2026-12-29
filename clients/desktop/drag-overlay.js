"use strict";
const ghost=document.getElementById("ghost"),target=document.getElementById("target"),caption=document.getElementById("caption");
function place(node,r){node.style.left=r.x+"px";node.style.top=r.y+"px";node.style.width=r.width+"px";node.style.height=r.height+"px";}
window.pharaDragDisplay.onPreview(value=>{
 if(!value){ghost.hidden=true;target.hidden=true;ghost.classList.remove("returning");caption.textContent="";return;}
 document.documentElement.dataset.theme=value.theme==="light"?"light":"dark";
 caption.textContent=value.caption;
 target.hidden=!value.indicator;
 if(value.indicator){place(target,value.indicator);target.dataset.kind=value.indicator.kind;}
 if(value.phase==="return"){ghost.classList.add("returning");place(ghost,value.source);}
 else {ghost.classList.remove("returning");place(ghost,value.clone);}
 ghost.hidden=false;
});
