import { nativeAccountID, nativeSessionHeaders } from "./native-session.js";
import * as Y from "yjs";
import { yXmlFragmentToProsemirrorJSON } from "@tiptap/y-tiptap";
import type { JSONContent } from "@tiptap/core";

type Checkpoint = { revision: number; version: number; generation: number; update?: string };
type DocumentCopy = { title: string; body: JSONContent };
type DeviceUpdate = { generation?: number; update?: string; confirm?: boolean; savedAt?: number; copy?: DocumentCopy };
type SyncStatus = { text: string; writable: boolean; recover: boolean; reload: boolean };
const remote = Symbol("server update");

class SyncError extends Error {
  constructor(readonly status: number) { super(status === 409 ? "collaboration-reset" : "sync"); }
}

export class CollaborativeEditor {
  readonly document = new Y.Doc();
  private readonly metadata = this.document.getMap<string>("phara");
  private readonly storageKey: string;
  private readonly deviceUpdates = new Map<string, string>();
  private serverVector: Uint8Array;
  revision: number;
  version: number;
  private changed = 0;
  private acknowledged = 0;
  private stored = true;
  private revoked = false;
  private needsConfirmation = false;
  private reviewBackups: Uint8Array[] = [];
  private closed = false;
  private reset = false;
  private paused = false;
  private pending?: Promise<boolean>;
  private timer?: number;
  private notify?: (status: SyncStatus) => void;

  private constructor(private readonly url: string, readonly clientId: string, prefix: string, readonly generation: number, initial: Checkpoint, private readonly boundAccount?: number) {
    const update = decode(initial.update!);
    Y.applyUpdate(this.document, update, remote);
    this.serverVector = Y.encodeStateVectorFromUpdate(update);
    this.revision = initial.revision;
    this.version = initial.version;
    this.storageKey = prefix + clientId;
    this.readDeviceUpdates(prefix);
    this.document.on("update", this.localChange);
  }

  static async open(path: string, identity: string, generation: number) {
    const client = crypto.randomUUID();
    const url = `${path}/sync?client=${client}&generation=${generation}`;
    const boundAccount = nativeAccountID();
    const initial = await fetchCheckpoint(url,undefined,boundAccount);
    if (!initial.update) throw new Error("sync");
    return new CollaborativeEditor(url, client, devicePrefix(path, identity), generation, initial, boundAccount);
  }

  get title() { return this.metadata.get("title") ?? ""; }
  get dirty() { return this.changed !== this.acknowledged; }
  get canLeave() { return !this.dirty || this.stored; }
  get writable() { return !this.revoked && !this.needsConfirmation && !this.reset; }

  start(notify: (status: SyncStatus) => void) {
    this.notify = notify;
    window.addEventListener("online", this.reconnect);
    window.addEventListener("offline", this.disconnected);
    window.addEventListener("pagehide", this.releaseIfIdle);
    this.report();
    this.schedule(0);
  }

  setTitle(title: string) {
    const name = title.trim();
    if (this.writable && name && name !== this.title) this.metadata.set("title", name);
  }

  recover() {
    if (!this.needsConfirmation || this.revoked) return;
    this.needsConfirmation = false;
    for (const update of this.reviewBackups) Y.applyUpdate(this.document, update);
    this.reviewBackups = [];
    if (this.dirty) this.persist();
    else this.removeAcknowledged();
    this.report();
    this.schedule(0);
  }

  // An outer space/document authority check can win the race with sync's
  // own denial. Persist the confirmation fence before the owner destroys
  // this editor; no revoked private DOM or automatic replay is needed.
  revokeAuthority() {
    if (this.closed) return;
    this.revoked = true;
    if (!this.dirty&&!this.needsConfirmation) return;
    this.needsConfirmation = true;
    // Keep an already stored copy fenced even if updating the current
    // snapshot encounters a storage quota error. Only our exact keys and
    // unchanged previously observed snapshots may be touched.
    for (const [key,expected] of [[this.storageKey,undefined] as const,...this.deviceUpdates]) {
      try {
        const raw=localStorage.getItem(key);
        if(!raw||(expected!==undefined&&raw!==expected))continue;
        const backup=JSON.parse(raw) as DeviceUpdate;
        if((backup.generation??1)!==this.generation||typeof backup.update!=="string"||backup.confirm)continue;
        localStorage.setItem(key,JSON.stringify({...backup,confirm:true}));
      }catch{/* The existing dirty-copy handling remains authoritative. */}
    }
    this.persist();
  }

