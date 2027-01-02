// Three-way merge of an edit that the server refused because the task has changed since.
export type CalendarFields = Record<string, unknown>;

// A schedule is one value: mixing the start of one side with the end of another could be invalid.
export const SCHEDULE = ["startDate", "endDate", "startsAt", "endsAt", "timeZone"];
const GROUPS = [["title"], ["note"], ["priority"], ["categoryId"], ["rule"], ["completed"], SCHEDULE];

function canonical(key: string, value: unknown) {
  if ((key === "startsAt" || key === "endsAt") && typeof value === "string") return String(Date.parse(value));
  if (value && typeof value === "object") return JSON.stringify(Object.entries(value).sort(([a], [b]) => a.localeCompare(b)));
  return JSON.stringify(value ?? "");
}

export const sameCalendarFields = (a: CalendarFields, b: CalendarFields) => GROUPS.flat().every(key => canonical(key, a[key]) === canonical(key, b[key]));

// `merged` keeps my value for a conflicting field until the user chooses.
export function mergeCalendarFields(base: CalendarFields, mine: CalendarFields, theirs: CalendarFields) {
  const merged: CalendarFields = { ...theirs };
  const conflicts: string[] = [];
  for (const group of GROUPS) {
    const equal = (a: CalendarFields, b: CalendarFields) => group.every(key => canonical(key, a[key]) === canonical(key, b[key]));
    if (equal(mine, base) || equal(mine, theirs)) continue;
    if (!equal(theirs, base)) conflicts.push(group === SCHEDULE ? "schedule" : group[0]);
    for (const key of group) {
      if (mine[key] === undefined) delete merged[key];
      else merged[key] = mine[key];
    }
  }
  return { merged, conflicts };
}
