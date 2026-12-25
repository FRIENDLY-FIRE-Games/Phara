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
  return async url=>{
    assertSource();
    if(!sameOrigin(url,origin))throw new Error("untrusted-release-origin");
    const path=new URL(url).pathname;
    if(new URL(url).search||new URL(url).hash||!/^\/api\/(?:auth\/session|client-releases\/windows(?:\/1\.0\.[1-9]\d{0,9}\/download)?)$/.test(path))throw new Error("invalid-release-path");
    const cookie=await getSessionCookie(session,origin);
    assertSource();
    if(!cookie||pinnedCookie!==undefined&&pinnedCookie!==cookie.value)throw new Error("session-expired");
    pinnedCookie=cookie.value;
    const timeout=AbortSignal.timeout(600000), combined=signal?AbortSignal.any([signal,timeout]):timeout;
    const response=await fetcher(url,{headers:{Cookie:`${SESSION_COOKIE}=${cookie.value}`},credentials:"omit",redirect:"error",cache:"no-store",signal:combined});
    assertSource();
    if(response.status===401||response.status===403)throw new Error("session-expired");
    return response;
  };
}
module.exports={getSessionCookie,authenticatedFetcher};
