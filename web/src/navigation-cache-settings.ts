// The only supported cache operation is a real per-tab in-memory
// controller supplied by the active service. No browser/OS storage is enumerated.
type NavigationCache={count():number|undefined;clearInactive():number|undefined};
export function setupNavigationCacheSettings(host:HTMLElement,cache?:NavigationCache,kind:"workspace"|"messenger-history"="workspace"){
 const actions=host.querySelector<HTMLElement>("#navigation-cache-actions")!,number=host.querySelector<HTMLElement>("#navigation-cache-count")!,clearButton=host.querySelector<HTMLButtonElement>("#navigation-cache-clear")!,refresh=host.querySelector<HTMLButtonElement>("#navigation-cache-refresh")!,unavailable=host.querySelector<HTMLElement>("#navigation-cache-unavailable")!,status=host.querySelector<HTMLElement>("#navigation-cache-status")!;
 const messenger=kind==="messenger-history";
 if(messenger){
  const title=host.querySelector<HTMLElement>("#navigation-cache-title")!,description=host.querySelector<HTMLElement>("#navigation-cache-description")!,label=host.querySelector<HTMLElement>("#navigation-cache-label")!;
  title.textContent="Кэш истории сообщений";title.dataset.settingsSearchTitle="Кэш истории сообщений";title.dataset.settingsSearchDescription="Очистка временных копий истории других каналов";
  description.textContent="В текущей вкладке мессенджера сохраняются недавно загруженные страницы истории. Перед повторным использованием сервер подтверждает доступ и неизменность данных. Здесь можно очистить копии истории других каналов, не меняя текущий канал, сообщения на сервере, черновики или непрочитанные.";
  label.textContent="Сохранённые страницы других каналов";clearButton.textContent="Очистить кэш других каналов";clearButton.dataset.settingsSearchTitle="Очистить кэш других каналов";clearButton.dataset.settingsSearchDescription="Очистка временных копий истории в текущей вкладке";
  unavailable.textContent="Кэш истории недоступен для текущего сеанса.";
 }
 let opened=false;
 function paint(){const count=opened?cache?.count():undefined;actions.hidden=!cache||!opened;unavailable.hidden=!!cache||!opened;number.textContent=count===undefined?"Нет подтверждённых данных":String(count);clearButton.disabled=count===undefined||count===0;refresh.disabled=!opened||!cache;}
 refresh.onclick=()=>{if(!opened)return;status.textContent="";paint();};
 clearButton.onclick=()=>{if(!opened||!cache)return;const removed=cache.clearInactive();status.textContent=removed===undefined?"Не удалось подтвердить текущий сеанс. Переоткройте настройки.":removed?((messenger?"Страницы истории очищены: ":"Временные маршруты очищены: ")+removed+". Текущая страница не изменена."):(messenger?"Нет страниц истории для очистки.":"Нет временных маршрутов для очистки.");paint();};
 return {open(){opened=true;status.textContent="";paint();},clear(){opened=false;status.textContent="";number.textContent="";actions.hidden=unavailable.hidden=true;clearButton.disabled=refresh.disabled=true;}};
}