  close() {
    this.closed = true;
    window.clearTimeout(this.timer);
    window.removeEventListener("online", this.reconnect);
    window.removeEventListener("offline", this.disconnected);
    window.removeEventListener("pagehide", this.releaseIfIdle);
    if (this.pending) void this.pending.then(this.releaseIfIdle);
    else this.releaseIfIdle();
    this.document.destroy();
  }

  async finish() {
    if (this.dirty && this.writable && navigator.onLine) {
      await this.pending;
      if (this.dirty) await this.sync();
    }
    return this.canLeave;
  }

  async freeze() {
    this.paused = true;
    window.clearTimeout(this.timer);
    await this.pending;
    return await this.sync() && !this.dirty && !this.needsConfirmation;
  }

  resume() {
    this.paused = false;
    this.schedule(0);
  }

  private releaseIfIdle = () => {
    if (this.dirty || this.reset || this.pending) return;
    void fetch(this.url, { method: "DELETE", headers:nativeSessionHeaders(undefined,this.boundAccount), keepalive: true, redirect: "error" }).catch(() => {});
  };

  private readDeviceUpdates(prefix: string) {
    try {
      const backups: DeviceUpdate[] = [];
      for (const [key, raw, backup] of deviceUpdates(prefix)) {
        if ((backup.generation ?? 1) !== this.generation || !backup.update) continue;
        backups.push(backup);
        this.deviceUpdates.set(key, raw);
      }
      this.needsConfirmation = backups.some(backup => backup.confirm);
      for (const backup of backups) {
        const bytes = decode(backup.update!);
        if (this.needsConfirmation) this.reviewBackups.push(bytes);
        else Y.applyUpdate(this.document, bytes);
      }
      if (backups.length && !this.needsConfirmation) this.changed++;
    } catch {
      this.stored = false;
    }
  }

  private localChange = (_update: Uint8Array, origin: unknown) => {
    if (origin === remote) return;
    this.changed++;
    this.persist();
    this.report();
    this.schedule(300);
  };

  private persist() {
    if (!this.dirty) return;
    try {
      const update = encode(Y.encodeStateAsUpdate(this.document));
      localStorage.setItem(this.storageKey, JSON.stringify({
        update, generation: this.generation, savedAt: Date.now(), confirm: this.revoked || this.needsConfirmation,
      }));
      this.stored = true;
    } catch {
      this.stored = false;
    }
  }

  private removeAcknowledged() {
    try {
      localStorage.removeItem(this.storageKey);
      for (const [key, value] of this.deviceUpdates) {
        if (localStorage.getItem(key) === value) localStorage.removeItem(key);
      }
      this.deviceUpdates.clear();
    } catch {
      // A retained update can be delivered again without changing the document.
    }
  }

  private schedule(milliseconds: number) {
    window.clearTimeout(this.timer);
    if (!this.closed && !this.paused && !this.reset) this.timer = window.setTimeout(() => void this.sync(), milliseconds);
  }

  private reconnect = () => this.schedule(0);
  private disconnected = () => { this.report(true); };

  private report(offline = false, problem?: string) {
    const retained = this.stored ? "Правки сохранены на этом устройстве." : "Правки пока только в этой вкладке.";
    let text = "Совместное редактирование. Изменения сохранены.";
    if (this.reset) {
      text = this.dirty ? `Общая версия или режим изменились. ${retained}` : "Обновляем состояние документа…";
    } else if (this.revoked) {
      text = this.dirty ? `Право редактирования отозвано. ${retained}` : "Право редактирования отозвано.";
    } else if (this.needsConfirmation) {
      text = "Право редактирования доступно. Подтвердите отправку сохранённых локальных правок.";
    } else if (problem) {
      text = `${problem} ${retained}`;
    } else if (offline || !navigator.onLine) {
      text = this.dirty ? `Связь потеряна. ${retained}` : "Связь потеряна. Можно продолжать ввод.";
    } else if (this.dirty) {
      text = "Сохраняем совместные правки…";
    }
    this.notify?.({
      text, writable: this.writable, recover: this.needsConfirmation && !this.revoked && !this.reset,
      reload: this.reset && this.canLeave,
    });
  }

  private sync(): Promise<boolean> {
    if (this.closed || this.reset) return Promise.resolve(false);
    this.pending ??= this.exchange().finally(() => { this.pending = undefined; });
    return this.pending;
  }

