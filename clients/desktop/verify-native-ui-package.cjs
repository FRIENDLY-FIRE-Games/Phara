// Validate the installed ASAR, not the staging directory. @electron/asar 3.4.1
// traverses directories using path.sep, so nested archive paths must be joined
// with the host's separator (a forward slash silently misresolves on Windows).
const path=require("node:path");
const {createHash}=require("node:crypto");
const asar=require("@electron/asar");
const modePath=path.join("build","native-ui-mode.json");
const assetPath=file=>path.join("build","native-ui",...file.split("/"));
const normalized=entry=>entry.replaceAll("\\","/").replace(/^\/+/,"");
async function verifyNativeUIArchive(archive,expectedBundled){
  if(typeof expectedBundled!=="boolean")throw Error("expected bundled mode must be boolean");
  const mode=JSON.parse(asar.extractFile(archive,modePath));
  if(typeof mode.bundled!=="boolean"||mode.bundled!==expectedBundled)throw Error("native UI mode mismatch");
  const expected=new Set(["build","build/native-ui-mode.json"]);
  if(expectedBundled){
    const {assets:routes}=await import("../../web/stage-native-ui.mjs");
    const manifest=JSON.parse(asar.extractFile(archive,assetPath("manifest.json")));
    if(manifest.schema!==1||!Array.isArray(manifest.assets)||manifest.assets.length!==routes.length||routes.length!==23)throw Error("native UI manifest mismatch");
    expected.add("build/native-ui");expected.add("build/native-ui/manifest.json");expected.add("build/native-ui/messenger");
    for(const [i,[route,file,mime]] of routes.entries()){
      const entry=manifest.assets[i];
      if(!entry||entry.route!==route||entry.file!==file||entry.mime!==mime||!Number.isSafeInteger(entry.size)||entry.size<1||entry.size>32*1024*1024||!/^([a-f0-9]{64})$/.test(entry.sha256))throw Error("native UI manifest entry mismatch");
      const bytes=asar.extractFile(archive,assetPath(file));
      if(bytes.length!==entry.size||createHash("sha256").update(bytes).digest("hex")!==entry.sha256)throw Error("packaged UI asset mismatch: "+file);
      expected.add("build/native-ui/"+file);
    }
  }
  const members=asar.listPackage(archive).map(normalized);
  if(members.some(entry=>/(?:^|\/)client-cache-cold-(?:host|packaged)[^/]*$/.test(entry)))throw Error("test-only cold cache fixture forbidden in ordinary package");
  const actual=members.filter(entry=>entry==="build"||entry.startsWith("build/"));
  if(actual.length!==expected.size||actual.some(entry=>!expected.has(entry)))throw Error("unexpected or missing packaged build resource");
}
module.exports={verifyNativeUIArchive};
if(require.main===module){
  const mode=process.env.PHARA_BUNDLED_UI??"0";
  if(process.argv.length!==3||!["0","1"].includes(mode)){console.error("usage: verify-native-ui-package.cjs app.asar (PHARA_BUNDLED_UI=0|1)");process.exitCode=1;}
  else verifyNativeUIArchive(process.argv[2],mode==="1").then(()=>console.log("Packaged native UI verified"),error=>{console.error(error.message);process.exitCode=1;});
}
