import { readFile, writeFile } from "node:fs/promises";
import { performance } from "node:perf_hooks";
import { setTimeout as sleep } from "node:timers/promises";
import { chromium } from "playwright-core";

const interval = 5000;
const limits = { open: 1000, search: 500, mentions: 500 };
const taskLimits = { taskSearch: 500, taskOpen: 1000, taskTable: 1000, taskBoard: 1000, taskEdit: 1000 };

function integer(name, fallback, min, max) {
  const value = Number(process.env[name] ?? fallback);
  if (!Number.isInteger(value) || value < min || value > max) {
    throw new Error(`${name} must be an integer from ${min} through ${max}`);
  }
  return value;
}

function config() {
  const address = new URL(process.env.PHARA_LOAD_URL ?? "http://127.0.0.1:8081");
  if (address.username || address.password || address.search || address.hash || address.pathname !== "/" ||
      (address.protocol !== "https:" &&
       !(address.protocol === "http:" && ["localhost", "127.0.0.1", "[::1]"].includes(address.hostname)))) {
    throw new Error("PHARA_LOAD_URL must be an HTTPS origin or a loopback HTTP origin");
  }
  return {
    origin: address.origin,
    fixture: process.env.PHARA_LOAD_FIXTURE ?? ".build/phara-load-fixture.json",
    report: process.env.PHARA_LOAD_REPORT ?? ".build/phara-load-report.json",
    executablePath: process.env.PHARA_LOAD_BROWSER,
    serverProfile: process.env.PHARA_LOAD_SERVER_PROFILE ?? "unspecified",
    users: integer("PHARA_LOAD_USERS", 50, 1, 50),
    warmupSeconds: integer("PHARA_LOAD_WARMUP", 60, 0, 3600),
    measureSeconds: integer("PHARA_LOAD_SECONDS", 600, 5, 7200),
  };
}

async function openSession(browser, origin, user) {
  const context = await browser.newContext();
  await context.addCookies([{
    url: origin,
    name: origin.startsWith("https:") ? "__Host-phara_session" : "phara_session",
    value: user.token,
    httpOnly: true,
    secure: origin.startsWith("https:"),
    sameSite: "Strict",
  }]);
  const page = await context.newPage();
  page.setDefaultTimeout(20000);
  await page.goto(`${origin}/?space=${user.space}&document=${user.first}`, { waitUntil: "domcontentloaded" });
  await page.locator("#account").waitFor();
  // Identity lives in a closed profile popover. Wait for its data, not its visibility.
  await page.locator("#account-email").filter({ hasText: user.email }).waitFor({ state: "attached" });
  await page.locator("#library-documents").getByRole("button",{name:user.folder,exact:true}).waitFor();
  await page.locator("#library-documents").getByRole("button", { name: title(user.first), exact: true }).waitFor();
  return { page, user };
}

function title(id) {
  return `Документ нагрузки ${String(id).padStart(5, "0")}`;
}

function operationFor(worker, slot, user, mixed) {
  const phase = mixed ? Math.floor((worker + slot) / 2) : worker + slot;
  if (mixed && (worker + slot) % 2 !== 0) {
    const pick = phase % 10;
    const number = 1 + ((worker * 17 + slot * 37) % 200) * 10;
    const kind = pick < 2 ? "taskSearch" : pick < 4 ? "taskTable" : pick < 6 ? "taskBoard"
      : user.role === "editor" ? "taskEdit" : "taskOpen";
    return { kind, number: `LOAD${user.space}-${number}`, worker, slot };
  }
  const pick = phase % 10;
  const kind = pick < 5 ? "open" : pick < 8 ? "search" : "mentions";
  const index = (worker * 17 + slot * 37) % user.count;
  const id = user.first + index;
  const item = {
    kind, id, title: title(id), source: user.first + (index + user.count - 1) % user.count, space: user.space,
    maxSpace: user.role === "editor" ? 4 : 3,
  };
  if (kind === "search") {
    const form = (worker + Math.floor(slot / 10)) % 5;
    const padded = String(id).padStart(5, "0");
    item.term = form === 0 ? "Процедура дежурства" : form === 1 ? `--fixture-id=${padded}`
      : form === 2 ? `таблицанагрузки${padded}` : `Фарапроверка${padded}`;
    item.exact = form === 1;
    item.expectDocument = form !== 0;
  }
  return item;
}

