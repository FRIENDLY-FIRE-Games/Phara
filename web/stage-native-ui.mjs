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
async function directory(path) {
  const stat = await lstat(path);
  if (!stat.isDirectory() || stat.isSymbolicLink() || resolve(await realpath(path)) !== resolve(path)) throw Error("unsafe asset directory");
}
async function inventory(root, dir = root) {
  const result = [];
  for (const name of await readdir(dir)) {
    const path = join(dir,name), st = await lstat(path);
    if (!below(root,path) || st.isSymbolicLink()) throw Error("unsafe staged asset");
    if (st.isDirectory()) { if(relative(root,path)!=="messenger")throw Error("unexpected staged directory"); await directory(path); result.push(...await inventory(root,path)); }
    else if (st.isFile()) result.push(relative(root,path).split(sep).join("/"));
    else throw Error("unsafe staged asset");
  }
  return result;
}
export async function stageNativeUI(source, destination) {
  source = resolve(source); destination = resolve(destination);
  await directory(source);
  const expected = new Set(["manifest.json", ...assets.map(row => row[1])]);
  await mkdir(destination, { recursive:true }); await directory(destination);
  // No deletion or broad recursive copy: fail on unknown existing entries.
  for (const file of await inventory(destination)) if (!expected.has(file)) throw Error("unexpected staged asset");
  const rows = [];
  for (const [route,file,mime] of assets) {
    const from = join(source,file), to = join(destination,file), stat = await lstat(from);
    if (!below(source,from) || !below(destination,to) || stat.isSymbolicLink() || !stat.isFile() ||
      stat.size < 1 || stat.size > 32*1024*1024 || resolve(await realpath(from)) !== from) throw Error("invalid bundled asset");
    const bytes = await readFile(from);
    if (bytes.length !== stat.size) throw Error("changed bundled asset");
    await mkdir(dirname(to),{recursive:true}); await directory(dirname(to));
    await writeFile(to,bytes);
    rows.push({route,file,mime,size:bytes.length,sha256:sha256(bytes)});
  }
  await writeFile(join(destination,"manifest.json"), JSON.stringify({schema:1,assets:rows}));
  const files = await inventory(destination);
  if (files.length !== expected.size || files.some(file=>!expected.has(file))) throw Error("incomplete staged bundle");
}
if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const target = process.argv[2];
  const destination = target === "desktop" ? resolve(web,"../clients/desktop/build/native-ui") :
    target === "android" ? resolve(web,"../clients/android/app/build/generated/pharaNativeAssets/native-ui") : null;
  if (!destination || process.argv.length !== 3) throw Error("stage-native-ui.mjs desktop|android");
  await stageNativeUI(join(web,"dist"), destination);
}
