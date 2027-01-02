"use strict";
// Encrypted calendar copy and unsent changes of one server profile. The page owns the content;
// this host module alone decides whether it may be read, also without a network.
const crypto = require("node:crypto"), fs = require("node:fs"), path = require("node:path");
const { profileHash } = require("./task-page-cache-broker.cjs");
const { getSessionCookie } = require("./update-source.cjs");

const MAX_DATA = 4 * 1024 * 1024, MAX_OFFLINE = 7 * 24 * 3600 * 1000, CLOCK_DRIFT = 5 * 60 * 1000;
const LOCKED = Object.freeze({ state: "locked" });
const digest = value => crypto.createHash("sha256").update(value).digest("hex");
const positive = value => Number.isSafeInteger(value) && value > 0;
const calendarFile = (root, scope) => path.join(root, "calendar-v1", `${profileHash(scope)}.bin`);

function purgeCalendar(root, scope) {
  const file = calendarFile(root, scope);
  fs.rmSync(`${file}.tmp`, { force: true });
  fs.rmSync(file, { force: true });
  return true;
}

function createCalendarStore({ root, safeStorage, capture, fetcher = fetch, now = Date.now }) {
  // The document and session that ask must still be the ones that receive the answer.
  async function context(asked) {
    const binding = capture();
    const cookie = (await getSessionCookie(binding.session, binding.origin))?.value;
    const latest = capture(), expected = asked?.binding ?? binding;
    if (asked && asked.cookie !== cookie || Object.keys(expected).some(key => expected[key] !== latest[key])) throw Error("calendar-stale");
    return { binding, cookie };
  }

  function read(binding) {
    try {
      const record = JSON.parse(safeStorage.decryptString(fs.readFileSync(calendarFile(root, binding))));
      if (record.origin === binding.origin && record.profileId === binding.profileId) return record;
    } catch { /* missing or unreadable */ }
  }

  function write(binding, record) {
    if (!safeStorage.isEncryptionAvailable()) throw Error("calendar-unavailable");
    const file = calendarFile(root, binding);
    fs.mkdirSync(path.dirname(file), { recursive: true, mode: 0o700 });
    fs.writeFileSync(`${file}.tmp`, safeStorage.encryptString(JSON.stringify(record)), { mode: 0o600, flush: true });
    fs.renameSync(`${file}.tmp`, file);
  }

  // Readable for a limited time after the server last confirmed the account, also once the sign-in
  // has expired and its cookie is gone, but never beside the cookie of another session.
  function usable(record, cookie) {
    const time = now();
    return Boolean(record?.session && (!cookie || record.session === digest(cookie)) &&
      time >= record.seenAt - CLOCK_DRIFT && time - record.checkedAt < record.offlineMs);
  }

  // Undefined means that the server could not be reached.
  async function check(origin, cookie) {
    try {
      const response = await fetcher(`${origin}/api/calendar/offline`, { headers: cookie ? { Cookie: `__Host-phara_session=${cookie}` } : {}, credentials: "omit", redirect: "error", cache: "no-store", signal: AbortSignal.timeout(5000) });
      if (response.status === 401 || response.status === 403) return { denied: true };
      if (response.status === 429 || response.status >= 500) return;
      if (response.status !== 200) return { unsupported: true };
      const value = await response.json();
      if (positive(value.accountId) && typeof value.serverScope === "string" && positive(value.offlineSeconds)) return value;
    } catch { /* no network, or an answer that is not from Phara */ }
  }

  async function open() {
    const asked = await context(), { binding, cookie } = asked;
    const server = await check(binding.origin, cookie);
    await context(asked);
    let record = read(binding);
    // Locked until the server confirms the same account again, so unsent changes survive a new sign-in.
    if (server?.denied && record) write(binding, { ...record, session: "" });
    if (server?.denied || server?.unsupported || server && !cookie) return LOCKED;
    if (server) {
      const { accountId, serverScope } = server;
      const same = record?.accountId === accountId && record.serverScope === serverScope;
      record = {
        origin: binding.origin, profileId: binding.profileId, accountId, serverScope, session: digest(cookie),
        checkedAt: now(), seenAt: now(), offlineMs: Math.min(server.offlineSeconds * 1000, MAX_OFFLINE),
        revision: same ? record.revision : 0, data: same ? record.data : null,
      };
    } else {
      if (!usable(record, cookie)) return LOCKED;
      record = { ...record, seenAt: Math.max(record.seenAt, now()) };
    }
    write(binding, record);
    const { accountId, revision, data } = record;
    return { state: server ? "online" : "offline", accountId, revision, data, until: record.checkedAt + record.offlineMs };
  }

  async function access(accountId) {
    const { binding, cookie } = await context();
    const record = read(binding);
    if (!usable(record, cookie) || record.accountId !== accountId) throw Error("calendar-locked");
    return { binding, record };
  }

  async function load(accountId) {
    const { record } = await access(accountId);
    return { revision: record.revision, data: record.data };
  }

  // Another tab may have saved meanwhile, so the caller names the copy that it changed.
  async function save(accountId, revision, data) {
    if (typeof data !== "string" || data.length > MAX_DATA) throw Error("calendar-quota");
    const { binding, record } = await access(accountId);
    if (record.revision !== revision) return { saved: false };
    write(binding, { ...record, revision: revision + 1, seenAt: Math.max(record.seenAt, now()), data });
    return { saved: true, revision: revision + 1 };
  }

  return Object.freeze({ open, load, save });
}

// The host derives the server, profile and session; the page cannot name them.
function registerCalendarStore({ enabled, ipcMain, guest, profile, epoch, privateRoot, existingRoot, safeStorage, fetcher }) {
  if (enabled !== true) return false;
  let root;
  const blocked = new Set();

  function store(event) {
    const assigned = guest(event), { server } = assigned, contents = assigned.view.webContents;
    if (blocked.has(server.profileId)) throw Error("calendar-locked");
    const capture = () => {
      const session = profile(server);
      if (guest(event) !== assigned || assigned.server !== server || contents.isDestroyed() || contents.session !== session) throw Error("calendar-stale");
      return { origin: server.origin, profileId: server.profileId, documentGeneration: assigned.documentGeneration, serverEpoch: epoch(server), session };
    };
    capture();
    root ??= privateRoot();
    return createCalendarStore({ root, safeStorage, capture, fetcher });
  }

  function purge(server) {
    if (server?.profileId === "legacy") return true;
    try {
      const dir = existingRoot();
      if (dir !== undefined) purgeCalendar(dir, server);
      blocked.delete(server.profileId);
      return true;
    } catch {
      blocked.add(server.profileId);
      return false;
    }
  }

  ipcMain.handle("phara:calendar-open", async event => store(event).open());
  ipcMain.handle("phara:calendar-load", async (event, accountId) => store(event).load(accountId));
  ipcMain.handle("phara:calendar-save", async (event, accountId, revision, data) => store(event).save(accountId, revision, data));
  return Object.freeze({ purge });
}

module.exports = { createCalendarStore, purgeCalendar, registerCalendarStore };
