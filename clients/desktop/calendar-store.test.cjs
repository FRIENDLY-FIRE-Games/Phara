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
  const state = { cookie: "a".repeat(43), status: 200, accountId: 7, serverScope:"scope", online: true, time: 1_800_000_000_000 };
  const session = { cookies: { get: async () => state.cookie ? [{ name: "__Host-phara_session", value: state.cookie, secure: true, httpOnly: true, hostOnly: true, path: "/" }] : [] } };
  const fetcher = async () => {
    if (!state.online) throw new TypeError("offline");
    const status = state.cookie ? state.status : 401;
    return { status, json: async () => ({ accountId: state.accountId, serverScope: state.serverScope, offlineSeconds: 7 * 24 * 3600 }) };
  };
  const store = createCalendarStore({ root, safeStorage, fetcher, now: () => state.time, capture: () => ({ origin, profileId, session }) });
  return { root, state, store, session, fetcher };
}

test("the review copy is encrypted and cannot open after losing network or cookie", async t => {
  const { root, state, store } = setup(t);
  assert.deepEqual(await store.open(), { state: "online", accountId: 7, revision: 0, data: null, until: state.time + 7 * DAY });
  assert.deepEqual(await store.save(7, 0, "secret plan"), { saved: true, revision: 1 });
  assert.deepEqual(await store.save(7, 0, "stale"), { saved: false });
  const [file] = fs.readdirSync(path.join(root, "calendar-v1"));
  assert.equal(fs.readFileSync(path.join(root, "calendar-v1", file)).includes("secret plan"), false);
  Object.assign(state, { online: false, cookie: undefined, time: state.time + 6 * DAY });
  assert.deepEqual(await store.open(), {state:"locked"});
  await assert.rejects(store.load(7), /calendar-locked/);
  await assert.rejects(store.save(7, 1, "no"), /calendar-locked/);
  Object.assign(state,{online:true,cookie:"a".repeat(43)});
  assert.equal((await store.open()).data,"secret plan");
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
  await assert.rejects(store.load(7), /calendar-locked/);
  await assert.rejects(store.save(7, 1, "no"), /calendar-locked/);
  state.online = false;
  assert.deepEqual(await store.open(), { state: "locked" });
  Object.assign(state, { online: true, status: 200, cookie: "b".repeat(43) });
  assert.equal((await store.open()).data, "unsent");
  state.accountId = 8;
  assert.deepEqual(await store.open(), {state:"locked"});
  await assert.rejects(store.load(8), /calendar-locked/);
  state.accountId=7; assert.equal((await store.open()).data,"unsent");
});

test("no native IPC can be registered even with another cache's approval", () => {
  const handlers=new Map();
  assert.equal(registerCalendarStore({enabled:true,ipcMain:{handle:(k,v)=>handlers.set(k,v)}}),false);
  assert.equal(registerCalendarStore({enabled:false,ipcMain:{handle:(k,v)=>handlers.set(k,v)}}),false);
  assert.equal(handlers.size,0);
});

test("direct load/save recheck current server before disk authorization", async t=>{
  const {state,store}=setup(t);await store.open();await store.save(7,0,"pending");
  for(const status of [401,403,404,429,500,302]) {
    state.status=status;
    await assert.rejects(store.load(7),/calendar-locked/);
    await assert.rejects(store.save(7,1,"new"),/calendar-locked/);
  }
  state.status=200;state.accountId=8;
  await assert.rejects(store.load(7),/calendar-locked/);
  await assert.rejects(store.load(8),/calendar-locked/);
  state.accountId=7;state.serverScope="foreign";await assert.rejects(store.load(7),/calendar-locked/);assert.deepEqual(await store.open(),{state:"locked"});
  state.serverScope="scope";state.time+=7*DAY;await assert.rejects(store.load(7),/calendar-locked/);
  assert.equal((await store.open()).data,"pending");
});

test("signing out removes the copy", async t => {
  const { root, state, store } = setup(t);
  await store.open();
  await store.save(7, 0, "gone");
  assert.equal(purgeCalendar(root, { origin, profileId }), true);
  Object.assign(state, { online: false });
  assert.deepEqual(await store.open(), { state: "locked" });
});

// Execute the actual preload with a synthetic main-frame context. No Electron
// runtime, user profile or installed package is accessed.
test("Calendar capability stays absent in main/subframe and other-cache admitted contexts",()=>{
 const vm=require("node:vm"),source=fs.readFileSync(path.join(__dirname,"preload.cjs"),"utf8");
 for(const main of [true,false]) for(const task of [true,false]) {
  const exposed={},calls=[];
  vm.runInNewContext(source,{require:()=>({contextBridge:{exposeInMainWorld:(name,value)=>exposed[name]=value},ipcRenderer:{on(){},invoke(...args){calls.push(args);},send(...args){calls.push(args);}}}),process:{isMainFrame:main,argv:[`--phara-guest-origin=${origin}`,...(task?["--phara-task-page-cache=1"]:[])]},location:{origin,protocol:"https:"},navigator:{}});
  assert.equal(exposed.pharaCalendar,undefined);assert.equal(calls.some(([channel])=>channel.startsWith("phara:calendar-")),false);
  if(main&&task)assert.ok(exposed.pharaTaskPageCache);
 }
});
