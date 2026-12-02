import { Editor } from '@tiptap/core';
import Collaboration from '@tiptap/extension-collaboration';
import * as Y from 'yjs';
import { example, exportMarkdown, extensions, parseMarkdown } from './document.mjs';

const source = new URLSearchParams(location.search).get('author');
const author = source === 'boris' ? 'boris' : 'anna';
const status = document.querySelector('#status');
const markdown = document.querySelector('#markdown');
const formatStatus = document.querySelector('#format-status');
const doc = new Y.Doc();
const localKey = `phara-editor-prototype:${author}`;
const remote = Symbol('remote');
let backup;
try { backup = localStorage.getItem(localKey); } catch { /* Browser storage can be disabled. */ }
let localVersion = 0;
let dirty = Boolean(backup);
let backupStored = Boolean(backup);
let offline = false;
let busy = false;
let writable = true;

if (backup) Y.applyUpdate(doc, decode(backup), remote);
const editor = new Editor({
  element: document.querySelector('#editor'),
  extensions: [...extensions, Collaboration.configure({ document: doc, field: 'default' })],
  editorProps: { attributes: { 'aria-label': 'Текст документа прототипа' } },
});

doc.on('update', (_, origin) => {
  if (origin === remote) return;
  localVersion++;
  dirty = true;
  try {
    localStorage.setItem(localKey, encode(Y.encodeStateAsUpdate(doc)));
    backupStored = true;
  } catch {
    backupStored = false;
  }
});

document.querySelector('#author').textContent = author === 'anna' ? 'Анна' : 'Борис';
const other = author === 'anna' ? 'boris' : 'anna';
document.querySelector('#other').href = `?author=${other}`;
document.querySelector('#offline').addEventListener('click', (event) => {
  offline = !offline;
  event.currentTarget.textContent = offline ? 'Подключиться' : 'Работать офлайн';
  void sync();
});
document.querySelector('#permission').addEventListener('click', async () => {
  try {
    const response = await fetch(`/api/editor/permission?author=${author}&allow=${!writable}`, {
      method: 'POST', headers: { 'X-Phara-Author': 'demo-controller' },
    });
    if (!response.ok) throw new Error();
    void sync();
  } catch {
    status.textContent = 'Не удалось изменить тестовое право записи.';
  }
});
document.querySelector('#example').addEventListener('click', () => {
  markdown.value = example;
  formatStatus.textContent = 'Пример загружен в поле Markdown.';
});
document.querySelector('#import').addEventListener('click', () => {
  if (!writable) {
    formatStatus.textContent = 'Право редактирования отозвано.';
    return;
  }
  convert(() => {
    editor.commands.setContent(parseMarkdown(markdown.value).toJSON());
    return 'Markdown применён к редактору.';
  });
});
document.querySelector('#export').addEventListener('click', () => {
  convert(() => {
    markdown.value = exportMarkdown(editor.state.doc);
    return 'Структура проверена обратным преобразованием.';
  });
});

function convert(operation) {
  try {
    formatStatus.textContent = operation();
  } catch (error) {
    formatStatus.textContent = error.message;
  }
}

function decode(base64) { return Uint8Array.from(atob(base64), (byte) => byte.charCodeAt(0)); }

function encode(bytes) {
  let binary = '';
  for (let offset = 0; offset < bytes.length; offset += 16384) {
    binary += String.fromCharCode(...bytes.subarray(offset, offset + 16384));
  }
  return btoa(binary);
}

function pendingStatus() {
  return backupStored ? 'Правки сохранены в браузере.' : 'Правки пока только в этой вкладке.';
}

async function sync() {
  if (busy) return;
  if (offline) {
    status.textContent = dirty ? `Офлайн. ${pendingStatus()}` : 'Офлайн';
    return;
  }
  busy = true;
  try {
    const headers = { 'X-Phara-Author': author };
    const response = await fetch('/api/editor', { headers, signal: AbortSignal.timeout(2500) });
    if (!response.ok) throw new Error();
    const state = await response.json();
    Y.applyUpdate(doc, decode(state.update), remote);
    writable = state.writable;
    if (editor.isEditable !== writable) editor.setEditable(writable, false);
    document.querySelector('#permission').textContent = writable ? 'Отозвать тестовое право записи' : 'Вернуть тестовое право записи';
    if (!writable) {
      status.textContent = dirty ? `Право отозвано. ${pendingStatus()}` : 'Право редактирования отозвано.';
      return;
    }
    if (dirty && !offline) {
      const sentVersion = localVersion;
      const save = await fetch('/api/editor', {
        method: 'POST', headers: { ...headers, 'Content-Type': 'application/octet-stream' },
        body: Y.encodeStateAsUpdate(doc), signal: AbortSignal.timeout(2500),
      });
      if (!save.ok) throw new Error();
      const saved = await save.json();
      Y.applyUpdate(doc, decode(saved.update), remote);
      if (sentVersion === localVersion) {
        dirty = false;
        try { localStorage.removeItem(localKey); } catch { /* A retained update can be replayed. */ }
      }
      status.textContent = `Сохранена версия ${saved.revision}`;
    } else {
      status.textContent = offline ? 'Офлайн' : `Версия ${state.revision}`;
    }
  } catch {
    status.textContent = dirty ? `Связь потеряна. ${pendingStatus()}` : 'Связь с сервером потеряна.';
  } finally {
    busy = false;
  }
}

void sync();
setInterval(sync, 450);