// Runs in the page to keep automation transport latency out of the samples.
function measure(item) {
  const search = item.kind === "search";
  const navigation = document.querySelector(`button[data-view="${search ? "search" : "documents"}"]`);
  if (navigation && !navigation.hasAttribute("aria-current")) navigation.click();
  const root = document.querySelector(search ? "#document-search-results" : "#document-panel");
  const status = document.querySelector(search ? "#document-search-status" : "#library-status");
  const form = document.querySelector("#document-search");
  const row = search ? undefined : Array.from(document.querySelectorAll("#library-documents button"))
    .find(button => button.textContent === item.title);
  if (!search && !row) return { error: "fixture-document-missing" };
  if (search) {
    form.elements.namedItem("query").value = item.term;
    form.elements.namedItem("exact").checked = item.exact;
    if (item.mixed) form.elements.namedItem("type").value = "documents";
  }
  const started = performance.now();
  return new Promise(resolve => {
    let timer;
    const observer = new MutationObserver(check);
    function finish(error) {
      observer.disconnect();
      clearTimeout(timer);
      resolve(error ? { error } : { milliseconds: performance.now() - started });
    }
    function check() {
      if (search) {
        if (Array.from(root.querySelectorAll("a[href]")).some(link => Number(new URL(link.href).searchParams.get("space")) > item.maxSpace)) {
          return finish("search-result-outside-permitted-spaces");
        }
        const result = root.querySelector(item.expectDocument
          ? `a[href="/?space=${item.space}&document=${item.id}"]`
          : "a[href]");
        if (result?.getClientRects().length) return finish();
      } else {
        const heading = document.querySelector("#document-display-title");
        const input = document.querySelector("#document-title");
        const actual = heading.hidden ? input.value : heading.textContent;
        const editor = document.querySelector("#document-editor .tiptap");
        if (!root.hidden && actual === item.title && editor?.getClientRects().length) {
          if (item.kind === "open") return finish();
          const link = document.querySelector(`#document-mention-list a[href^="/?space=${item.space}&document=${item.source}&"]`);
          if (link?.getClientRects().length) return finish();
        }
      }
      if (/^(Не удалось|Поиск занял|Совпадений в доступных документах нет)/.test(status.textContent.trim())) {
        finish(status.textContent.trim());
      }
    }
    const changes = { attributes: true, childList: true, subtree: true, characterData: true };
    observer.observe(root, changes);
    observer.observe(status, changes);
    timer = setTimeout(() => finish("ui-timeout"), 10000);
    if (search) form.requestSubmit();
    else row.click();
  });
}

