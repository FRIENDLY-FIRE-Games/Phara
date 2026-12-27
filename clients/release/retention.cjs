"use strict";

const TAG = /^v1\.0\.([1-9][0-9]{0,9})$/;
const EXPECTED_ASSETS = ["Phara-Setup.exe", "Phara.apk", "latest.json", "SHA256SUMS"].sort();

// Only ordinary releases produced by the versioned Phara publisher, not
// drafts, prereleases, manually uploaded releases or immutable releases.
function buildOf(release) {
  const match=TAG.exec(release.tag_name ?? "");
  if (!match || release.draft !== false || release.prerelease !== false) return null;
  const build=Number(match[1]);
  if (build>2100000000) return null;
  return build;
}
function isGenerated(release) {
  if (release.immutable || release.isPinned || release.pinned) return false;
  if (release.name !== "Phara "+release.tag_name.slice(1)) return false;
  if (!/^Windows and Android packages for the successfully deployed web commit (?:[a-f0-9]{40}|[a-f0-9]{64})\.(?:\nNative release inputs: mode=[01]; rsa-sha256=[a-f0-9]{64}; android-cert-sha256=[a-f0-9]{64}\.)?\s*$/.test(release.body ?? "")) return false;
  const assets=(release.assets ?? []).map(asset=>asset.name).sort();
  return assets.length===EXPECTED_ASSETS.length && assets.every((asset,i)=>asset===EXPECTED_ASSETS[i]);
}
function selectPrunable(releases,latest,currentTag) {
  if (!Array.isArray(releases) || !latest || latest.tag_name!==currentTag) return [];
  const current=releases.find(r=>r.id===latest.id && r.tag_name===currentTag);
  if (!current || buildOf(current)===null || !isGenerated(current)) return [];
  const stable=releases.filter(r=>buildOf(r)!==null).sort((a,b)=>buildOf(b)-buildOf(a));
  // If a concurrent/newer release appeared (or latest was manually pinned),
  // do nothing: this job no longer owns the publication frontier.
  if (stable[0]?.id!==current.id) return [];
  const retained=new Set(stable.slice(0,5).map(r=>r.id));
  retained.add(latest.id);
  return stable.filter(r=>!retained.has(r.id) && isGenerated(r) &&
    Number.isSafeInteger(r.id) && r.id>0).map(r=>({id:r.id,tag:r.tag_name}));
}
module.exports={selectPrunable};
if(require.main===module) {
  const fs=require("node:fs");
  const pages=JSON.parse(fs.readFileSync(process.argv[2],"utf8"));
  const latest=JSON.parse(fs.readFileSync(process.argv[3],"utf8"));
  process.stdout.write(JSON.stringify(selectPrunable(pages.flat(),latest,process.argv[4])));
}
