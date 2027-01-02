import { withIcon } from "./ui-icon.js";
// The side panel: tasks without a date, grouped by category or by priority.
import type { CalendarCategory } from "./calendar-api.js";
import { calendarEntryElement, element, type CalendarGridActions } from "./calendar-grid.js";
import type { CalendarUnscheduled } from "./calendar-layout.js";

export type CalendarPanelTab = "categories" | "priorities";
export type CalendarPanelActions = CalendarGridActions & {
  tab(tab: CalendarPanelTab): void;
  add(group: { category?: CalendarCategory; priority?: number }): void;
  // Without a category a new one is created.
  editCategory(category?: CalendarCategory): void;
};

const PRIORITIES: [number, string][] = [[3, "Высокий"], [2, "Средний"], [1, "Низкий"], [0, "Без приоритета"]];
const TABS: [CalendarPanelTab, string][] = [["categories", "Категории"], ["priorities", "Приоритеты"]];

// Space IDs and category IDs are separate sequences.
const inCategory = (entry: CalendarUnscheduled, category: CalendarCategory) => entry.task
  ? category.kind === "space" && category.id === entry.task.spaceId
  : category.kind !== "space" && category.id === entry.item!.categoryId;

function button(text: string, label: string, action: () => void) {
  const node = element("button", "calendar-panel-button", text);
  node.type = "button";
  node.title = label;
  node.setAttribute("aria-label", label);
  node.addEventListener("click", action);
  return node;
}

function group(name: string, entries: CalendarUnscheduled[], actions: CalendarPanelActions, buttons: HTMLElement[]) {
  const node = element("section", "calendar-group");
  const head = element("div", "calendar-group-head");
  head.append(element("h3", "calendar-group-title", name), ...buttons);
  node.append(head, ...entries.map(entry => calendarEntryElement({ ...entry, schedule: {} }, actions)));
  return node;
}

export function renderCalendarPanel(root: HTMLElement, tab: CalendarPanelTab, unscheduled: CalendarUnscheduled[], categories: CalendarCategory[], actions: CalendarPanelActions) {
  const scrolled = root.querySelector(".calendar-groups")?.scrollTop ?? 0;
  const tabs = element("div", "calendar-tabs");
  for (const [value, name] of TABS) {
    const node = button(name, name, () => actions.tab(value));
    node.setAttribute("aria-pressed", String(value === tab));
    tabs.append(node);
  }
  const groups = element("div", "calendar-groups");
  if (tab === "priorities") {
    for (const [priority, name] of PRIORITIES) {
      const node = group(name, unscheduled.filter(entry => entry.priority === priority), actions,
        [button("+", `Новая задача: ${name}`, () => actions.add({ priority }))]);
      node.dataset.calendarPriority = String(priority);
      groups.append(node);
    }
  } else {
    for (const category of categories) {
      const buttons: HTMLElement[] = [];
      if (category.canManage) buttons.push(withIcon(button("", `Изменить категорию ${category.name}`, () => actions.editCategory(category)), "pencil"));
      if (category.canEdit) buttons.push(button("+", `Новая задача в категории ${category.name}`, () => actions.add({ category })));
      const node = group(category.name, unscheduled.filter(entry => inCategory(entry, category)), actions, buttons);
      if (category.color) node.style.setProperty("--calendar-color", category.color);
      groups.append(node);
    }
    // The range and the categories are separate reads, so a task may briefly have no group.
    const rest = unscheduled.filter(entry => !categories.some(category => inCategory(entry, category)));
    if (rest.length) groups.append(group("Другие", rest, actions, []));
    groups.append(button("Новая категория", "Новая категория", () => actions.editCategory()));
  }
  root.dataset.calendarPanel = "";
  root.replaceChildren(tabs, groups);
  groups.scrollTop = scrolled;
}
