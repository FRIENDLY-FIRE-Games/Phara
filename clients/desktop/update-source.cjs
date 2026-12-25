const {sameOrigin}=require("./server-url.cjs");
const SESSION_COOKIE="__Host-phara_session";
function sessionCookie(value){
  return value.secure&&value.httpOnly&&value.hostOnly&&value.path==="/"&&/^[A-Za-z0-9_-]{43}$/.test(value.value);
}
async function getSessionCookie(session,origin){
  const cookies=await session.cookies.get({url:origin,name:SESSION_COOKIE});
  return cookies.find(sessionCookie);
}
function authenticatedFetcher({session,origin,assertSource,signal,fetcher=fetch}){
  let pinnedCookie;
  return async (url,{offset=0,signal:attemptSignal}={})=>{
    assertSource();
    if(!sameOrigin(url,origin))throw new Error("untrusted-release-origin");
    const path=new URL(url).pathname;
    if(new URL(url).search||new URL(url).hash||!/^\/api\/(?:auth\/session|client-releases\/windows(?:\/1\.0\.[1-9]\d{0,9}\/download)?)$/.test(path))throw new Error("invalid-release-path");
    const download=path.endsWith("/download");
    if(!Number.isSafeInteger(offset)||offset<0||offset>512*1024*1024||offset&&!download)throw new Error("invalid-download-range");
    const cookie=await getSessionCookie(session,origin);
    assertSource();
    if(!cookie||pinnedCookie!==undefined&&pinnedCookie!==cookie.value)throw new Error("session-expired");
    pinnedCookie=cookie.value;
    // Metadata and session checks have a short deadline. The artifact stream
    // uses the downloader's inactivity watchdog, not a 10-minute total timer.
    const signals=[signal,attemptSignal,download?undefined:AbortSignal.timeout(30000)].filter(Boolean);
    const combined=signals.length?AbortSignal.any(signals):undefined;
    const headers={Cookie:`${SESSION_COOKIE}=${cookie.value}`,"Accept-Encoding":"identity"};
    if(offset)headers.Range=`bytes=${offset}-`;
    const response=await fetcher(url,{headers,credentials:"omit",redirect:"error",cache:"no-store",signal:combined});
    assertSource();
    if(response.status===401||response.status===403)throw new Error("session-expired");
    return response;
  };
}
module.exports={getSessionCookie,authenticatedFetcher};
