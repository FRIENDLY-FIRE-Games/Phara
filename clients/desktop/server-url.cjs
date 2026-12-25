const OFFICIAL_ORIGIN = "https://phara.friendlyfire.games";
const MAX_METADATA = 16384;
const REQUIRED_CAPABILITIES = ["native-tabs-v1","native-prepare-leave-v1","native-session-v1"];

function canonicalOrigin(raw) {
  if (typeof raw !== "string" || raw.length > 2048 || /[\s\u0000-\u001f\u007f\\]/u.test(raw)) throw new Error("invalid-address");
  const match = /^https:\/\/([^/?#]+)\/?$/i.exec(raw);
  if (!match || !/^(?:\[[a-f0-9:.]+\]|[^\[\]:@%]+)(?::[0-9]+)?$/i.test(match[1])) throw new Error("invalid-address");
  const url = new URL(raw);
  if (url.protocol !== "https:" || !url.hostname || url.port === "0" || url.username || url.password || url.pathname !== "/" || url.search || url.hash) throw new Error("invalid-address");
  return url.origin;
}
function sameOrigin(url, origin) {
  try { const parsed = new URL(url); return parsed.protocol === "https:" && !parsed.username && !parsed.password && parsed.origin === origin; }
  catch { return false; }
}
function requestAllowed(url, origin, type) {
  if (sameOrigin(url, origin)) return true;
  if (type === "mainFrame" || type === "subFrame") return false;
  try {
    const parsed = new URL(url);
    if (parsed.protocol === "wss:") return !parsed.username && !parsed.password && `https://${parsed.host}` === origin;
    if (parsed.protocol === "blob:") return parsed.origin === origin;
    // data: subresources are local and cannot send third-party credentials.
    return parsed.protocol === "data:" && ["image","font","media"].includes(type);
  } catch { return false; }
}
function cleanText(value, max) {
  return typeof value === "string" ? Array.from(value.slice(0,max*4).replace(/[\u0000-\u001f\u007f-\u009f\u202a-\u202e\u2066-\u2069]/gu," ").trim()).slice(0,max).join("") : "";
}
async function probeServer(raw,{fetcher=fetch, signal=AbortSignal.timeout(10000)}={}) {
  const origin=canonicalOrigin(raw);
  let response;
  try {
    response=await fetcher(`${origin}/api/client-info`,{method:"GET",headers:{Accept:"application/json"},credentials:"omit",redirect:"error",cache:"no-store",signal});
  } catch { throw new Error("server-unreachable"); }
  if (response.status>=500 || response.status===429) throw new Error("server-unreachable");
  if (response.status===404) throw new Error("server-protocol-missing");
  if (!response.ok || response.redirected || !response.body || !/^application\/json(?:\s*;|$)/i.test(response.headers.get("content-type")||"")) throw new Error("server-unsupported");
  const parts=[];
  let size=0;
  for await (const chunk of response.body) {
    size+=chunk.length;
    if (size>MAX_METADATA) throw new Error("server-unsupported");
    parts.push(Buffer.from(chunk));
  }
  let info;
  try { info=JSON.parse(Buffer.concat(parts).toString("utf8")); } catch { throw new Error("server-unsupported"); }
  if (!info || info.product!=="phara" || info.protocolVersion!==1 || !Array.isArray(info.capabilities) ||
      info.capabilities.length>32 || !info.capabilities.every(c=>typeof c==="string" && c.length<=128) ||
      !REQUIRED_CAPABILITIES.every(c=>info.capabilities.includes(c))) throw new Error("server-unsupported");
  return {origin,name:cleanText(info.serverName,100)||new URL(origin).hostname};
}
function externalHttpURL(raw) {
  if(typeof raw!=="string"||raw.length>2048||!/^https?:\/\//i.test(raw)||/[\s\u0000-\u001f\u007f\\]/u.test(raw))return null;
  try {
    const url=new URL(raw);
    if(!["https:","http:"].includes(url.protocol)||!url.hostname||url.username||url.password)return null;
    return url.href;
  } catch{return null;}
}
module.exports={OFFICIAL_ORIGIN,canonicalOrigin,sameOrigin,requestAllowed,cleanText,probeServer,externalHttpURL};
