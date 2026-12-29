const {test}=require("node:test");
const assert=require("node:assert/strict");
const fs=require("node:fs/promises"),path=require("node:path"),os=require("node:os");
const asar=require("@electron/asar");
const {verifyNativeUIArchive}=require("./verify-native-ui-package.cjs");

test("electron-builder exact file rules admit all bundled resources and no arbitrary build file",async()=>{
  const {assets:routes}=await import("../../web/stage-native-ui.mjs");
  const config=require("./package.json").build;
  const expected=["build/native-ui-mode.json","build/native-ui/manifest.json",...routes.map(row=>"build/native-ui/"+row[1])].sort();
  assert.deepEqual(config.files.filter(entry=>entry.startsWith("build/")).sort(),expected);
  const {getMainFileMatchers}=require("app-builder-lib/out/fileMatcher");
  const output=path.join(__dirname,"dist");
  const matcher=getMainFileMatchers(__dirname,path.join(output,"fake"),value=>value,{}, {info:{projectDir:__dirname,buildResourcesDir:config.directories.buildResources,config,debugLogger:{isEnabled:false}}},output,false)[0];
  const filter=matcher.createFilter(),check=(name,directory=false)=>filter(path.join(__dirname,...name.split("/")),{isDirectory:()=>directory});
  for(const entry of expected)assert.equal(check(entry),true,entry);
  for(const entry of ["build","build/native-ui","build/native-ui/messenger"])assert.equal(check(entry,true),true,entry);
  for(const entry of ["build/release-key.spki","build/native-ui/unexpected.txt","build/native-ui/messenger/unexpected.js","build/private.p12","client-cache-cold-host-fixture.cjs","client-cache-cold-packaged-main.cjs","client-cache-cold-packaged-preload.cjs","client-cache-cold-packaged.html","client-cache-cold-packaged-contract.cjs","client-cache-cold-packaged-run.cjs"])assert.equal(check(entry),false,entry);
});

test("real synthetic ASAR verifies nested Windows paths, exact asset hashes and legacy mode",async t=>{
  const root=await fs.realpath(os.tmpdir()),base=await fs.mkdtemp(path.join(root,"phara-asar-verify-")),owned=await fs.realpath(base);
  t.after(async()=>{if(path.dirname(owned)===root&&path.basename(owned).startsWith("phara-asar-verify-")&&await fs.realpath(base)===owned)await fs.rm(owned,{recursive:true});});
  const {assets:routes,stageNativeUI}=await import("../../web/stage-native-ui.mjs");
  const source=path.join(base,"dist"),app=path.join(base,"app"),build=path.join(app,"build"),bundle=path.join(build,"native-ui");
  await fs.mkdir(source);
  for(const [,file] of routes){await fs.mkdir(path.dirname(path.join(source,file)),{recursive:true});await fs.writeFile(path.join(source,file),"fixture "+file);}
  await stageNativeUI(source,bundle);await fs.writeFile(path.join(build,"native-ui-mode.json"),JSON.stringify({bundled:true}));
  const good=path.join(base,"good.asar");await asar.createPackage(app,good);
  assert.equal(asar.extractFile(good,path.join("build","native-ui","manifest.json")).length>0,true);
  await verifyNativeUIArchive(good,true);await assert.rejects(verifyNativeUIArchive(good,false),/mode mismatch/);
  await fs.writeFile(path.join(bundle,"messenger","app.js"),"tampered");
  const bad=path.join(base,"bad.asar");await asar.createPackage(app,bad);await assert.rejects(verifyNativeUIArchive(bad,true),/packaged UI asset mismatch/);
  await stageNativeUI(source,bundle);await fs.writeFile(path.join(bundle,"not-allowed.txt"),"synthetic extra");
  const extra=path.join(base,"extra.asar");await asar.createPackage(app,extra);await assert.rejects(verifyNativeUIArchive(extra,true),/unexpected or missing/);
  const legacyApp=path.join(base,"legacy"),legacyBuild=path.join(legacyApp,"build"),legacy=path.join(base,"legacy.asar");
  await fs.mkdir(legacyBuild,{recursive:true});await fs.writeFile(path.join(legacyBuild,"native-ui-mode.json"),JSON.stringify({bundled:false}));
  await asar.createPackage(legacyApp,legacy);await verifyNativeUIArchive(legacy,false);
  await fs.writeFile(path.join(legacyApp,"client-cache-cold-packaged-main.cjs"),"test-only fixture");
  const forbidden=path.join(base,"forbidden.asar");await asar.createPackage(legacyApp,forbidden);
  await assert.rejects(verifyNativeUIArchive(forbidden,false),/test-only cold cache fixture forbidden/);
});
