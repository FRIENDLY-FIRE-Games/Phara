import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, mkdir, writeFile, readFile, realpath, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join, dirname, basename, resolve } from "node:path";
import { assets, stageNativeUI } from "./stage-native-ui.mjs";
import desktop from "../clients/desktop/native-ui.cjs";

test("staging copies only exact routes; worker, extras and arbitrary files are never packaged", async(t)=>{
  const base=await mkdtemp(join(tmpdir(),"phara-native-ui-"));
  const owned=await realpath(base), temp=await realpath(tmpdir());
  t.after(async()=>{if(dirname(owned)===temp&&basename(owned).startsWith("phara-native-ui-")&&resolve(await realpath(base))===resolve(owned))await rm(owned,{recursive:true});});
  const source=join(base,"dist"),dest=join(base,"native-ui");
  await mkdir(source);
  for(const [,file] of assets) {await mkdir(dirname(join(source,file)),{recursive:true}); await writeFile(join(source,file),"fixture-"+file);}
  await writeFile(join(source,"workspace-shell-worker.js"),"not for native");
  await writeFile(join(source,"untracked-secret.txt"),"synthetic extra");
  await stageNativeUI(source,dest);
  const manifest=JSON.parse(await readFile(join(dest,"manifest.json"),"utf8"));
  assert.equal(manifest.assets.length,assets.length);
  assert.equal(manifest.assets.some(asset=>asset.file.includes("worker")||asset.file.includes("secret")),false);
  await assert.rejects(readFile(join(dest,"untracked-secret.txt")));
  assert.equal((await desktop.readBundle(dest)).size,assets.length);
  await writeFile(join(dest,"app.js"),"tampered asset");
  await assert.rejects(desktop.readBundle(dest),/native-ui-integrity/);
  await writeFile(join(dest,"unexpected.txt"),"unexpected");
  await assert.rejects(stageNativeUI(source,dest),/unexpected staged asset/);
});
