// The dialog that creates, edits or deletes one category.
import type { CalendarCategory } from "./calendar-api.js";
import { calendarDialog, field, input, type CalendarSend } from "./calendar-dialog.js";

export type CalendarCategoryOptions = { category?: CalendarCategory; canCreateCommon: boolean; send: CalendarSend; changed(): void };

export function openCalendarCategory({ category, canCreateCommon, send, changed }: CalendarCategoryOptions) {
  const { form, run, show } = calendarDialog(category ? "Категория" : "Новая категория", send, changed);
  const name = field(form, "Название", input("text", category?.name ?? ""));
  name.required = true;
  const color = field(form, "Цвет", input("color", category?.color ?? "#3b82f6"));
  const common = field(form, "Общая для всех пользователей", input("checkbox", ""));
  common.checked = category?.kind === "common";
  // A category keeps its kind.
  common.parentElement!.hidden = Boolean(category) || !canCreateCommon;
  const editors = field(form, "Редакторы: адреса почты, по одному в строке", document.createElement("textarea"));
  editors.value = category?.editors?.join("\n") ?? "";
  const update = () => { editors.parentElement!.hidden = !common.checked; };
  common.addEventListener("change", update);

  form.addEventListener("submit", event => {
    event.preventDefault();
    const body = {
      name: name.value.trim(), color: color.value, common: common.checked,
      editors: common.checked ? editors.value.split(/[\s,;]+/).filter(Boolean) : [], version: category?.version ?? 0,
    };
    void run([category ? { method: "PUT", route: `/api/calendar/categories/${category.id}`, body } : { method: "POST", route: "/api/calendar/categories", body }]);
  });

  update();
  return show(category && { label: "Удалить категорию", confirm: "Удалить вместе со всеми задачами", request: () => ({ method: "DELETE", route: `/api/calendar/categories/${category.id}?version=${category.version}` }) });
}
