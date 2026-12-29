/** Synthetic diagnostics only. Never return raw errors, URLs, query names,
 * query values, cookies, SDP, candidate addresses or participant identifiers. */
const signalKeys=new Set("access_token phara_client_id protocol auto_subscribe adaptive_stream sdk version reconnect sid os os_version device_model browser browser_version network reconnect_reason client_protocol disable_ice_lite subscriber_allow_pause last_pong_timestamp join_request".split(" "));
const phases=new Set(["idle","join-request","grant-validation","signal-origin","sdk-connect","initial-heartbeat","joined"]);
const kinds=new Set(["ConnectionError","SignalRequestError","TypeError","AbortError","TimeoutError","NetworkError","OperationError","InvalidAccessError","NotAllowedError","MessengerError","Error","DOMException","PublishTrackError","NegotiationError"]);
const codes=new Set(["voice-not-found","voice-session-conflict","voice-capacity","voice-unavailable","messenger-session","messenger-session-changed"]);
export const httpStatus=value=>Number.isInteger(value)&&value>=100&&value<=599?value:undefined;
const small=value=>Number.isInteger(value)&&value>=0&&value<=10000?value:undefined;
const states=new Set(["new","checking","connecting","connected","completed","disconnected","failed","closed","gathering","complete","stable","have-local-offer","have-remote-offer","have-local-pranswer","have-remote-pranswer"]);
const details=new Set(["pc-connection","signal-first-missing","signal-first-unexpected","signal-timeout","identity-mismatch","signal-connect"]);
function failureDetail(error){
 if(details.has(error?.detail))return error.detail;
 const message=typeof error?.message==="string"?error.message:"";
 if(/^could not establish pc connection/i.test(message))return "pc-connection";
 if(message.includes("no message received as first message"))return "signal-first-missing";
 if(message.includes("Unexpected first message"))return "signal-first-unexpected";
 if(message.includes("signal connection timed out while waiting for the first message"))return "signal-timeout";
 if(message.includes("server assigned identity"))return "identity-mismatch";
 if(message.startsWith("could not establish signal connection"))return "signal-connect";
}
export function failure(error){
 const kind=error?.name??error?.kind;
 return {kind:kinds.has(kind)?kind:"other",status:httpStatus(error?.status),code:codes.has(error?.code)?error.code:undefined,reason:small(error?.reason),detail:failureDetail(error)};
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
const transportFields=["pairs","succeeded","requests","responses","selected"];
const iceFields=["peers","serverRejects","candidateRejects","addressMismatch","configurations","turnURLs","stunURLs","localCandidates","localHost","localRelay","localLoopback","localEnd","remoteCandidates","localDescription","localDescriptionOK","remoteDescription","remoteDescriptionOK","addRemote","addRemoteOK","candidateErrors"];
function counts(value,fields){return Object.fromEntries(fields.map(key=>[key,small(value?.[key])]));}
export function browserDiagnostic(value){
 const join=value?.join,ice=value?.ice;
 return {join:{phase:phases.has(join?.phase)?join.phase:"unknown",failure:join?.failure?failure(join.failure):undefined,heartbeat:join?.heartbeat?failure(join.heartbeat):undefined,
  signalConnected:typeof join?.signalConnected==="boolean"?join.signalConnected:undefined,transport:join?.transport?counts(join.transport,transportFields):undefined},
  ice:{...counts(ice,iceFields),states:Array.isArray(ice?.states)?ice.states.slice(0,8).map(row=>Object.fromEntries(["connection","ice","gathering","signaling"].map(key=>[key,states.has(row?.[key])?row[key]:undefined]))):undefined}};
}

// Browser/CDP may include a URL, header value or arbitrary upstream error in
// its message. Only fixed transport categories and bounded status are returned.
const netErrors=new Set(["ERR_CONNECTION_REFUSED","ERR_CONNECTION_CLOSED","ERR_CONNECTION_RESET","ERR_CONNECTION_ABORTED","ERR_CONNECTION_TIMED_OUT","ERR_TIMED_OUT","ERR_EMPTY_RESPONSE","ERR_INVALID_RESPONSE","ERR_HTTP2_PROTOCOL_ERROR","ERR_WS_UPGRADE","ERR_WS_PROTOCOL_ERROR","ERR_FAILED","ERR_ABORTED","ERR_BLOCKED_BY_CLIENT","ERR_BLOCKED_BY_RESPONSE","ERR_ADDRESS_UNREACHABLE","ERR_NAME_NOT_RESOLVED","ERR_CERT_AUTHORITY_INVALID","ERR_CERT_COMMON_NAME_INVALID","ERR_CERT_DATE_INVALID","ERR_SSL_PROTOCOL_ERROR","ERR_TUNNEL_CONNECTION_FAILED","ERR_PROXY_CONNECTION_FAILED"]);
export function socketFailure(raw,knownSocket=false){
 if(typeof raw!=="string")return knownSocket?{category:"other"}:undefined;
 if(!knownSocket&&!/^WebSocket connection to /i.test(raw))return undefined;
 // Do not match status or errors inside a credential-bearing URL. Browser
 // messages have the fixed " failed: " delimiter; parse only the suffix.
 const delimiter=raw.lastIndexOf(" failed: ");
 const message=delimiter>=0?raw.slice(delimiter+9):raw;
 const status=/^(?:Error during WebSocket handshake:\s*)?Unexpected response code:\s*([1-5][0-9]{2})\.?$/i.exec(message.trim());
 if(status)return {category:"handshake-http",status:httpStatus(Number(status[1]))};
 const net=/^(?:Error in connection establishment:\s*)?(?:net::)?(ERR_[A-Z0-9_]+)\.?$/.exec(message.trim());
 if(net&&netErrors.has(net[1]))return {category:net[1]};
 const allowed=[
  [/^(?:Error during WebSocket handshake:\s*)?Connection closed before receiving a handshake response\.?$/i,"handshake-closed"],
  [/^(?:Error during WebSocket handshake:\s*)?Incorrect ['"]Sec-WebSocket-Accept['"] header value\.?$/i,"handshake-accept"],
  [/^(?:Error during WebSocket handshake:\s*)?Invalid status line\.?$/i,"handshake-status-line"],
  [/^(?:Error during WebSocket handshake:\s*)?Missing ['"]Sec-WebSocket-Accept['"] header\.?$/i,"handshake-accept-missing"],
  [/^(?:Error during WebSocket handshake:\s*)?Invalid ['"]Upgrade['"] header\.?$/i,"handshake-upgrade"]
 ];
 for(const [pattern,category] of allowed)if(pattern.test(message.trim()))return {category};
 return {category:"other"};
}
export function handshakeEvidence(headers,origin){
 const get=name=>Object.entries(headers||{}).find(([key])=>key.toLowerCase()===name)?.[1];
 const suppliedOrigin=get("origin");
 const connection=get("connection"),upgrade=get("upgrade"),version=get("sec-websocket-version");
 return {origin:suppliedOrigin===undefined?"missing":suppliedOrigin===origin?"match":"other",
  cookie:typeof get("cookie")==="string"&&get("cookie").length>0,
  upgrade:typeof upgrade==="string"&&upgrade.toLowerCase()==="websocket",
  connectionUpgrade:typeof connection==="string"&&connection.split(",").some(value=>value.trim().toLowerCase()==="upgrade"),
  websocketKey:typeof get("sec-websocket-key")==="string"&&get("sec-websocket-key").length>0,
  version13:version==="13"};
}

// Page errors may contain temporary signalling credentials; only classify known
// fixed messages and generic error types. No raw message or stack is returned.
export function pageErrorEvidence(error){
 const value=failure(error),message=typeof error?.message==="string"?error.message:"";
 const category=message==="fixture-raw-upgrade-probe-only"?"raw-probe-constructor":message==="failed to publish track, insufficient permissions"?"publish-permission-denied":message.startsWith("publishing rejected as engine not connected within timeout")?"publish-timeout":message.startsWith("The play() request was interrupted")?"play-interrupted":message.startsWith("Cannot read properties of undefined")?"undefined-property":message.startsWith("Cannot read properties of null")?"null-property":"other";
 return{...value,category};
}

// Measurement failures intentionally suppress raw SDK errors. Retain only
// bounded aggregate counts/booleans for the exact existing requirements so
// a failing RTP/ICE run can be distinguished without weakening assertions.
export function mediaMeasurementEvidence(last,deltas,text){
 const positive=v=>Number.isFinite(v)&&v>0;
 const peers=Array.isArray(last)?last.slice(0,8):[];
 return {textErrors:small(text?.errors),peers:peers.map((x,i)=>{
  const pairs=Array.isArray(x?.pairs)?x.pairs:[];
  const d=Array.isArray(deltas)?deltas[i]:undefined;
  return {heartbeatError:Boolean(x?.heartbeatError),disconnected:Boolean(x?.disconnected),captureAttempts:small(x?.captureAttempts),
   pairCount:Math.min(pairs.length,1024),allRemoteExpected:pairs.length>0&&pairs.every(p=>p?.remoteLoopback===true),
   audioPacketsPositive:positive(d?.audioPackets),audioOutPositive:positive(d?.audioOutBytes),
   decodedAudioStreams:small(d?.decodedAudioStreams),decodedSamplesPositive:positive(d?.decodedAudioSamples),decodedSecondsPositive:positive(d?.decodedAudioSeconds),decodedEnergyPositive:positive(d?.decodedAudioEnergy),
   videoFramesPositive:positive(d?.videoFrames),videoInPositive:positive(d?.videoInBytes),videoOutPositive:positive(d?.videoOutBytes)};
 })};
}