  private async exchange(): Promise<boolean> {
    let delay = 750;
    const send = this.dirty && this.writable;
    const sent = this.changed;
    try {
      const update = send ? Y.encodeStateAsUpdate(this.document, this.serverVector) : undefined;
      const query = send ? "" : `&after=${this.revision}`;
      const snapshot = await fetchCheckpoint(this.url + query, update, this.boundAccount);
      if (this.closed) return false;
      if (snapshot.update) {
        const bytes = decode(snapshot.update);
        Y.applyUpdate(this.document, bytes, remote);
        this.serverVector = Y.encodeStateVectorFromUpdate(bytes);
      }
      this.revision = snapshot.revision;
      this.version = snapshot.version;
      this.revoked = false;
      if (send) {
        this.acknowledged = sent;
        if (this.dirty) this.persist();
        else this.removeAcknowledged();
      }
      this.report();
      if (this.dirty && this.writable) delay = 100;
      return true;
    } catch (error) {
      if (this.closed) return false;
      delay = 2000;
      if (error instanceof SyncError && error.status === 409) {
        this.reset = true;
        this.persist();
        this.report();
      } else if (error instanceof SyncError && [401, 403, 404].includes(error.status)) {
        this.revoked = true;
        if (this.dirty) this.needsConfirmation = true;
        this.persist();
        this.report();
      } else if (error instanceof SyncError && error.status === 400) {
        this.report(false, "Сервер не принял изменение.");
        await fetchCheckpoint(`${this.url}&after=${this.revision}`,undefined,this.boundAccount).catch(() => {});
      } else if (error instanceof SyncError && error.status === 429) {
        this.report(false, "Сервер занят. Повторяем сохранение.");
      } else {
        this.report(true);
      }
      return false;
    } finally {
      this.schedule(delay);
    }
  }
}

function devicePrefix(path: string, identity: string) {
  return `phara-collaboration:${encodeURIComponent(identity)}:${path}:`;
}

function* deviceUpdates(prefix: string): Iterable<[string, string, DeviceUpdate]> {
  for (let index = 0; index < localStorage.length; index++) {
    const key = localStorage.key(index);
    if (!key?.startsWith(prefix)) continue;
    const raw = localStorage.getItem(key);
    if (!raw) continue;
    try {
      yield [key, raw, JSON.parse(raw) as DeviceUpdate];
    } catch {
      // Keep unreadable entries on the device.
    }
  }
}

export function keepManualCopy(path: string, identity: string, generation: number, copy: DocumentCopy) {
  try {
    localStorage.setItem(devicePrefix(path, identity) + crypto.randomUUID(),
      JSON.stringify({ generation, savedAt: Date.now(), copy }));
    return true;
  } catch {
    return false;
  }
}

export function deviceRecoveryCopies(path: string, identity: string, generation: number) {
  const copies: { label: string; savedAt: number; load: () => DocumentCopy | undefined }[] = [];
  try {
    for (const [, , backup] of deviceUpdates(devicePrefix(path, identity))) {
      if ((backup.generation ?? 1) === generation) continue;
      const savedAt = backup.savedAt && new Date(backup.savedAt).toLocaleString("ru");
      copies.push({
        label: savedAt ? `Правки на устройстве · ${savedAt}` : "Правки на устройстве",
        savedAt: backup.savedAt ?? 0,
        load: () => {
          if (backup.copy) return backup.copy;
          if (!backup.update) return;
          const doc = new Y.Doc();
          try {
            Y.applyUpdate(doc, decode(backup.update));
            const body = yXmlFragmentToProsemirrorJSON(doc.getXmlFragment("default"));
            if (body.content.length) return { title: doc.getMap<string>("phara").get("title") ?? "", body };
          } finally {
            doc.destroy();
          }
        },
      });
    }
  } catch {
    // Devices with storage disabled have no accessible recovery copies.
  }
  return copies.sort((first, second) => second.savedAt - first.savedAt);
}

async function fetchCheckpoint(path: string, update?: Uint8Array, boundAccount?:number): Promise<Checkpoint> {
  const response = await fetch(path, {
    method: update ? "POST" : "GET",
    body: update ? new Uint8Array(update) : undefined,
    headers: nativeSessionHeaders(update ? { "Content-Type": "application/octet-stream" } : undefined,boundAccount),
    cache: "no-store", redirect: "error",
    signal: AbortSignal.timeout(3500),
  });
  if (!response.ok) throw new SyncError(response.status);
  return response.json() as Promise<Checkpoint>;
}

function decode(encoded: string) {
  return Uint8Array.from(atob(encoded), byte => byte.charCodeAt(0));
}

function encode(bytes: Uint8Array) {
  let binary = "";
  for (let offset = 0; offset < bytes.length; offset += 16384) {
    binary += String.fromCharCode(...bytes.subarray(offset, offset + 16384));
  }
  return btoa(binary);
}
