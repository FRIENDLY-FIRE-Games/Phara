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

  // A record is never an offline authorization. Only after a fresh server check.
  function usable(record, cookie) {
    const time = now();
    return Boolean(record?.session && cookie && record.session === digest(cookie) &&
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
    if (!cookie) return LOCKED;
    const server = await check(binding.origin, cookie);
    await context(asked);
    if (!server || server.denied || server.unsupported) return LOCKED;
    const previous = read(binding), { accountId, serverScope } = server;
    // Never replace another account's encrypted pending data. Separate accounts
    // need a separately reviewed storage namespace before any native enablement.
    if (previous && (previous.accountId !== accountId || previous.serverScope !== serverScope)) return LOCKED;
    const record = {
      origin: binding.origin, profileId: binding.profileId, accountId, serverScope, session: digest(cookie),
      checkedAt: now(), seenAt: now(), offlineMs: Math.min(server.offlineSeconds * 1000, MAX_OFFLINE),
      revision: previous?.revision ?? 0, data: previous?.data ?? null,
    };
    write(binding, record);
    return { state: "online", accountId, revision: record.revision, data: record.data, until: record.checkedAt + record.offlineMs };
  }

  async function access(accountId) {
    const asked = await context(), { binding, cookie } = asked;
    if (!cookie || !positive(accountId)) throw Error("calendar-locked");
    const server = await check(binding.origin, cookie);
    await context(asked);
    if (!server || server.denied || server.unsupported || server.accountId !== accountId) throw Error("calendar-locked");
    const record = read(binding);
    if (!usable(record, cookie) || record.accountId !== accountId || record.serverScope !== server.serverScope) throw Error("calendar-locked");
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

// Calendar provider admission is deliberately absent. Existing cache approvals
// cannot enable it, including in signed mode1. The next reviewed implementation
// must bind current selected route/profile/account/session and host-owned lease.
function registerCalendarStore() { return false; }

module.exports = { createCalendarStore, purgeCalendar, registerCalendarStore };
