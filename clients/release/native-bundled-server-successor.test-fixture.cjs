// Pure synthetic provenance fixtures, never a production pin or artifact.
const repo={id:1480755663,full_name:'FRIENDLY-FIRE-Games/Phara'},hex=c=>c.repeat(64),image=c=>'sha256:'+hex(c);
const server={source:hex('1'),tree:hex('2'),deployRun:1001,attempt:1,artifactId:1002,artifactSHA256:hex('3'),appArchiveSHA256:hex('4'),backupArchiveSHA256:hex('5'),appImage:image('6'),appManifestID:image('6'),appConfigID:image('7'),backupManifestID:image('8'),backupConfigID:image('9'),markerSHA256:{presence:hex('a'),voice:hex('b')},observationSHA256:hex('c'),schema:{workspace:74,messenger:13}};
const artifact=()=>({id:server.artifactId,name:'phara-deploy-1',digest:'sha256:'+server.artifactSHA256,expired:false,workflow_run:{id:server.deployRun,head_sha:server.source,head_branch:'main',repository_id:repo.id,head_repository_id:repo.id}});
const buildSteps=['Build release (no deployment credentials)','Build-only exact official artifact receipt (no deployment credentials)'];
const deploySteps=['Verify exact post-maintenance 74/13 controller sources before SSH','Verify the exact deployment artifact on a fresh runner','Deploy over SSH','Check public HTTPS'];
const fields={serverRun:server.deployRun,serverAttempt:server.attempt,serverArtifactSHA256:server.artifactSHA256,serverTree:server.tree};
module.exports={server,artifact,buildSteps,deploySteps,fields,repo};
