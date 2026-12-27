import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, mkdir, writeFile, readFile, realpath, rm, symlink, lstat } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join, dirname, basename, resolve } from "node:path";
import { assets, stageNativeUI } from "./stage-native-ui.mjs";
import { createHash } from "node:crypto";

test("staging copies only exact routes; worker, extras and arbitrary files are never packaged", async(t)=>{
  const temp=await realpath(tmpdir()),base=await mkdtemp(join(temp,"phara-native-ui-"));
  const owned=await realpath(base);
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
  for(const entry of manifest.assets){const bytes=await readFile(join(dest,entry.file));assert.equal(bytes.length,entry.size);assert.equal(createHash("sha256").update(bytes).digest("hex"),entry.sha256);}
  await writeFile(join(dest,"unexpected.txt"),"unexpected");
  await assert.rejects(stageNativeUI(source,dest),/unexpected staged asset/);
});

test("platform path casing works, but source and destination ancestor links are rejected before writes", async t=>{
  const temp=await realpath(tmpdir()),base=await mkdtemp(join(temp,"phara-native-ui-")),owned=await realpath(base);
  t.after(async()=>{if(dirname(owned)===temp&&basename(owned).startsWith("phara-native-ui-")&&await realpath(base)===owned)await rm(owned,{recursive:true});});
  const source=join(base,"SourceDist"),outside=join(base,"outside"),alias=join(base,"alias");
  await mkdir(source);await mkdir(outside);
  for(const [,file] of assets){await mkdir(dirname(join(source,file)),{recursive:true});await writeFile(join(source,file),file);}
  let input=source;
  if(process.platform==="win32"){
    const mixed=join(base,"sOURCEDIST");
    // Windows may enable per-directory case sensitivity. Only use the spelling
    // alias if this actual filesystem confirms it resolves to the same entry.
    if(await lstat(mixed).then(()=>true,error=>{if(error.code==="ENOENT")return false;throw error;}))input=mixed;
  }
  await stageNativeUI(input,join(base,"staged"));
  await symlink(outside,alias,process.platform==="win32"?"junction":"dir");
  await assert.rejects(stageNativeUI(source,join(alias,"must-not-exist")),/unsafe asset directory/);
  await assert.rejects(lstat(join(outside,"must-not-exist")),{code:"ENOENT"});
  await mkdir(join(outside,"dist"));
  await assert.rejects(stageNativeUI(join(alias,"dist"),join(base,"blocked")),/unsafe asset directory/);
});