async function prepareTaskAction(page, item) {
  if (item.kind === "taskSearch") return;
  // Prepare the same UI state in one browser call. Do not spend the scheduled
  // user's time in multiple transport round trips before the measured action.
  item.number = await page.evaluate(async item => {
    const find = selector => document.querySelector(selector);
    const visible = element => element?.getClientRects().length > 0;
    function waitFor(test) {
      return new Promise((resolve, reject) => {
        const observer = new MutationObserver(check);
        const timer = setTimeout(() => finish(undefined), 20000);
        function finish(value) {
          observer.disconnect();
          clearTimeout(timer);
          if (value) resolve(value);
          else reject(new Error("Task preparation timed out"));
        }
        function check() {
          const value = test();
          if (value) finish(value);
        }
        observer.observe(document.querySelector("main") ?? document.body,
          { attributes: true, childList: true, subtree: true, characterData: true });
        check();
      });
    }
    const enabled = selector => {
      const element = find(selector);
      return visible(element) && !element.disabled ? element : undefined;
    };
    const nav = await waitFor(() => enabled('button[data-view="tasks"]'));
    if (!nav.hasAttribute("aria-current")) nav.click();
    const refresh = () => enabled("#task-refresh");
    await waitFor(refresh);
    const back = find("#task-card-back");
    if (visible(back)) back.click();
    if (item.kind === "taskTable" || item.kind === "taskBoard") return item.number;
    const listTab = await waitFor(() => enabled('button[data-task-layout="table"]'));
    if (listTab.getAttribute("aria-pressed") !== "true") listTab.click();
    const rows = await waitFor(() => {
      const list = find("#task-list");
      return visible(list) && list.rows.length ? list.rows : undefined;
    });
    const count = rows.length;
    let index = item.kind === "taskEdit" ? item.worker % count : item.slot % count;
    if (item.kind === "taskOpen" && rows[index].hasAttribute("data-selected")) index = (index + 1) % count;
    const row = rows[index];
    const number = row.dataset.taskNumber;
    if (!number) throw new Error("Missing task number on list row");
    if (item.kind === "taskEdit") {
      row.querySelector("button[aria-label]").click();
      await waitFor(() => find("#task-number").textContent.endsWith(` · ${number}`));
      const edit = await waitFor(() => enabled("#task-edit-open"));
      edit.click();
      await waitFor(() => visible(find("#task-edit")) && refresh());
    }
    return number;
  }, item);
  if (item.kind === "taskEdit") {
    // Prepare the actual editor value before timing the save, just as the old
    // textarea assignment was outside the measured interval. The hidden form
    // adapter is not an edit surface and must not be changed directly.
    item.description = `Нагрузка: ${item.worker}/${item.slot} (${Date.now()})`;
    await page.locator('#task-edit .compact-prosemirror[contenteditable="true"]').fill(item.description);
  }
}

function measureTask(item) {
  const find = selector => document.querySelector(selector);
  const visible = node => node?.getClientRects().length > 0;
  const search = find("#document-search");
  const edit = find("#task-edit");
  let action, ready;
  let feedback = find("#task-message");
  switch (item.kind) {
    case "taskSearch": {
      const nav = find('button[data-view="search"]');
      if (!nav.hasAttribute("aria-current")) nav.click();
      search.elements.namedItem("query").value = item.number;
      search.elements.namedItem("type").value = "tasks";
      search.elements.namedItem("exact").checked = false;
      action = () => search.requestSubmit();
      ready = () => Array.from(find("#task-search-results").querySelectorAll("button")).some(button =>
        visible(button) && button.textContent.startsWith(item.number + " "));
      feedback = find("#task-search-status");
      break;
    }
    case "taskOpen": {
      const row = Array.from(find("#task-list").rows).find(row => row.dataset.taskNumber === item.number);
      if (!row) return { error: "fixture-card-missing" };
      action = () => row.querySelector("button[aria-label]").click();
      ready = () => visible(find("#task-card")) && find("#task-number").textContent.endsWith(` · ${item.number}`);
      break;
    }
    case "taskEdit": {
      const description = item.description;
      action = () => edit.requestSubmit();
      ready = () => find("#task-description").textContent === description;
      feedback = find("#task-edit-message");
      break;
    }
    default: {
      const target = item.kind === "taskBoard" ? "board" : "table";
      const selector = target === "board" ? "#task-board [data-task-id]" : "#task-list tr";
      const tab = find(`button[data-task-layout="${target}"]`);
      if (!visible(tab) || tab.disabled) return { error: "task-layout-control-unavailable" };
      let previous;
      action = () => {
        if (tab.getAttribute("aria-pressed") !== "true") tab.click();
        previous = find(selector);
        find("#task-refresh").click();
      };
      ready = () => !previous?.isConnected && visible(find(selector));
    }
  }
  const started = performance.now();
  return new Promise(resolve => {
    const observer = new MutationObserver(check);
    const timer = setTimeout(() => finish("ui-timeout"), 10000);
    observer.observe(document.querySelector("main") ?? document.body,
      { attributes: true, childList: true, subtree: true, characterData: true });
    function finish(error) {
      observer.disconnect();
      clearTimeout(timer);
      resolve(error ? { error } : { milliseconds: performance.now() - started });
    }
    function check() {
      if (ready()) finish();
      else if (/^(Не удалось|Совпадений в доступных карточках нет)/.test(feedback?.textContent.trim())) {
        finish(feedback.textContent.trim());
      }
    }
    action();
    check();
  });
}

