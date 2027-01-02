import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";
const result = await build({entryPoints:["src/calendar-recurrence.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {dayNumber,dayDate,ruleDays,scheduleAt,inDays,seriesOccurrences} = await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));
const days = (rule, start, from, to) => ruleDays(rule, dayNumber(start), dayNumber(from), dayNumber(to)).map(dayDate);

test("calendar rules give the same dates as the server",()=>{
  assert.deepEqual(days({frequency:"daily",interval:2},"2027-01-01","2027-01-04","2027-01-09"),["2027-01-05","2027-01-07","2027-01-09"]);
  assert.deepEqual(days({frequency:"weekly",interval:2,weekdays:[5,1]},"2027-01-06","2027-01-01","2027-01-31"),["2027-01-08","2027-01-18","2027-01-22"]);
  assert.deepEqual(days({frequency:"monthly",interval:1},"2027-01-31","2027-01-01","2027-04-30"),["2027-01-31","2027-02-28","2027-03-31","2027-04-30"]);
  assert.deepEqual(days({frequency:"yearly",interval:1},"2028-02-29","2028-01-01","2032-12-31"),["2028-02-29","2029-02-28","2030-02-28","2031-02-28","2032-02-29"]);
  assert.deepEqual(days({frequency:"daily",interval:1,count:3},"2027-01-01","2027-01-03","2027-01-31"),["2027-01-03"]);
  assert.deepEqual(days({frequency:"daily",interval:1,until:"2027-01-03"},"2027-01-01","2027-01-01","2027-01-31"),["2027-01-01","2027-01-02","2027-01-03"]);
});

test("calendar occurrences keep local time across clock changes",()=>{
  for (const [timeZone,startsAt,day,want] of [
    ["Europe/Berlin","2027-03-27T08:00:00Z","2027-03-29","2027-03-29T07:00:00.000Z"],
    ["Europe/Berlin","2027-03-27T01:30:00Z","2027-03-28","2027-03-28T01:30:00.000Z"],
    ["Europe/Berlin","2027-10-30T00:30:00Z","2027-10-31","2027-10-31T01:30:00.000Z"],
    ["America/New_York","2027-11-06T05:30:00Z","2027-11-07","2027-11-07T05:30:00.000Z"],
  ]) {
    const endsAt = new Date(Date.parse(startsAt)+3_600_000).toISOString();
    assert.equal(scheduleAt({startsAt,endsAt,timeZone},dayNumber(day)).startsAt,want);
  }
});

test("calendar series drop skipped dates and keep entries that reach into the range",()=>{
  const daily = {frequency:"daily",interval:1};
  assert.deepEqual(seriesOccurrences({startDate:"2027-01-01",endDate:"2027-01-01",rule:daily,skips:["2027-01-05"]},"2027-01-04","2027-01-06","UTC").map(o=>o.occurrence),["2027-01-04","2027-01-06"]);
  assert.deepEqual(seriesOccurrences({startDate:"2027-01-01",endDate:"2027-01-03",rule:{frequency:"weekly",interval:1}},"2027-01-10","2027-01-10","UTC").map(o=>o.occurrence),["2027-01-08"]);
  const late = {startsAt:"2027-01-04T23:00:00Z",endsAt:"2027-01-04T23:30:00Z"};
  assert.equal(inDays(late,"2027-01-05","2027-01-05","Europe/Berlin"),true);
  assert.equal(inDays(late,"2027-01-05","2027-01-05","UTC"),false);
});
