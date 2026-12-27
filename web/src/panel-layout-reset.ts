/** Reset one currently authorized, origin/partition-local layout key. */
export function resetLayoutKey(bound:string|undefined, requested:string|undefined, remove:(key:string)=>void, apply:()=>void):boolean {
  if(!bound||bound!==requested)return false;
  try { remove(bound); } catch { return false; }
  apply();return true;
}
export function setupPanelLayoutReset(host:HTMLElement,description:string,available:()=>boolean,reset:()=>boolean){
  const section=host.querySelector<HTMLElement>("#panel-layout-reset-section")!,button=section.querySelector<HTMLButtonElement>("#panel-layout-reset")!,status=section.querySelector<HTMLElement>("#panel-layout-reset-status")!;
  section.querySelector<HTMLElement>("#panel-layout-reset-description")!.textContent=description;
  button.onclick=()=>{if(!available()){section.hidden=true;return;}status.textContent=reset()?"Размеры панелей сброшены.":"Не удалось сбросить размеры панелей. Настройки не изменены.";};
  return {open(){section.hidden=!available();button.disabled=section.hidden;status.textContent="";},clear(){section.hidden=true;button.disabled=true;status.textContent="";}};
}
