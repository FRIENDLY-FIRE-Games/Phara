import { withIcon, type UIIcon } from "./ui-icon.js";
import { setupUniversalDrag, type DragTarget } from "./universal-drag.js";
import { setupTaskDock, normalizeTaskDock, moveTaskTab, taskGroups, type TaskDockLayout, type TaskGroup, type Placement } from "./task-dock.js";
export type TaskWorkspaceTab = { id: string; label: string; icon: string; defaultVisible?: boolean };
type Preferences = { order: string[]; closed: string[]; dock?:TaskDockLayout };
type Context = { scopeKey?: string; activeId: string; disabled: boolean; visible: boolean; availableIds?: string[]; suppressActive?: boolean; contentVisible?: boolean; ready?:boolean };

const builtins: TaskWorkspaceTab[] = [
  { id: "table", label: "Список", icon: "icon-list", defaultVisible: true },
  { id: "board", label: "Доска", icon: "icon-board", defaultVisible: true },
];

function stored(key?: string): Preferences {
  try {
    const value = key && JSON.parse(localStorage.getItem(key) ?? "null");
    const strings = (list: unknown): string[] => Array.isArray(list) ? [...new Set(list.filter(item => typeof item === "string"))] : [];
    return { order: strings(value?.order), closed: strings(value?.closed), dock:value?.dock };
  } catch { return { order: [], closed: [] }; }
}

