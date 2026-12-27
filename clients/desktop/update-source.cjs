const {sameOrigin}=require("./server-url.cjs");
const SESSION_COOKIE="__Host-phara_session";
function sessionCookie(value){
  return value.secure&&value.httpOnly&&value.hostOnly&&value.path==="/"&&/^[A-Za-z0-9_-]{43}$/.test(value.value);
}
async function getSessionCookie(session,origin){
  const cookies=await session.cookies.get({url:origin,name:SESSION_COOKIE});
  return cookies.length===1&&sessionCookie(cookies[0])?cookies[0]:undefined;
}
function authenticatedFetcher({session,origin,assertSource,signal,fetcher=fetch}){
  let pinnedCookie;
  const assertSession=async()=>{assertSource();const current=await getSessionCookie(session,origin);assertSource();if(pinnedCookie===undefined||!current||current.value!==pinnedCookie)throw new Error("session-expired");};
  const request=async (url,{offset=0,end,signal:attemptSignal}={})=>{
    assertSource();
    if(!sameOrigin(url,origin))throw new Error("untrusted-release-origin");
    const path=new URL(url).pathname;
    if(new URL(url).search||new URL(url).hash||!/^\/api\/(?:auth\/session|client-releases\/windows(?:\/1\.0\.[1-9]\d{0,9}\/download)?)$/.test(path))throw new Error("invalid-release-path");
    const download=path.endsWith("/download");
    if(!Number.isSafeInteger(offset)||offset<0||offset>512*1024*1024||(offset||end!==undefined)&&!download||end!==undefined&&(!Number.isSafeInteger(end)||end<offset||end>=512*1024*1024))throw new Error("invalid-download-range");
    const cookie=await getSessionCookie(session,origin);
    assertSource();
    if(!cookie||pinnedCookie!==undefined&&pinnedCookie!==cookie.value)throw new Error("session-expired");
    pinnedCookie=cookie.value;
    // Metadata and session checks have a short deadline. The artifact stream
    // uses the downloader's inactivity watchdog, not a 10-minute total timer.
    const signals=[signal,attemptSignal,download?undefined:AbortSignal.timeout(30000)].filter(Boolean);
    const combined=signals.length?AbortSignal.any(signals):undefined;
    const headers={Cookie:`${SESSION_COOKIE}=${cookie.value}`,"Accept-Encoding":"identity"};
    if(offset||end!==undefined)headers.Range=`bytes=${offset}-${end??""}`;
    const response=await fetcher(url,{headers,credentials:"omit",redirect:"error",cache:"no-store",signal:combined});
    try {
      await assertSession();
      if(response.status===401||response.status===403)throw new Error("session-expired");
    } catch(error) {await response.body?.cancel().catch(()=>{});throw error;}
    return response;
  };
  return Object.assign(request,{assertSession});
}
module.exports={getSessionCookie,authenticatedFetcher};
