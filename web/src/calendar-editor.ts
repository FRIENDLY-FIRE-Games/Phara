// The dialog that creates or edits one calendar task.
import type { CalendarCategory } from "./calendar-api.js";
import { calendarDialog, field, input, type CalendarSend } from "./calendar-dialog.js";
import { formRule, formSchedule, repeatFields, whenFields } from "./calendar-form.js";
import { element } from "./calendar-grid.js";
import type { CalendarEntry } from "./calendar-layout.js";
import { movedSchedule, type CalendarSlot } from "./calendar-moves.js";
import { dayDate, dayNumber, type Rule, type Schedule } from "./calendar-recurrence.js";
import { deleteRequest, saveRequests, type CalendarScope } from "./calendar-requests.js";

export type CalendarEditorOptions = {
  entry?: CalendarEntry; slot?: CalendarSlot; category?: CalendarCategory; priority?: number;
  categories: CalendarCategory[]; zone: string; readOnly?: boolean;
  send: CalendarSend;
  changed(): void;
};

function select(options: [string, string][], value: string) {
  const node = document.createElement("select");
  node.append(...options.map(([key, name]) => new Option(name, key)));
  node.value = value;
  return node;
}

export function openCalendarEditor(options: CalendarEditorOptions) {
  const { entry, slot, zone, readOnly } = options;
  const item = entry?.item, task = entry?.task;
  // A deadline is not a time of one's own, so it does not fill the fields.
  const current: Schedule = entry && !(task && !entry.block) ? entry.schedule : {};
  const initial = whenFields(!entry && slot ? movedSchedule({}, slot, zone) : current, zone);
  // Space IDs and category IDs may coincide, so the options are chosen by position.
  const choices = options.categories.filter(category => task ? category.kind === "space" && category.id === task.spaceId
    : item ? category.kind !== "space" && (category.canEdit || category.id === item.categoryId)
    : category.canEdit);
  const wanted = choices.findIndex(category => item ? category.id === item.categoryId
    : options.category ? category.id === options.category.id && category.kind === options.category.kind
    : category.kind === "personal");

  const { form, status, save, run, show } = calendarDialog(entry ? "Задача" : "Новая задача", options.send, options.changed);
  const title = field(form, "Название", input("text", entry?.title ?? ""));
  title.required = true;
  title.readOnly = Boolean(task);
  const category = field(form, "Категория", select(choices.map((choice, index) => [String(index), choice.name]), String(Math.max(0, wanted))));
  category.disabled = Boolean(task);
  const priority = field(form, "Приоритет", select([["3", "Высокий"], ["2", "Средний"], ["1", "Низкий"], ["0", "Без приоритета"]], String(entry?.priority ?? options.priority ?? 0)));
  const date = field(form, "Дата", input("date", initial.date));
  const start = field(form, "Начало", input("time", initial.start));
  const endDate = field(form, "Дата окончания", input("date", initial.endDate));
  const end = field(form, "Окончание", input("time", initial.end));

  const repeat = repeatFields(item?.rule);
  const repeats = element("fieldset", "calendar-repeat");
  const frequency = field(repeats, "Повторять", select([["", "Не повторять"], ["daily", "По дням"], ["weekly", "По неделям"], ["monthly", "По месяцам"], ["yearly", "По годам"]], repeat.frequency));
  const interval = field(repeats, "Интервал", input("number", String(repeat.interval)));
  interval.min = "1";
  const weekdays = element("div", "calendar-weekdays");
  const days = ([[1, "Пн"], [2, "Вт"], [3, "Ср"], [4, "Чт"], [5, "Пт"], [6, "Сб"], [0, "Вс"]] as const).map(([day, name]) => {
    const box = field(weekdays, name, input("checkbox", String(day)));
    box.checked = repeat.weekdays.includes(day);
    return box;
  });
  repeats.append(weekdays);
  const until = field(repeats, "До даты", input("date", repeat.until));
  const count = field(repeats, "Или число раз", input("number", repeat.count ? String(repeat.count) : ""));
  count.min = "1";
  form.append(repeats);

  const scope = select([["this", "Только это"], ["following", "Это и следующие"], ["all", "Все"]], "this");
  if (item?.rule) field(form, "Изменить или удалить", scope);
  const note = field(form, "Заметка", document.createElement("textarea"));
  note.maxLength = 4000;
  note.value = item?.note ?? "";

  if (!choices.length) status.textContent = "Сначала создайте категорию.";
  save.disabled = !choices.length;

  function update() {
    const space = choices[Number(category.value)]?.kind === "space";
    note.parentElement!.hidden = space;
    endDate.parentElement!.hidden = space && !start.value;
    repeats.hidden = space || Boolean(task || item?.completed || item?.seriesId);
    for (const control of [interval, until, count]) control.parentElement!.hidden = !frequency.value;
    weekdays.hidden = frequency.value !== "weekly";
  }
  form.addEventListener("change", update);
  // A changed rule cannot apply to a single occurrence.
  repeats.addEventListener("change", () => {
    scope.options[0].disabled = true;
    if (scope.value === "this") scope.value = "following";
  });
  // The end date keeps its distance from the start date.
  let previous = initial.date;
  date.addEventListener("change", () => {
    endDate.value = date.value && previous && endDate.value ? dayDate(dayNumber(endDate.value) + dayNumber(date.value) - dayNumber(previous)) : date.value;
    previous = date.value;
  });

  form.addEventListener("submit", event => {
    event.preventDefault();
    const chosen = choices[Number(category.value)];
    if (readOnly || !chosen) return;
    const rule = repeats.hidden ? undefined : formRule({
      frequency: frequency.value as Rule["frequency"] | "", interval: Number(interval.value),
      weekdays: days.filter(box => box.checked).map(box => Number(box.value)), until: until.value, count: Number(count.value),
    });
    const schedule = formSchedule(current, { date: date.value, start: start.value, endDate: endDate.value, end: end.value }, zone, Boolean(rule));
    void run(saveRequests(entry ?? {}, current, { title: title.value.trim(), note: note.value, priority: Number(priority.value), category: chosen, schedule, rule, scope: scope.value as CalendarScope }));
  });

  update();
  const dialog = show(!readOnly && (item || entry?.block)
    ? { label: entry!.block ? "Убрать из расписания" : "Удалить", confirm: "Подтвердить удаление", request: () => deleteRequest(entry!, scope.value as CalendarScope) }
    : undefined);
  if (readOnly) {
    for (const control of form.querySelectorAll<HTMLInputElement>("input,select,textarea")) control.disabled = true;
    save.hidden = true;
  }
  return dialog;
}
