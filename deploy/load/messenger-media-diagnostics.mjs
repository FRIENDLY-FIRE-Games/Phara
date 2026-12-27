/** Synthetic diagnostics only. Never return raw errors, URLs, query names,
 * query values, cookies, SDP, candidate addresses or participant identifiers. */
const signalKeys=new Set("access_token phara_client_id protocol auto_subscribe adaptive_stream sdk version reconnect sid os os_version device_model browser browser_version network reconnect_reason client_protocol disable_ice_lite subscriber_allow_pause last_pong_timestamp join_request".split(" "));
const phases=new Set(["idle","join-request","grant-validation","signal-origin","sdk-connect","initial-heartbeat","joined"]);
const kinds=new Set(["ConnectionError","SignalRequestError","TypeError","AbortError","TimeoutError","NetworkError","OperationError","InvalidAccessError","NotAllowedError","MessengerError","Error","DOMException"]);
const codes=new Set(["voice-not-found","voice-session-conflict","voice-capacity","voice-unavailable","messenger-session","messenger-session-changed"]);
export const httpStatus=value=>Number.isInteger(value)&&value>=100&&value<=599?value:undefined;
const small=value=>Number.isInteger(value)&&value>=0&&value<=10000?value:undefined;
export function failure(error){
 const kind=error?.name??error?.kind;
 return {kind:kinds.has(kind)?kind:"other",status:httpStatus(error?.status),code:codes.has(error?.code)?error.code:undefined,reason:small(error?.reason)};
}
export function wireRoute(raw,origin){
 try{
  const url=new URL(raw),base=new URL(origin);
  if(url.host!==base.host||![base.protocol,base.protocol==="https:"?"wss:":"ws:"].includes(url.protocol)||url.username||url.password)return undefined;
  const prefix="/api/messenger/v1/voice/signal";
  if(url.pathname===prefix||url.pathname.startsWith(prefix+"/")){
   const suffix=url.pathname.slice(prefix.length),route=({"/rtc":"rtc","/rtc/validate":"validate","/rtc/v1":"rtc-v1","/rtc/v1/validate":"validate-v1"})[suffix]||"signal-other";
   let unknown=0,duplicate=0;const seen=new Set();
   for(const key of url.searchParams.keys()){if(!signalKeys.has(key))unknown++;if(seen.has(key))duplicate++;seen.add(key);}
   return {route,unknown:Math.min(unknown,10000),duplicate:Math.min(duplicate,10000),capabilities:url.searchParams.has("capabilities"),accessToken:url.searchParams.has("access_token"),clientNonce:url.searchParams.has("phara_client_id")};
  }
  if(/^\/api\/messenger\/v1\/channels\/[A-Za-z0-9_-]{1,100}\/voice\/(join|presence)$/.test(url.pathname))return {route:url.pathname.endsWith("/join")?"join":"presence"};
  if(/^\/api\/messenger\/v1\/voice\/[A-Za-z0-9_-]{1,100}\/state$/.test(url.pathname))return {route:"heartbeat"};
 }catch{/* No raw value returned. */}
 return undefined;
}
export function browserDiagnostic(value){
 const join=value?.join,ice=value?.ice;
 return {join:{phase:phases.has(join?.phase)?join.phase:"unknown",failure:join?.failure?failure(join.failure):undefined,heartbeat:join?.heartbeat?failure(join.heartbeat):undefined},
  ice:{peers:small(ice?.peers),serverRejects:small(ice?.serverRejects),candidateRejects:small(ice?.candidateRejects),addressMismatch:small(ice?.addressMismatch)}};
}
