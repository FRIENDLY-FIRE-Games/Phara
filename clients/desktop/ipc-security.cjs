const {sameOrigin,cleanText}=require("./server-url.cjs");
const {safeSpace}=require("./registry.cjs");
const SHELL_URL="phara-shell://app/shell.html";
function trustedFrame(event,contents,expected){
  const frame=event.senderFrame;
  return Boolean(contents&&!contents.isDestroyed()&&event.sender===contents&&frame&&
    frame.processId===contents.mainFrame.processId&&frame.routingId===contents.mainFrame.routingId&&expected(frame.url));
}
function verifyShell(event,contents){if(!trustedFrame(event,contents,url=>url===SHELL_URL))throw new Error("untrusted-shell");}
function verifyGuest(event,entry,registry){
  if(!entry||!registry.get(entry.server.id)||!registry.tab(entry.server,entry.tab.id)||
    !trustedFrame(event,entry.view.webContents,url=>sameOrigin(url,entry.server.origin)))throw new Error("untrusted-frame");
  return entry;
}
function validEmojiPNG(value){
  if(typeof value!=="string"||value.length>8192||!/^[A-Za-z0-9+/]+={0,2}$/.test(value))return false;
  const data=Buffer.from(value,"base64"),allowed=new Set(["IHDR","IDAT","IEND","sRGB","pHYs","gAMA","cHRM","PLTE","tRNS"]);
  if(data.toString("base64")!==value||data.length<45||data.subarray(0,8).toString("hex")!=="89504e470d0a1a0a")return false;
  let image=false,header=false;
  for(let offset=8;offset+12<=data.length;){
    const length=data.readUInt32BE(offset),type=data.toString("ascii",offset+4,offset+8),end=offset+12+length;
    if(end>data.length||!allowed.has(type))return false;
    if(!header){if(type!=="IHDR"||length!==13||data.readUInt32BE(offset+8)!==32||data.readUInt32BE(offset+12)!==32||data[offset+16]!==8)return false;header=true;}
    else if(type==="IHDR")return false;
    if(type==="IDAT")image=true;
    if(type==="IEND")return length===0&&end===data.length&&image;
    offset=end;
  }
  return false;
}
function tabContext(value,currentURL){
  if(!value||typeof value!=="object"||typeof value.signedIn!=="boolean")throw new Error("invalid-context");
  const identity=value.signedIn&&Number.isSafeInteger(value.accountId)&&value.accountId>0?{accountId:value.accountId}:{};
  let messenger=false,consoleRoute=false;try{const url=new URL(currentURL);messenger=["/messenger","/messenger/"].includes(url.pathname);consoleRoute=url.pathname==="/"&&url.searchParams.getAll("service").length===1&&url.searchParams.get("service")==="system-console"&&!url.searchParams.has("space")&&!url.searchParams.has("document");}catch{}
  if(value.signedIn&&value.service==="messenger"){if(!messenger)throw new Error("invalid-messenger-context");return {signedIn:true,...identity,service:"messenger",spaceId:null,title:"Мессенджер",emoji:""};}
  if(value.signedIn&&messenger)throw new Error("invalid-messenger-context");
  if(value.signedIn&&value.service==="system-console"){if(!consoleRoute||!identity.accountId)throw new Error("invalid-console-context");return {signedIn:true,...identity,service:"system-console",spaceId:null,title:"Системная консоль",emoji:""};}
  if(value.signedIn&&consoleRoute)throw new Error("invalid-console-context");
  if(value.signedIn&&value.service==="launcher")return {signedIn:true,...identity,service:"launcher",spaceId:null,title:"Приложения",emoji:""};
  return {signedIn:value.signedIn,...identity,spaceId:value.signedIn&&safeSpace(value.spaceId)?value.spaceId:null,
    title:value.signedIn?cleanText(value.title,100):"",emoji:value.signedIn?cleanText(value.emoji,16):"",
    ...(value.signedIn&&safeSpace(value.spaceId)&&validEmojiPNG(value.emojiPNG)?{emojiPNG:value.emojiPNG}:{})};
}
module.exports={SHELL_URL,trustedFrame,verifyShell,verifyGuest,tabContext,validEmojiPNG};
