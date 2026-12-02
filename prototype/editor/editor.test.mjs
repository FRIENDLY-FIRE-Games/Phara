import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdtemp, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createInterface } from 'node:readline';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { prosemirrorJSONToYDoc, prosemirrorToYXmlFragment, yDocToProsemirrorJSON } from '@tiptap/y-tiptap';
import * as Y from 'yjs';
import { example, exportMarkdown, parseMarkdown, schema } from './document.mjs';

const root = fileURLToPath(new URL('../../', import.meta.url));
const fragment = 'default';

function readDocument(doc) {
  return schema.nodeFromJSON(yDocToProsemirrorJSON(doc, fragment));
}

test('Markdown round-trip keeps the document tree and rejects lossy table export', () => {
  const original = parseMarkdown(example);
  const text = exportMarkdown(original);
  assert.match(text, /\/documents\/doc-release-plan/);
  assert.match(text, /\/attachments\/att-release-check\.png/);
  assert.match(text, /- \[x\]/);
  assert.match(text, /- \[ \]/);
  assert.match(text, /```sh/);
  assert.ok(original.eq(parseMarkdown(text)));

  const modified = structuredClone(original.toJSON());
  const table = modified.content.find((node) => node.type === 'table');
  table.content[1].content[0].attrs.colspan = 2;
  assert.throws(() => exportMarkdown(schema.nodeFromJSON(modified)), /теряется/);
});

test('Go exchanges Yjs state, keeps offline edits once, checks permission and restores its checkpoint', async (t) => {
  const temporary = await mkdtemp(join(tmpdir(), 'phara-editor-test-'));
  const binary = join(temporary, process.platform === 'win32' ? 'editor.exe' : 'editor');
  const checkpoint = join(temporary, 'checkpoint.json');
  let processHandle;
  let url;
  async function stop() {
    if (!processHandle) return;
    const current = processHandle;
    processHandle = undefined;
    if (current.exitCode === null && current.signalCode === null) {
      const exited = once(current, 'exit');
      current.kill();
      await exited;
    }
  }
  t.after(async () => {
    await stop();
    await rm(temporary, { recursive: true, force: true });
  });
  execFileSync('go', ['build', '-o', binary, './cmd/phara-editor-prototype'], { cwd: root });
  async function start() {
    processHandle = spawn(binary, ['-port', '0', '-data', checkpoint], { cwd: root, stdio: ['ignore', 'pipe', 'inherit'] });
    const lines = createInterface({ input: processHandle.stdout });
    const iterator = lines[Symbol.asyncIterator]();
    const result = await iterator.next();
    lines.close();
    assert.match(result.value ?? '', /^http:\/\/127\.0\.0\.1:\d+$/);
    url = result.value;
  }
  async function request(author, method = 'GET', doc, etag) {
    const headers = { 'X-Phara-Author': author };
    if (doc) headers['Content-Type'] = 'application/octet-stream';
    if (etag) headers['If-Match'] = etag;
    return fetch(`${url}/api/editor`, { method, headers, body: doc && Y.encodeStateAsUpdate(doc) });
  }
  async function receive(response, doc) {
    assert.equal(response.status, 200, await response.clone().text());
    const state = await response.json();
    Y.applyUpdate(doc, Buffer.from(state.update, 'base64'));
    return state;
  }

  await start();
  const initial = parseMarkdown(example);
  const anna = prosemirrorJSONToYDoc(schema, initial.toJSON(), fragment);
  const boris = new Y.Doc();
  await receive(await request('anna', 'POST', anna), anna);
  await receive(await request('boris'), boris);
  assert.ok(initial.eq(readDocument(boris)));

  anna.getXmlFragment(fragment).get(0).get(0).insert(0, 'Анна · ');
  boris.getXmlFragment(fragment).get(0).get(0).insert(0, 'Борис · ');
  await receive(await request('anna', 'POST', anna), anna);
  const merged = await receive(await request('boris', 'POST', boris), boris);
  const repeated = await receive(await request('boris', 'POST', boris), boris);
  assert.equal(repeated.revision, merged.revision);
  await receive(await request('anna'), anna);
  assert.ok(readDocument(anna).eq(readDocument(boris)));
  assert.match(readDocument(anna).textContent, /Анна ·/);
  assert.match(readDocument(anna).textContent, /Борис ·/);

  const cli = new Y.Doc();
  const beforePatch = await request('cli');
  const etag = beforePatch.headers.get('etag');
  await receive(beforePatch, cli);
  const projected = await fetch(`${url}/api/editor/document`);
  assert.equal(projected.status, 200, await projected.clone().text());
  assert.equal(projected.headers.get('etag'), etag);
  const serverDocument = schema.nodeFromJSON(await projected.json());
  assert.ok(serverDocument.eq(readDocument(cli)));
  const changed = parseMarkdown(exportMarkdown(serverDocument).replace('30 с', '45 с'));
  prosemirrorToYXmlFragment(changed, cli.getXmlFragment(fragment));
  const applied = await receive(await request('cli', 'PUT', cli, etag), cli);
  assert.equal((await request('cli', 'PUT', cli, etag)).status, 412);
  await receive(await request('anna'), anna);
  assert.ok(changed.eq(readDocument(anna)));

  const revoked = await fetch(`${url}/api/editor/permission?author=boris&allow=false`, {
    method: 'POST', headers: { 'X-Phara-Author': 'demo-controller' },
  });
  assert.equal(revoked.status, 204);
  boris.getXmlFragment(fragment).get(0).get(0).insert(0, 'Локальная правка · ');
  assert.equal((await request('boris', 'POST', boris)).status, 403);
  assert.match(readDocument(boris).textContent, /Локальная правка/);

  await stop();
  await start();
  const restored = new Y.Doc();
  const persisted = await receive(await request('anna'), restored);
  assert.equal(persisted.revision, applied.revision);
  assert.ok(changed.eq(readDocument(restored)));
});
