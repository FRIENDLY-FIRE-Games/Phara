import { lstat, mkdir, readFile, readdir, realpath, writeFile } from "node:fs/promises";
import { createHash } from "node:crypto";
import { dirname, join, relative, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";

// The exact public client routes served by cmd/phara/http.go, minus the
// browser-only service worker. Never include a directory or arbitrary dist file.
export const assets = Object.freeze([
  ["/", "index.html", "text/html"],
  ["/app.js", "app.js", "text/javascript"],
  ["/app.css", "app.css", "text/css"],
  ["/phara-icon.svg", "phara-icon.svg", "image/svg+xml"],
  ["/emoji-catalog.json", "emoji-catalog.json", "application/json"],
  ...Array.from({ length: 11 }, (_, i) => ["/emoji-font/" + i, "emoji-font-" + i + ".woff2", "font/woff2"]),
  ["/messenger/", "messenger/index.html", "text/html"],
  ["/messenger/app.js", "messenger/app.js", "text/javascript"],
  ["/messenger/voice-shell.js", "messenger/voice-shell.js", "text/javascript"],
  ...["messenger.css", "message-actions.css", "voice-panel.css", "voice-social.css"].map(file => ["/messenger/" + file, "messenger/" + file, "text/css"]),
]);
const web = fileURLToPath(new URL(".", import.meta.url));
const sha256 = bytes => createHash("sha256").update(bytes).digest("hex");
const below = (root, path) => {const rel = relative(root,path); return rel && !rel.startsWith(".."+sep) && rel !== ".." && !rel.includes(":");};
// Node's Windows realpath can return different path casing from the caller.
// Compare with platform path semantics, but independently reject links in every
// ancestor, including a junction whose destination differs only in casing.
const samePath = (a,b) => relative(resolve(a),resolve(b)) === "";
async function directory(path) {
  for (let current=resolve(path); ; current=dirname(current)) {
    const stat=await lstat(current);
    if (!stat.isDirectory() || stat.isSymbolicLink() || !samePath(await realpath(current),current)) throw Error("unsafe asset directory");
    if(dirname(current)===current)break;
  }
}
async function createDirectory(path) {
  // Refuse existing aliased ancestors before any mkdir can write through them.
  let parent=resolve(path);
  for (;;) {
    try { await lstat(parent); break; }
    catch(error) { if(error.code!=="ENOENT"||dirname(parent)===parent)throw error;parent=dirname(parent); }
  }
  await directory(parent);
  await mkdir(path,{recursive:true});await directory(path);
}
async function inventory(root, dir = root) {
  const result = [];
  for (const name of await readdir(dir)) {
    const path = join(dir,name), st = await lstat(path);
    if (!below(root,path) || st.isSymbolicLink()) throw Error("unsafe staged asset");
    if (st.isDirectory()) { if(relative(root,path)!=="messenger")throw Error("unexpected staged directory"); await directory(path); result.push(...await inventory(root,path)); }
    else if (st.isFile() && st.nlink===1) result.push(relative(root,path).split(sep).join("/"));
    else throw Error("unsafe staged asset");
  }
  return result;
}
export async function stageNativeUI(source, destination) {
  source = resolve(source); destination = resolve(destination);
  await directory(source);
  const expected = new Set(["manifest.json", ...assets.map(row => row[1])]);
  await createDirectory(destination);
  // No deletion or broad recursive copy: fail on unknown existing entries.
  for (const file of await inventory(destination)) if (!expected.has(file)) throw Error("unexpected staged asset");
  const rows = [];
  for (const [route,file,mime] of assets) {
    const from = join(source,file), to = join(destination,file), stat = await lstat(from);
    await directory(dirname(from));
    if (!below(source,from) || !below(destination,to) || stat.isSymbolicLink() || !stat.isFile() ||
      stat.size < 1 || stat.size > 32*1024*1024 || !samePath(await realpath(from),from)) throw Error("invalid bundled asset");
    const bytes = await readFile(from);
    if (bytes.length !== stat.size) throw Error("changed bundled asset");
    await createDirectory(dirname(to));
    await writeFile(to,bytes);
    rows.push({route,file,mime,size:bytes.length,sha256:sha256(bytes)});
  }
  await writeFile(join(destination,"manifest.json"), JSON.stringify({schema:1,assets:rows}));
  const files = await inventory(destination);
  if (files.length !== expected.size || files.some(file=>!expected.has(file))) throw Error("incomplete staged bundle");
}
if (process.argv[1] && samePath(process.argv[1],fileURLToPath(import.meta.url))) {
  const target = process.argv[2];
  const destination = target === "desktop" ? resolve(web,"../clients/desktop/build/native-ui") :
    target === "android" ? resolve(web,"../clients/android/app/build/generated/pharaNativeAssets/native-ui") : null;
  if (!destination || process.argv.length !== 3) throw Error("stage-native-ui.mjs desktop|android");
  await stageNativeUI(join(web,"dist"), destination);
}
