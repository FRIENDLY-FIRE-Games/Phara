"use strict";
// A workflow is successful only when every required selected job really ran,
// and every unselected job really skipped. No authority to publish or mirror.
const names=["RELEASE_PREPARE","RELEASE_WINDOWS","RELEASE_ANDROID_BUILD","RELEASE_OBSERVE","RELEASE_ANDROID_SIGN","RELEASE_PUBLISH","RELEASE_MIRROR","RELEASE_RECOVERY"];
function exactResult(e){
  if(e.GITHUB_REPOSITORY!=="FRIENDLY-FIRE-Games/Phara"||e.GITHUB_REF!=="refs/heads/main"||e.GITHUB_EVENT_NAME!=="workflow_dispatch")return false;
  if(!["windows","android"].includes(e.REQUESTED_PLATFORM)||!/^[1-9][0-9]{0,9}$/.test(e.REQUESTED_BUILD??"")||Number(e.REQUESTED_BUILD)<=15601||Number(e.REQUESTED_BUILD)>2100000000||!["true","false"].includes(e.REQUESTED_RECOVERY))return false;
  const recovery=e.REQUESTED_RECOVERY==="true",windows=e.REQUESTED_PLATFORM==="windows";
  if(recovery&&(!windows||e.REQUESTED_BUILD!=="15603"))return false;
  const selected=recovery?new Set(["RELEASE_RECOVERY"]):new Set(["RELEASE_PREPARE",windows?"RELEASE_WINDOWS":"RELEASE_ANDROID_BUILD","RELEASE_OBSERVE",...(!windows?["RELEASE_ANDROID_SIGN"]:[]),"RELEASE_PUBLISH","RELEASE_MIRROR"]);
  return names.every(name=>e[name]===(selected.has(name)?"success":"skipped"));
}
module.exports={exactResult,names};
if(require.main===module){if(!exactResult(process.env)){console.error("Selected native release did not complete all required jobs; inspect exact job results.");process.exitCode=1;}else console.log("Exact selected native release or recovery completed; every required job succeeded and all unselected jobs skipped.");}
