import { readFile, writeFile } from "node:fs/promises";
import { performance } from "node:perf_hooks";
import { setTimeout as sleep } from "node:timers/promises";
import { chromium } from "playwright-core";

const interval = 5000;
const limits = { open: 1000, search: 500, mentions: 500 };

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
  await page.locator("#account-email").filter({ hasText: user.email }).waitFor();
  await page.locator("#library-folder").filter({ hasText: user.folder }).waitFor();
  await page.locator("#library-documents").getByRole("button", { name: title(user.first), exact: true }).waitFor();
  return { page, user };
}

function title(id) {
  return `Документ нагрузки ${String(id).padStart(5, "0")}`;
}

function operationFor(worker, slot, user) {
  const pick = (worker + slot) % 10;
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

async function run() {
  const settings = config();
  const fixture = JSON.parse(await readFile(settings.fixture, "utf8"));
  if (fixture.documents !== 10000 || fixture.collaborative !== 2000 || fixture.users?.length !== 50) {
    throw new Error("Create the REQ-065 fixture before starting this runner");
  }
  const healthRequestP50Milliseconds = await probe(settings.origin);
  const selected = settings.users === 50 ? fixture.users
    : Array.from({ length: settings.users }, (_, i) => fixture.users[Math.floor(i * fixture.users.length / settings.users)]);
  const browser = await chromium.launch({
    executablePath: settings.executablePath,
    args: ["--disable-backgrounding-occluded-windows", "--disable-background-timer-throttling", "--disable-renderer-backgrounding"],
  });
  try {
    const sessions = [];
    for (let i = 0; i < selected.length; i += 5) {
      sessions.push(...await Promise.all(selected.slice(i, i + 5).map(user => openSession(browser, settings.origin, user))));
    }
    console.log(`Prepared ${sessions.length} browser sessions. Warmup: ${settings.warmupSeconds}s. Measure: ${settings.measureSeconds}s.`);
    const results = Object.fromEntries(Object.keys(limits).map(kind => [kind, { time: [], errors: {}, missed: 0 }]));
    const scheduling = [];
    const startedAt = new Date().toISOString();
    const start = performance.now() + 300;
    const measured = start + settings.warmupSeconds * 1000;
    const end = measured + settings.measureSeconds * 1000;
    const browserVersion = browser.version();
    await Promise.all(sessions.map(async ({ page, user }, worker) => {
      for (let slot = 0, due = start + worker * interval / sessions.length; due < end; slot++, due += interval) {
        const item = operationFor(worker, slot, user);
        const group = results[item.kind];
        const recorded = due >= measured;
        await sleep(Math.max(0, due - performance.now()));
        const late = performance.now() - due;
        if (late >= interval || performance.now() >= end) {
          if (recorded) group.missed++;
          continue;
        }
        if (recorded) scheduling.push(late);
        let result;
        try {
          result = await page.evaluate(measure, item);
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
      goalMilliseconds: limits[kind],
    }]));
    const count = Object.values(operations).reduce((sum, row) => sum + row.success + row.failed, 0);
    const meetsLatencyAndRate = Object.values(operations).every(row =>
      row.p95Milliseconds !== null && row.p95Milliseconds <= row.goalMilliseconds && !row.failed && !row.missed,
    );
    const report = {
      startedAt, origin: settings.origin, serverProfile: settings.serverProfile, browserVersion,
      documents: fixture.documents, collaborativeDocuments: fixture.collaborative,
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
