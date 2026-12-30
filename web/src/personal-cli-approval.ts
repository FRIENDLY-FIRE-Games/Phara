import {browserCLIApproval,localCLIApproval,validCLICallback,type CLIApproval} from "./cli-link.js";
export type CLIApprovalBinding={accountId:number;epoch:number;serverScope?:string};
const same=(a:CLIApprovalBinding|undefined,b:CLIApprovalBinding|undefined)=>!!a&&!!b&&a.accountId===b.accountId&&a.epoch===b.epoch&&a.serverScope===b.serverScope;
const valid=(a:CLIApprovalBinding|undefined):a is CLIApprovalBinding=>!!a&&Number.isSafeInteger(a.accountId)&&a.accountId>0&&Number.isSafeInteger(a.epoch)&&a.epoch>=0;

/** Personal approval only; service-account credentials and space grants are
 * handled by the existing independent admin controller. No auto authorize. */
export function setupPersonalCLIApproval(section:HTMLElement,account:()=>CLIApprovalBinding|undefined,onAuthLost:()=>void,canLeave:()=>Promise<boolean>){
  const approval=section.querySelector<HTMLElement>("#cli-approval")!,approve=section.querySelector<HTMLButtonElement>("#cli-approve")!,decline=section.querySelector<HTMLButtonElement>("#cli-decline")!,status=section.querySelector<HTMLElement>("#cli-approval-status")!;
  const nativeForm=section.querySelector<HTMLFormElement>("#cli-native-link")!,callback=section.querySelector<HTMLButtonElement>("#cli-native-callback")!;
  const desktop=(window as Window&{pharaShell?:{openExternal?:(url:string)=>Promise<boolean>}}).pharaShell;
  let owner:CLIApprovalBinding|undefined,pending:CLIApproval|undefined,callbackURL="",work:AbortController|undefined,opening=false;
  nativeForm.hidden=!desktop?.openExternal;
  function controls(){const enabled=same(owner,account())&&!work&&!opening;approve.hidden=!pending||!!callbackURL;approve.disabled=!enabled;callback.hidden=!callbackURL;callback.disabled=!enabled;decline.disabled=!same(owner,account());for(const control of nativeForm.querySelectorAll<HTMLInputElement|HTMLButtonElement>("input,button"))control.disabled=!enabled;}
  function clearRequest(){work?.abort();work=undefined;opening=false;pending=undefined;callbackURL="";nativeForm.reset();approval.hidden=true;status.textContent="";controls();}
  function clear(){owner=undefined;clearRequest();}
  function readExplicit(){const q=new URLSearchParams(location.search);if(!q.getAll("cli").includes("1"))return false;pending=browserCLIApproval(location.search);approval.hidden=false;status.textContent=pending?"":"Некорректная ссылка CLI. Повторите вход в CLI.";controls();return true;}
  function sync(){const binding=account();if(!valid(binding)){clear();return false;}if(same(owner,binding))return false;clear();owner={...binding};controls();return readExplicit();}
  function removeQuery(){const url=new URL(location.href);if(!url.searchParams.getAll("cli").includes("1"))return;for(const key of ["cli","redirect_uri","challenge","state"])url.searchParams.delete(key);if(url.href!==location.href)history.replaceState(history.state,"",url);}
  function pause(){if(!work)return;work.abort();work=undefined;pending=undefined;callbackURL="";status.textContent="Запрос прерван. Запустите вход в CLI снова.";controls();}
  nativeForm.addEventListener("submit",event=>{
    event.preventDefault();if(!same(owner,account())||!desktop?.openExternal||work||opening)return;
    const text=String(new FormData(nativeForm).get("link")??"");clearRequest();pending=localCLIApproval(text,location.origin);approval.hidden=false;status.textContent=pending?"":"Нужна ссылка CLI для текущего сервера.";controls();if(pending)approve.focus();
  });
  approve.addEventListener("click",async()=>{
    const active=owner,request=pending;if(!active||!request||callbackURL||work||opening||!same(active,account()))return;
    const controller=new AbortController();work=controller;status.textContent="";controls();
    const live=()=>work===controller&&owner===active&&pending===request&&same(active,account())&&!controller.signal.aborted;
    try{
      if(!desktop?.openExternal){const allowed=await canLeave();if(!live())return;if(!allowed){status.textContent="Сначала завершите текущую работу перед переходом к CLI.";return;}}
      const response=await fetch("/api/auth/cli/authorize",{method:"POST",credentials:"same-origin",cache:"no-store",redirect:"error",headers:{"Content-Type":"application/json","X-Phara-Account":String(active.accountId)},body:JSON.stringify(request),signal:AbortSignal.any([controller.signal,AbortSignal.timeout(10000)])});
      if(!live())return;if(response.status===401){onAuthLost();return;}if(!response.ok)throw Error("authorization");
      const result=await response.json();if(!live())return;if(typeof result?.redirect!=="string"||!validCLICallback(result.redirect,request))throw Error("invalid callback");
      if(desktop?.openExternal){callbackURL=result.redirect;status.textContent="Подтвердите локальное подключение CLI на этом компьютере.";}
      else {const allowed=await canLeave();if(!live())return;if(allowed){pending=undefined;location.assign(result.redirect);}else{pending=undefined;status.textContent="Переход остановлен. Завершите текущую работу и запустите вход в CLI снова.";}}
    }catch{if(live())status.textContent="Не удалось подтвердить подключение. Повторите вход в CLI.";}
    finally{if(work===controller){work=undefined;controls();}}
  });
  callback.addEventListener("click",async()=>{
    const active=owner,request=pending,url=callbackURL;
    if(!active||!request||!url||opening||work||!desktop?.openExternal||!same(active,account())||!validCLICallback(url,request))return;
    opening=true;controls();const live=()=>owner===active&&pending===request&&callbackURL===url&&same(active,account());
    try{const opened=await desktop.openExternal(url);if(!live())return;if(opened){clearRequest();removeQuery();}else status.textContent="Не удалось открыть локальное подтверждение. Попробуйте ещё раз.";}
    catch{if(live())status.textContent="Не удалось открыть локальное подтверждение.";}
    finally{if(live()){opening=false;controls();}}
  });
  decline.addEventListener("click",()=>{if(!same(owner,account()))return;clearRequest();removeQuery();});
  clear();return {sync,clear,pause,focusIfPending(){if(!approval.hidden&&!approve.hidden)approve.focus({preventScroll:false});}};
}