function percentile(samples, ratio) {
  if (!samples.length) return null;
  const ordered = [...samples].sort((a, b) => a - b);
  return Math.round(ordered[Math.ceil(ratio * ordered.length) - 1] * 10) / 10;
}

async function probe(origin) {
  const samples = [];
  for (let i = 0; i < 5; i++) {
    const start = performance.now();
    const response = await fetch(origin + "/healthz", { cache: "no-store", signal: AbortSignal.timeout(5000) });
    if (!response.ok || (await response.text()).trim() !== "ok") throw new Error("Phara health check failed");
    samples.push(performance.now() - start);
  }
  return percentile(samples, 0.5);
}

// Exercise all measured paths once on an isolated mixed fixture. This is a functional
// smoke test, deliberately not a measurement of REQ-203/204 capacity.
async function smoke(browser, settings, fixture) {
  const editor = fixture.users.find(user => user.role === "editor");
  const reader = fixture.users.find(user => user.role === "reader");
  if (!editor || !reader) throw new Error("Mixed smoke fixture requires an editor and a reader");
  const sessions = await Promise.all([editor, reader].map(user => openSession(browser, settings.origin, user)));
  let passed = 0;
  async function check(page, user, item) {
    item.mixed = true;
    if (item.kind.startsWith("task")) await prepareTaskAction(page, item);
    const result = await page.evaluate(item.kind.startsWith("task") ? measureTask : measure, item);
    if (result.error) throw new Error(`${user.role} ${item.kind}: ${result.error}`);
    passed++;
    console.log(`PASS ${user.role} ${item.kind}`);
  }
  for (const { page, user } of sessions) {
    for (const [worker, slot] of [[3, 1], [1, 4], [0, 8]]) {
      await check(page, user, operationFor(worker, slot, user, false));
    }
    const number = `LOAD${user.space}-1`;
    for (const [slot, kind] of ["taskSearch", "taskTable", "taskBoard", "taskOpen"].entries()) {
      await check(page, user, { kind, number, worker: user.role === "editor" ? 0 : 1, slot });
    }
    if (user.role === "editor") {
      await check(page, user, { kind: "taskEdit", number, worker: 0, slot: 1 });
    } else {
      if (await page.locator("#task-edit-open").isVisible()) throw new Error("Reader can edit a task");
      passed++;
      console.log("PASS reader editing is unavailable");
    }
  }
  console.log(`Passed ${passed} functional browser checks; no latency or production acceptance claim.`);
}