export function setupTaskWorkspaceTabs(onSelect: (id: string) => void, onLayout:()=>void, canChange:()=>boolean) {
  const root = document.querySelector<HTMLElement>("#task-layout-field")!;
  const strip = root.querySelector<HTMLElement>("#task-tab-strip")!;
  const more = root.querySelector<HTMLButtonElement>("#task-tab-add")!;
  const menu = root.querySelector<HTMLElement>("#task-tab-menu")!;
  const registry = new Map(builtins.map(tab => [tab.id, tab]));
  let key: string | undefined;
  let preferences = stored();
  let context: Context = { activeId: "table", visible: false, disabled: false };
  let signature = "";

  let visible: string[] = [];
  let available: string[] = [];
  let active = "table";
  let layout:TaskDockLayout|undefined,layoutVisible="",shown:string[]=["table"],collapsed=false;
  const dock=setupTaskDock(()=>{preferences.dock=layout;save();},onLayout);
  function dockMove(id:string,group:string,placement:Placement,index:number){
    if(!layout||context.disabled||!canChange())return false;
    const source=taskGroups(layout.root).find(g=>g.tabs.includes(id));const sameGroup=placement==="center"&&source?.id===group;
    const updated=moveTaskTab(layout,id,group,placement,index);if(!updated||(placement!=="center"&&!dock.fits(updated)))return false;
    layout=updated;preferences.dock=layout;
    preferences.order=taskGroups(layout.root).flatMap(g=>g.tabs).concat(preferences.order.filter(tab=>!visible.includes(tab)));
    if(sameGroup&&source){const current=taskGroups(layout.root).find(g=>g.id===source.id);if(current)current.activeTabId=source.activeTabId;}
    save();signature="";dock.invalidate();closeMenu();if(sameGroup)onLayout();else onSelect(id);return true;
  }

  const button = (label: string, icon?: UIIcon, text?: string) => {
    const result = document.createElement("button");
    result.type = "button";
    result.title = label;
    result.setAttribute("aria-label", label);
    if (icon) withIcon(result, icon, text);
    return result;
  };
  function closeMenu(focus = false) {
    menu.hidden = true;
    more.setAttribute("aria-expanded", "false");
    if (focus) more.focus();
  }
  function save() {
    try { if (key) localStorage.setItem(key, JSON.stringify(preferences)); } catch { /* preferences remain usable this session */ }
  }
  function show(id: string) {
    preferences.closed = preferences.closed.filter(item => item !== id);
    if (!preferences.order.includes(id)) preferences.order.push(id);
    save();
  }
  function visibleIds() {
    available = [...registry.keys()].filter(id => !context.availableIds || context.availableIds.includes(id));
    const ordered = [...new Set([...preferences.order, ...available])].filter(id => available.includes(id));
    const shown = ordered.filter(id => !preferences.closed.includes(id) && (preferences.order.includes(id) || registry.get(id)?.defaultVisible !== false));
    return shown.length ? shown : ordered.slice(0, 1);
  }
  function update(id = context.activeId) {
    visible = visibleIds();
    active = visible.includes(id) ? id : visible[0] ?? "table";
    root.hidden = !context.visible;
    if (!context.visible || context.disabled) closeMenu();
    if(!context.ready){
      const temporary=normalizeTaskDock(undefined,visible,active);
      shown=dock.render(temporary,active,false,group=>makeStrip(group,false),context.disabled,Boolean(context.suppressActive)).shown;
      collapsed=false;signature="";
      renderStrip(strip,taskGroups(temporary.root)[0],true);more.disabled=context.disabled;return active;
    }
    const visibleKey=[...visible].sort().join(",");
    if(!layout||layoutVisible!==visibleKey){layout=normalizeTaskDock(preferences.dock,visible,active);layoutVisible=visibleKey;dock.invalidate();}
    const selectedGroup=taskGroups(layout.root).find(g=>g.tabs.includes(active));if(selectedGroup)selectedGroup.activeTabId=active;
    const groups=taskGroups(layout.root),primary=groups.find(g=>g.id===layout!.primaryGroupId)!;
    preferences.dock=layout;
    const dockResult=dock.render(layout,active,context.contentVisible!==false&&context.visible,group=>makeStrip(group,false),context.disabled,Boolean(context.suppressActive));
    shown=dockResult.shown;collapsed=dockResult.collapsed;
    const top=collapsed?{...primary,tabs:visible,activeTabId:active}:primary;
    const next = JSON.stringify([key, visible, available, groups, active, collapsed, context.disabled, context.suppressActive]);
    if (next === signature) return active;
    signature = next;
    renderStrip(strip,top,true);
    more.disabled = context.disabled;
    if (!menu.hidden) renderMenu();
    return active;
  }
  function makeStrip(group:TaskGroup,primary:boolean){
    const target=document.createElement("div");target.className="task-dock-tab-strip";target.dataset.taskDockGroup=group.id;
    renderStrip(target,group,primary);return target;
  }
  function renderStrip(target:HTMLElement,group:TaskGroup,primary:boolean){
    target.dataset.taskDockGroup=group.id;
    const elements = group.tabs.map(tabId => {
      const tab = registry.get(tabId)!;
      const item = document.createElement("div");
      item.className = "task-workspace-tab";
      item.dataset.tabId = tabId;
      item.toggleAttribute("data-active", group.activeTabId === tabId && !context.suppressActive);
      item.draggable = false;
      item.dataset.dockTab=tabId;
      const select = button(tab.label);
      select.dataset.taskLayout = tabId;select.dataset.dragHandle="";
      select.setAttribute("aria-pressed", String(group.activeTabId === tabId && !context.suppressActive));
      select.disabled = context.disabled;
      const icon = document.createElement("span");
      icon.className = "icon " + tab.icon;
      icon.setAttribute("aria-hidden", "true");
      const caption = document.createElement("span");
      caption.className = "task-tab-label";
      caption.textContent = tab.label;
      select.append(icon, caption);
      select.addEventListener("click", () => { if(canChange()){
        const current=layout&&taskGroups(layout.root).find(item=>item.tabs.includes(tabId));
        if(current&&current.activeTabId!==tabId){current.activeTabId=tabId;preferences.dock=layout;save();}
        onSelect(tabId);focusTab(tabId);
      } });
      select.addEventListener("keydown", event => {
        if (event.altKey && (event.key === "ArrowLeft" || event.key === "ArrowRight")) {
          event.preventDefault();
          move(tabId, visible[visible.indexOf(tabId) + (event.key === "ArrowLeft" ? -1 : 1)]);
        } else if (event.key === "Delete") {
          event.preventDefault();
          hide(tabId);
        }
      });
      const close = button("Закрыть вкладку «" + tab.label + "»", "close");
      close.className = "task-tab-close";
      close.disabled = context.disabled || visible.length === 1;
      close.addEventListener("click", () => hide(tabId));
      item.append(select);
      if(!primary){const back=button("Вернуть вкладку "+tab.label+" в основную область","back");back.className="task-tab-undock";back.disabled=context.disabled;back.addEventListener("click",()=>{const target=taskGroups(layout!.root).find(g=>g.id===layout!.primaryGroupId)!;dockMove(tabId,target.id,"center",target.tabs.length);});item.append(back);}
      item.append(close);
      item.addEventListener("auxclick", event => { if (event.button === 1) { event.preventDefault(); hide(tabId); } });
      item.addEventListener("mousedown", event => { if (event.button === 1) event.preventDefault(); });
      return item;
    });
    target.replaceChildren(...elements);
  }
  // Only ready, permitted task tabs participate. Keep the existing layout command
  // and its scope-specific persistence; never move DOM directly from drag code.
  type Destination={group:string;placement:Placement;index:number};
  const live=document.createElement("div");live.dataset.universalDragLive="";live.setAttribute("role","status");live.setAttribute("aria-live","polite");root.append(live);
  const drag=setupUniversalDrag<string,Destination>({
    source(element){
      const item=element.closest<HTMLElement>(".task-workspace-tab"),id=item?.dataset.tabId;
      if(!item||!id||!layout||!context.ready||context.disabled||!context.visible||!canChange()||!visible.includes(id))return;
      return {element:item,value:id,label:registry.get(id)?.label??id};
    },
    target(id,p,hit){
      if(!layout||context.disabled||!context.visible||!canChange()||!visible.includes(id))return;
      const groups=taskGroups(layout.root),source=groups.find(g=>g.tabs.includes(id));
      if(!source)return;
      const make=(group:TaskGroup,placement:Placement,index:number,rect:DragTarget<Destination>["rect"],kind:DragTarget<Destination>["kind"])=>{
        const proposed=moveTaskTab(layout!,id,group.id,placement,index);
        if(!proposed||(placement!=="center"&&!dock.fits(proposed)))return;
        if(placement==="center"&&group===source){const before=group.tabs.indexOf(id);if(index===before||index===before+1)return;}
        return {value:{group:group.id,placement,index},key:group.id+":"+placement+":"+index,rect,kind};
      };
      const targetStrip=hit?.closest<HTMLElement>("[data-task-dock-group]");
      if(targetStrip){
        const items=Array.from(targetStrip.querySelectorAll<HTMLElement>(":scope > .task-workspace-tab"));
        const next=items.find(item=>{const r=item.getBoundingClientRect();return p.x<r.left+r.width/2;});
        const item=next??items[items.length-1],r=item?.getBoundingClientRect();
        const owner=groups.find(g=>g.tabs.includes(item?.dataset.tabId??""))??groups.find(g=>g.id===targetStrip.dataset.taskDockGroup);
        if(owner&&r&&item){
          const index=owner.tabs.indexOf(item.dataset.tabId!)+(next?0:1);
          // Reorder only: mark the boundary between tabs without covering either
          // neighbour. Full-area highlighting is reserved for pane/container docking.
          const edge=next?r.left:r.right;
          return make(owner,"center",index,{left:edge-2,top:r.top+2,width:4,height:Math.max(1,r.height-4)},"line");
        }
      }
      const area=hit?.closest<HTMLElement>("#task-dock-canvas .task-dock-group");
      if(!area||collapsed||context.contentVisible===false)return;
      const group=groups.find(g=>g.id===area.dataset.dockGroup);if(!group)return;
      const r=area.getBoundingClientRect(),x=p.x-r.left,y=p.y-r.top;
      const distances:[Placement,number][]=[["left",x/Math.min(90,r.width*.25)],["right",(r.width-x)/Math.min(90,r.width*.25)],["top",y/Math.min(90,r.height*.25)],["bottom",(r.height-y)/Math.min(90,r.height*.25)]];
      distances.sort((a,b)=>a[1]-b[1]);const placement=distances[0][1]<=1?distances[0][0]:"center";
      return make(group,placement,group.tabs.length,{
        left:r.left+(placement==="right"?r.width/2:0),top:r.top+(placement==="bottom"?r.height/2:0),
        width:placement==="left"||placement==="right"?r.width/2:r.width,height:placement==="top"||placement==="bottom"?r.height/2:r.height
      },"container");
    },
    commit(id,target){const result=dockMove(id,target.group,target.placement,target.index);if(result)focusTab(id);return result;},
    scrollContainers(_p,hit){const container=hit?.closest<HTMLElement>("#task-tab-row,.task-dock-tab-strip");return container?[container]:[];},
    announce(phase,label){const descriptions={grabbed:"Перенос",target:"Доступное место для",cancelled:"Перенос отменён:",moved:"Вкладка перемещена:",failed:"Не удалось переместить:"};live.textContent=descriptions[phase]+" "+label;}
  });
  function focusTab(id: string) {
    Array.from(document.querySelectorAll<HTMLButtonElement>("#task-layout-field [data-task-layout], #task-dock-canvas [data-task-layout]")).find(item => item.dataset.taskLayout === id)?.focus();
  }
  function hide(id: string) {
    if (context.disabled || !canChange() || visible.length <= 1 || !visible.includes(id)) return;
    const fallback = visible[visible.indexOf(id) + 1] ?? visible[visible.indexOf(id) - 1];
    if (!preferences.closed.includes(id)) preferences.closed.push(id);
    save();
    const selected = update(active === id ? fallback : active);
    if (context.activeId !== selected) onSelect(selected);
    focusTab(selected);
  }
  function move(id: string, target?: string) {
    if (context.disabled || !target || target === id || !visible.includes(id) || !visible.includes(target)) return;
    if(!layout||!canChange())return;
    const group=taskGroups(layout.root).find(group=>group.tabs.includes(target));
    const source=taskGroups(layout.root).find(group=>group.tabs.includes(id));
    if(!group||!source)return;
    const index=group.tabs.indexOf(target)+(source===group&&group.tabs.indexOf(id)<group.tabs.indexOf(target)?1:0);
    dockMove(id,group.id,"center",index);
    if (menu.hidden) focusTab(id);
    else menu.querySelector<HTMLButtonElement>("[data-tab-move]")?.focus();
  }
  function renderMenu() {
    const title = document.createElement("strong");
    title.textContent = "Вкладки задач";
    const rows = [...visible, ...available.filter(id => !visible.includes(id))].map(id => {
      const tab = registry.get(id)!;
      const row = document.createElement("div");
      row.className = "task-tab-option";
      const included = visible.includes(id);
      const label = document.createElement("span");
      label.textContent = tab.label;
      if (included) {
        row.append(label);
        for (const [direction, offset, text] of [["Влево", -1, "chevron-left"], ["Вправо", 1, "chevron-right"]] as const) {
          const moveButton = button(direction + ": " + tab.label, text);
          moveButton.dataset.tabMove = id;
          const target = visible[visible.indexOf(id) + offset];
          moveButton.disabled = !target;
          moveButton.addEventListener("click", () => move(id, target));
          row.append(moveButton);
        }
        const target=layout&&taskGroups(layout.root).find(g=>g.tabs.includes(active));
        if(layout){const owner=taskGroups(layout.root).find(g=>g.tabs.includes(id)),primary=taskGroups(layout.root).find(g=>g.id===layout!.primaryGroupId);
          if(owner&&primary&&owner!==primary){const back=button("Вернуть "+tab.label+" в основную область","back");back.addEventListener("click",()=>dockMove(id,primary.id,"center",primary.tabs.length));row.append(back);}
        }
        if(target&&layout&&!collapsed){
          const placements:[Placement,string,UIIcon][]=[["left","Слева","back"],["right","Справа","forward"],["top","Сверху","up"],["bottom","Снизу","down"]];
          const directions=document.createElement("span");directions.className="task-tab-dock-directions";
          for(const [placement,label,glyph] of placements){
            const moveButton=button("Разместить "+tab.label+" "+label.toLowerCase(),glyph);moveButton.dataset.taskDockPlacement=placement;
            const candidate=moveTaskTab(layout,id,target.id,placement,target.tabs.length);
            moveButton.disabled=!candidate||!dock.fits(candidate);
            moveButton.addEventListener("click",()=>dockMove(id,target.id,placement,target.tabs.length));directions.append(moveButton);
          }
          row.append(directions);
        }
      } else {
        const open = button("Открыть вкладку «" + tab.label + "»", "plus", tab.label);
        open.dataset.taskTabOpen = id;
        open.addEventListener("click", () => {
          if(!canChange())return;
          show(id);
          closeMenu();
          update(id);
          onSelect(id);
          focusTab(id);
        });
        row.append(open);
      }
      return row;
    });
    menu.replaceChildren(title, ...rows);
  }
  more.addEventListener("click", () => {
    if (!menu.hidden) { closeMenu(); return; }
    renderMenu();
    menu.hidden = false;
    more.setAttribute("aria-expanded", "true");
    menu.querySelector<HTMLButtonElement>("button:not(:disabled)")?.focus();
  });
  document.addEventListener("click", event => {
    if (event.target instanceof Node && !root.contains(event.target)) closeMenu();
  });
  root.addEventListener("keydown", event => {
    if (event.key === "Escape" && !menu.hidden) { event.stopPropagation(); closeMenu(true); }
  });

  return {
    register(tab: TaskWorkspaceTab) { registry.set(tab.id, tab); signature = ""; },
    reveal(id: string) { if (registry.has(id) && preferences.closed.includes(id)) show(id); },
    render(next: Context) {
      if (key !== next.scopeKey) {
        drag.cancel();key = next.scopeKey;
        preferences = stored(key);layout=undefined;layoutVisible="";dock.invalidate();signature="";
        closeMenu();
      }
      if(next.disabled||!next.visible)drag.cancel();context = next;
      return update();
    },
    shown(){return shown;},
    hasOtherPane(id:string){return !collapsed&&Boolean(layout&&taskGroups(layout.root).some(group=>!group.tabs.includes(id)));},
    setBusy(busy: boolean) {
      context.disabled = busy;
      if (busy) {drag.cancel();closeMenu();}
      more.disabled = busy;
      for (const control of document.querySelectorAll<HTMLButtonElement>("#task-tab-strip button,#task-dock-canvas .task-dock-tab-strip button")) {
        control.disabled = busy || (control.classList.contains("task-tab-close") && visible.length === 1);
      }
    },
  };
}
