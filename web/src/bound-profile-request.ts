import type {Request} from "./library.js";
import {nativeSessionHeaders} from "./native-session.js";
type Scope={epoch:number;accountId:number;serverScope:string};
// The messenger already verifies the platform session; bind this *existing*
// own-profile API to that exact actor and recheck after asynchronous reads.
// No generic route, server preference API or cross-origin navigation.
export function boundProfileRequest(scope:()=>Scope|undefined,onAuthLost:()=>void,request:typeof fetch=fetch):Request{
 const same=(identity:Scope)=>{const current=scope();return current?.epoch===identity.epoch&&current.accountId===identity.accountId&&current.serverScope===identity.serverScope;};
 return async<T>(route:string,body?:Record<string,unknown>,method=body===undefined?"GET":"POST"):Promise<T>=>{
  const identity=scope();if(!identity||!Number.isSafeInteger(identity.accountId)||identity.accountId<=0)throw Error("auth");
  const read=route==="/api/auth/profile"&&method==="GET"&&body===undefined;
  const write=route==="/api/auth/profile"&&method==="PUT"&&body!==undefined&&Object.keys(body).length===3&&typeof body.displayName==="string"&&typeof body.handle==="string"&&Number.isSafeInteger(body.version)&&Number(body.version)>0;
  const remove=/^\/api\/auth\/profile\/avatar\?version=[1-9][0-9]*$/.test(route)&&method==="DELETE"&&body===undefined;
  if(!read&&!write&&!remove)throw Error("profile-route");
  const response=await request(route,{method,headers:nativeSessionHeaders(body===undefined?undefined:{"Content-Type":"application/json"},identity.accountId),body:body===undefined?undefined:JSON.stringify(body),credentials:"same-origin",cache:"no-store",redirect:"error",signal:AbortSignal.timeout(10000)});
  if(!same(identity))throw Error("auth");
  if(response.status===401){onAuthLost();throw Error("auth");}
  const data=await response.json();if(!same(identity))throw Error("auth");
  if(!response.ok)throw Error(typeof data?.error==="string"?data.error:"profile-request");
  return data as T;
 };
}
