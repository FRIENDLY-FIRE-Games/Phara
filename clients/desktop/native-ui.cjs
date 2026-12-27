const fs=require("node:fs/promises");
const path=require("node:path");
const {createHash}=require("node:crypto");
const {sameOrigin,requestAllowed}=require("./server-url.cjs");
const {partition}=require("./registry.cjs");
const HTML=new Set(["/","/messenger/"]);
const MIMES=new Set(["text/html","text/javascript","text/css","image/svg+xml","application/json","font/woff2"]);
const apiPath=p=>p.startsWith("/api/")&&!p.includes("//")&&!/%(?:2[eEfF]|5[cC]|25)/i.test(p);
function bundledPartition(server) { partition(server); return "persist:phara-bundled-v1-"+server.profileId; }
function canNavigate(url,origin) {return sameOrigin(url,origin)&&HTML.has(new URL(url).pathname);}
function allowRequest(url,origin,type,assets){
  if(type==="mainFrame")return canNavigate(url,origin);
  if(type==="subFrame")return false;
  if(!requestAllowed(url,origin,type))return false;
  const parsed=new URL(url);
  if(parsed.protocol==="wss:")return apiPath(parsed.pathname);
  if(parsed.protocol!=="https:")return ["image","font","media"].includes(type);
  return assets.has(parsed.pathname)||apiPath(parsed.pathname)&&["xhr","image","media","other","ping"].includes(type);
}
function csp(origin){
  return ["default-src 'none'",`script-src ${origin}/app.js ${origin}/messenger/app.js ${origin}/messenger/voice-shell.js`,
    `style-src ${origin}/app.css ${origin}/messenger/messenger.css ${origin}/messenger/message-actions.css ${origin}/messenger/voice-panel.css ${origin}/messenger/voice-social.css`,
    `connect-src ${origin} wss://${new URL(origin).host}`,"img-src 'self' data: blob:","font-src 'self'","media-src 'self' blob: data:","worker-src 'none'","object-src 'none'","frame-src 'none'","frame-ancestors 'none'","base-uri 'none'","form-action 'self'"].join("; ");
}
async function readBundle(root){
  const manifest=JSON.parse(await fs.readFile(path.join(root,"manifest.json"),"utf8"));
  if(manifest.schema!==1||!Array.isArray(manifest.assets)||manifest.assets.length!==23)throw Error("native-ui-manifest");
  const assets=new Map();
  for(const item of manifest.assets){
    if(!/^\/(?:[A-Za-z0-9._/-]+)?$/.test(item.route)||item.route.includes("..")||item.route.includes("//")||
      !/^(?:messenger\/)?[a-z][a-z0-9.-]+$/.test(item.file)||item.file.includes("..")||!MIMES.has(item.mime)||
      !Number.isSafeInteger(item.size)||item.size<1||item.size>32*1024*1024||assets.has(item.route)||apiPath(item.route))throw Error("native-ui-manifest");
    const bytes=await fs.readFile(path.join(root,item.file));
    if(bytes.length!==item.size||createHash("sha256").update(bytes).digest("hex")!==item.sha256)throw Error("native-ui-integrity");
    assets.set(item.route,{bytes,mime:item.mime});
  }
  if([...HTML].some(route=>assets.get(route)?.mime!=="text/html"))throw Error("native-ui-pages");
  return assets;
}
const blocked=()=>new Response(null,{status:404,headers:{"Cache-Control":"no-store","X-Content-Type-Options":"nosniff"}});
function nativeHandler(ses,origin,assets){
  return async request=>{
    if(!sameOrigin(request.url,origin)||(request.initiatorOrigin&&request.initiatorOrigin!==origin&&request.initiatorOrigin!=="null"))return blocked();
    const url=new URL(request.url),asset=assets.get(url.pathname);
    if(asset){
      if(!["GET","HEAD"].includes(request.method))return blocked();
      const headers={"Content-Type":asset.mime,"Content-Length":String(asset.bytes.length),"Cache-Control":"no-store","X-Content-Type-Options":"nosniff","Referrer-Policy":"no-referrer"};
      if(asset.mime==="text/html")headers["Content-Security-Policy"]=csp(origin);
      return new Response(request.method==="HEAD"?null:asset.bytes,{headers});
    }
    if(!apiPath(url.pathname)||request.mode==="navigate")return blocked();
    const options={bypassCustomProtocolHandlers:true,redirect:"error",credentials:request.credentials==="omit"?"omit":"include"};
    // Chromium protocol Requests carry the browser-owned initiatorOrigin, but
    // omit Origin on same-origin POST. Reconstitute it only for the selected
    // verified bundle origin (no missing/opaque/cross-origin initiator), never
    // from a renderer-provided header. This preserves the server's CSRF check.
    if(!["GET","HEAD"].includes(request.method)){
      const supplied=request.headers.get("origin");
      if(request.initiatorOrigin!==origin||!["cors","same-origin"].includes(request.mode)||supplied!==null&&supplied!==origin)return blocked();
      options.headers=new Headers(request.headers);options.headers.set("Origin",origin);
    }
    try {return await ses.fetch(request,options);}
    catch{return new Response(null,{status:502,headers:{"Cache-Control":"no-store"}});}
  };
}
module.exports={readBundle,bundledPartition,canNavigate,allowRequest,nativeHandler};
