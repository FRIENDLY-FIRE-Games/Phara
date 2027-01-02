"use strict";
const { test } = require("node:test"), assert = require("node:assert/strict");
const fs = require("node:fs"), os = require("node:os"), path = require("node:path");
const { createCalendarStore, purgeCalendar, registerCalendarStore } = require("./calendar-store.cjs");

const DAY = 24 * 3600 * 1000;
const origin = "https://phara.example", profileId = "63b60d51-7692-4c48-9cc2-44bc578b271a";
const flip = bytes => Buffer.from(bytes.map(byte => byte ^ 90));
const safeStorage = { isEncryptionAvailable: () => true, encryptString: text => flip(Buffer.from(text)), decryptString: bytes => flip(bytes).toString() };

function setup(t) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "phara-calendar-"));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const state = { cookie: "a".repeat(43), status: 200, accountId: 7, online: true, time: 1_800_000_000_000 };
  const session = { cookies: { get: async () => state.cookie ? [{ name: "__Host-phara_session", value: state.cookie, secure: true, httpOnly: true, hostOnly: true, path: "/" }] : [] } };
  const fetcher = async () => {
    if (!state.online) throw new TypeError("offline");
    const status = state.cookie ? state.status : 401;
    return { status, json: async () => ({ accountId: state.accountId, serverScope: "scope", offlineSeconds: 7 * 24 * 3600 }) };
  };
  const store = createCalendarStore({ root, safeStorage, fetcher, now: () => state.time, capture: () => ({ origin, profileId, session }) });
  return { root, state, store, session, fetcher };
}

test("the saved copy is encrypted and opens without a network, also after the sign-in expired", async t => {
  const { root, state, store } = setup(t);
  assert.deepEqual(await store.open(), { state: "online", accountId: 7, revision: 0, data: null, until: state.time + 7 * DAY });
  assert.deepEqual(await store.save(7, 0, "secret plan"), { saved: true, revision: 1 });
  assert.deepEqual(await store.save(7, 0, "stale"), { saved: false });
  const [file] = fs.readdirSync(path.join(root, "calendar-v1"));
  assert.equal(fs.readFileSync(path.join(root, "calendar-v1", file)).includes("secret plan"), false);
  Object.assign(state, { online: false, cookie: undefined, time: state.time + 6 * DAY });
  assert.equal((await store.open()).data, "secret plan");
  assert.deepEqual(await store.load(7), { revision: 1, data: "secret plan" });
  await assert.rejects(store.load(8), /calendar-locked/);
});

test("it locks after seven days, beside another session and when the clock goes back", async t => {
  const { state, store } = setup(t);
  await store.open();
  const checked = state.time;
  state.online = false;
  state.cookie = "b".repeat(43);
  assert.deepEqual(await store.open(), { state: "locked" });
  state.cookie = undefined;
  state.time = checked + 7 * DAY;
  assert.deepEqual(await store.open(), { state: "locked" });
  state.time = checked - DAY;
  assert.deepEqual(await store.open(), { state: "locked" });
});

test("a refusal locks the copy and keeps it for the same account only", async t => {
  const { state, store } = setup(t);
  await store.open();
  await store.save(7, 0, "unsent");
  state.status = 401;
  assert.deepEqual(await store.open(), { state: "locked" });
  state.online = false;
  assert.deepEqual(await store.open(), { state: "locked" });
  Object.assign(state, { online: true, status: 200, cookie: "b".repeat(43) });
  assert.equal((await store.open()).data, "unsent");
  state.accountId = 8;
  assert.equal((await store.open()).data, null);
});

test("the host names the server profile and purges its copy", async t => {
  const { root, session, fetcher } = setup(t);
  const handlers = new Map(), server = { origin, profileId };
  const contents = { session, isDestroyed: () => false };
  const entry = { server, view: { webContents: contents }, documentGeneration: 1 };
  const control = registerCalendarStore({
    enabled: true, ipcMain: { handle: (channel, handler) => handlers.set(channel, handler) },
    guest: () => entry, profile: () => session, epoch: () => 0,
    privateRoot: () => root, existingRoot: () => root, safeStorage, fetcher,
  });
  const call = (name, ...args) => handlers.get(`phara:calendar-${name}`)({}, ...args);
  await call("open");
  assert.deepEqual(await call("save", 7, 0, "plan"), { saved: true, revision: 1 });
  assert.equal(control.purge(server), true);
  await assert.rejects(call("load", 7), /calendar-locked/);
  contents.session = {};
  await assert.rejects(call("open"), /calendar-stale/);
});

test("signing out removes the copy", async t => {
  const { root, state, store } = setup(t);
  await store.open();
  await store.save(7, 0, "gone");
  assert.equal(purgeCalendar(root, { origin, profileId }), true);
  Object.assign(state, { online: false });
  assert.deepEqual(await store.open(), { state: "locked" });
});