async function run() {
  const args = process.argv.slice(2);
  if (args.length && (args.length !== 1 || args[0] !== "--smoke")) throw new Error("Usage: node deploy/load/run.mjs [--smoke]");
  const smokeOnly = args[0] === "--smoke";
  const settings = config();
  if (smokeOnly && !["localhost", "127.0.0.1", "[::1]"].includes(new URL(settings.origin).hostname)) {
    throw new Error("Smoke check must target a loopback-only synthetic fixture");
  }
  const fixture = JSON.parse(await readFile(settings.fixture, "utf8"));
  if (fixture.documents !== 10000 || fixture.collaborative !== 2000 || fixture.users?.length !== 50) {
    throw new Error("Create the REQ-065 fixture before starting this runner");
  }
  if (fixture.tasks !== undefined && fixture.tasks !== 10000) throw new Error("Expected 10,000 cards in the mixed fixture");
  const mixed = fixture.tasks === 10000;
  if (smokeOnly && !mixed) throw new Error("Create the mixed fixture with -tasks before running smoke");
  const goals = mixed ? { ...limits, ...taskLimits } : limits;
  const healthRequestP50Milliseconds = await probe(settings.origin);
  const selected = settings.users === 50 ? fixture.users
    : Array.from({ length: settings.users }, (_, i) => fixture.users[Math.floor(i * fixture.users.length / settings.users)]);
  const browser = await chromium.launch({
    executablePath: settings.executablePath,
    args: ["--disable-backgrounding-occluded-windows", "--disable-background-timer-throttling", "--disable-renderer-backgrounding"],
  });
  try {
    if (smokeOnly) {
      await smoke(browser, settings, fixture);
      return;
    }
    const sessions = [];
    for (let i = 0; i < selected.length; i += 5) {
      sessions.push(...await Promise.all(selected.slice(i, i + 5).map(user => openSession(browser, settings.origin, user))));
    }
    console.log(`Prepared ${sessions.length} browser sessions. Warmup: ${settings.warmupSeconds}s. Measure: ${settings.measureSeconds}s.`);
    const results = Object.fromEntries(Object.keys(goals).map(kind => [kind, { time: [], errors: {}, missed: 0 }]));
    const scheduling = [];
    const startedAt = new Date().toISOString();
    const start = performance.now() + 300;
    const warmup = settings.warmupSeconds * 1000;
    const duration = warmup + settings.measureSeconds * 1000;
    const end = start + duration;
    const browserVersion = browser.version();
    await Promise.all(sessions.map(async ({ page, user }, worker) => {
      const stagger = worker * interval / sessions.length;
      for (let slot = 0, offset = stagger; offset < duration; slot++, offset = stagger + slot * interval) {
        const due = start + offset;
        const item = operationFor(worker, slot, user, mixed);
        item.mixed = mixed;
        const group = results[item.kind];
        const recorded = offset >= warmup;
        await sleep(Math.max(0, due - performance.now()));
        const late = performance.now() - due;
        if (late >= interval || performance.now() >= end) {
          if (recorded) group.missed++;
          continue;
        }
        if (recorded) scheduling.push(late);
        let result;
        try {
          if (item.kind.startsWith("task")) {
            await prepareTaskAction(page, item);
            result = await page.evaluate(measureTask, item);
          } else {
            result = await page.evaluate(measure, item);
          }
        } catch {
          result = { error: "browser-evaluation-failed" };
        }
        if (!recorded) continue;
        if (result.error) {
          group.errors[result.error] = (group.errors[result.error] ?? 0) + 1;
        } else {
          group.time.push(result.milliseconds);
        }
      }
    }));
    const operations = Object.fromEntries(Object.entries(results).map(([kind, group]) => [kind, {
      success: group.time.length,
      failed: Object.values(group.errors).reduce((sum, count) => sum + count, 0),
      missed: group.missed,
      errors: group.errors,
      p50Milliseconds: percentile(group.time, 0.5),
      p95Milliseconds: percentile(group.time, 0.95),
      goalMilliseconds: goals[kind],
    }]));
    const count = Object.values(operations).reduce((sum, row) => sum + row.success + row.failed, 0);
    const meetsLatencyAndRate = Object.values(operations).every(row =>
      row.p95Milliseconds !== null && row.p95Milliseconds <= row.goalMilliseconds && !row.failed && !row.missed,
    );
    const report = {
      startedAt, origin: settings.origin, serverProfile: settings.serverProfile, browserVersion,
      documents: fixture.documents, collaborativeDocuments: fixture.collaborative, tasks: fixture.tasks,
      users: sessions.length, warmupSeconds: settings.warmupSeconds, measureSeconds: settings.measureSeconds,
      plannedActionsPerSecond: sessions.length * 1000 / interval,
      actualActionsPerSecond: Math.round(count / settings.measureSeconds * 100) / 100,
      healthRequestP50Milliseconds,
      schedulerP95Milliseconds: percentile(scheduling, 0.95),
      operations, meetsLatencyAndRate,
    };
    await writeFile(settings.report, JSON.stringify(report, null, 2) + "\n", { mode: 0o600 });
    console.log(JSON.stringify(report, null, 2));
    if (!meetsLatencyAndRate) process.exitCode = 1;
  } finally {
    await browser.close();
  }
}

run().catch(error => {
  console.error(`Phara load: ${error.message}`);
  process.exitCode = 1;
});
