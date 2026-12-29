// The only supported cache operation is a real in-memory navigation-hint
// controller supplied by Workspace. No browser/OS storage is enumerated.
type NavigationCache={count():number|undefined;clearInactive():number|undefined};
export function setupNavigationCacheSettings(host:HTMLElement,cache?:NavigationCache){
 const actions=host.querySelector<HTMLElement>("#navigation-cache-actions")!,number=host.querySelector<HTMLElement>("#navigation-cache-count")!,clearButton=host.querySelector<HTMLButtonElement>("#navigation-cache-clear")!,refresh=host.querySelector<HTMLButtonElement>("#navigation-cache-refresh")!,unavailable=host.querySelector<HTMLElement>("#navigation-cache-unavailable")!,status=host.querySelector<HTMLElement>("#navigation-cache-status")!;
 let opened=false;
 function paint(){const count=opened?cache?.count():undefined;actions.hidden=!cache||!opened;unavailable.hidden=!!cache||!opened;number.textContent=count===undefined?"Нет подтверждённых данных":String(count);clearButton.disabled=count===undefined||count===0;refresh.disabled=!opened||!cache;}
 refresh.onclick=()=>{if(!opened)return;status.textContent="";paint();};
 clearButton.onclick=()=>{if(!opened||!cache)return;const removed=cache.clearInactive();status.textContent=removed===undefined?"Не удалось подтвердить текущий сеанс. Переоткройте настройки.":removed?"Временные маршруты очищены: "+removed+". Текущая страница не изменена.":"Нет временных маршрутов для очистки.";paint();};
 return {open(){opened=true;status.textContent="";paint();},clear(){opened=false;status.textContent="";number.textContent="";actions.hidden=unavailable.hidden=true;clearButton.disabled=refresh.disabled=true;}};
}
