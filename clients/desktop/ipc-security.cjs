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
function tabContext(value){
  if(!value||typeof value!=="object"||typeof value.signedIn!=="boolean")throw new Error("invalid-context");
  return {signedIn:value.signedIn,spaceId:value.signedIn&&safeSpace(value.spaceId)?value.spaceId:null,
    title:value.signedIn?cleanText(value.title,100):"",emoji:value.signedIn?cleanText(value.emoji,16):""};
}
module.exports={SHELL_URL,trustedFrame,verifyShell,verifyGuest,tabContext};
