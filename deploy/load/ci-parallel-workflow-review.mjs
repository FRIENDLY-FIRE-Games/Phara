// Reproducible review refactor from the exact previous CI workflow. Source
// changes require a new explicit review, never silent test inventory drift.
import {createHash} from "node:crypto";
import {execFileSync} from "node:child_process";
import {pathToFileURL,fileURLToPath} from "node:url";
export const BASE_COMMIT="0198dcf5e3de006b0dd4fa4a4fd0231f0ee423008d4e2914dad2fde641c4a3b1";
export const BASE_SHA="13e2b923e916226a1c454d0a46f1c07f33a93279a07e3780ac5aef542249b714";
const root=fileURLToPath(new URL("../../",import.meta.url));
const sha=s=>createHash("sha256").update(s).digest("hex");
export function baseline(){return execFileSync("git",["show",`${BASE_COMMIT}:.github/workflows/ci.yml`],{cwd:root,encoding:"utf8",windowsHide:true,maxBuffer:2*1024*1024});}
function one(s,n){const i=s.indexOf(n);if(i<0||s.indexOf(n,i+n.length)!==-1)throw Error(`Missing or ambiguous reviewed anchor ${n}`);return i;}
function block(s,a,b){const x=one(s,a),y=one(s,b);if(x>=y)throw Error("Invalid reviewed anchors");return s.slice(x,y);}
const oldChecks="  checks:\n",recovery="      - name: Encrypted recovery, migration and browser workspace smoke\n",account="      - name: Account registration and recovery on fresh fixture\n",containerd="  containerd-image-identity:\n";
const before="      - name: Test isolated runner admission and coordinator (synthetic only)\n";
const build="      - name: Build release (includes TypeScript checks)\n",go="      - name: Go tests and vet\n",compose="      - name: Isolated platform and messenger Compose contracts\n";
const browserStart='          PHARA_LOAD_URL=http://127.0.0.1:8081 PHARA_LOAD_FIXTURE="$fixture_dir/fixture.json" \\\n            node deploy/load/run.mjs --smoke\n';
const boundary='          PHARA_LOAD_URL=http://127.0.0.1:8081 PHARA_LOAD_FIXTURE="$fixture_dir/fixture.json" \\\n            node deploy/load/task-workflow.mjs\n';
export function partition(raw){
 if(typeof raw!=="string"||sha(raw)!==BASE_SHA)throw Error("Previous workflow differs from reviewed exact baseline");
 const header=raw.slice(0,one(raw,oldChecks)),oldCore=block(raw,oldChecks,recovery),oldRecovery=block(raw,recovery,account),oldAccount=block(raw,account,containerd),oldContainerd=raw.slice(one(raw,containerd));
 const services=block(oldCore,"    services:\n","    steps:\n"),checkout=block(oldCore,"    steps:\n",before),buildStep=block(oldCore,build,go),goStep=block(oldCore,go,compose);
 const markers=block(goStep,'          docker run --rm --network host -e PGPASSWORD=fixture postgres:17.12 createdb -h 127.0.0.1 -U phara phara_platform_fixture\n','          source deploy/load/self-hosted-go-cache.sh\n');
 const a=one(oldRecovery,browserStart),b=one(oldRecovery,boundary),prefix=oldRecovery.slice(0,a),foundation=oldRecovery.slice(a,b),tasks=oldRecovery.slice(b);
 const deps=prefix.slice(one(prefix,"          phara_npm_ci deploy/load\n"));
 const inventory=text=>Array.from(text.matchAll(/\b(node|python3 -B) deploy\/load\/([a-z0-9-]+\.(?:mjs|py))\b/g),m=>`${m[1]} ${m[2]}`);
 const first=inventory(foundation),second=inventory(tasks);
 if(prefix+foundation+tasks!==oldRecovery||first.length!==24||second.length!==19||new Set([...first,...second]).size!==43)throw Error("Lossy/ambiguous browser partition");
 return {header,oldCore,oldRecovery,oldAccount,oldContainerd,services,checkout,buildStep,markers,prefix,foundation,tasks,deps,inventory:{foundation:first,tasks:second}};
}
const guard=`      - name: Require exact current pull-request checkout and disposable hosted fixture\n        shell: bash\n        run: |\n          set -euo pipefail\n          [[ "\${RUNNER_ENVIRONMENT:-}" == github-hosted && "$GITHUB_EVENT_NAME" == pull_request && "$(uname -s)" == Linux ]]\n          [[ -z "\${DOCKER_HOST:-}" || "$DOCKER_HOST" == unix:///var/run/docker.sock ]]\n          [[ -z "\${DOCKER_CONTEXT:-}" || "$DOCKER_CONTEXT" == default ]]\n          [[ "$(docker context inspect default --format '{{.Endpoints.docker.Host}}')" == unix:///var/run/docker.sock ]]\n          [[ "$(git rev-parse HEAD)" == "$GITHUB_SHA" ]]\n`;
const provenance=`      - name: Verify locally built exact candidate image\n        shell: bash\n        run: |\n          set -euo pipefail\n          [[ "$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' phara:ci)" == "$GITHUB_SHA" ]]\n          image_id=$(docker image inspect --format '{{.Id}}' phara:ci)\n          [[ "$image_id" =~ ^sha256:[0-9a-f]{64}$ ]]\n          printf 'PHARA_CI_IMAGE_ID=%s\\n' "$image_id" >> "$GITHUB_ENV"\n`;
const verifyImage=`          [[ "$(docker image inspect --format '{{.Id}}' phara:ci)" == "$PHARA_CI_IMAGE_ID" ]]\n`;
const staticReview=`      - name: Verify exact original test inventory and aggregate gate\n        run: node --test deploy/load/ci-parallel-workflow-review.test.mjs\n\n`;
function isolatedJob(plan,id){return `  ${id}:\n    if: github.event_name == 'pull_request'\n    runs-on: ubuntu-24.04\n    timeout-minutes: 30\n`+plan.services+plan.checkout+guard+plan.buildStep+provenance+`      - name: Create exact isolated fixture marker and role\n        shell: bash\n        run: |\n          set -euo pipefail\n`+plan.markers+"\n";}
const aggregate=`  checks:\n    if: \${{ always() }}\n    needs: [core, browser-foundation, browser-tasks, accounts, containerd-image-identity]\n    runs-on: ubuntu-24.04\n    timeout-minutes: 3\n    steps:\n      - name: Require every original gate and both browser shards\n        shell: bash\n        env:\n          CORE: \${{ needs.core.result }}\n          FOUNDATION: \${{ needs.browser-foundation.result }}\n          TASKS: \${{ needs.browser-tasks.result }}\n          ACCOUNTS: \${{ needs.accounts.result }}\n          CONTAINERD: \${{ needs.containerd-image-identity.result }}\n        run: |\n          set -euo pipefail\n          test "$CORE" = success\n          test "$FOUNDATION" = success\n          test "$TASKS" = success\n          test "$ACCOUNTS" = success\n          test "$CONTAINERD" = success\n\n`;
// Only the explicitly reviewed current synthetic migration pin changes. Historical source and all original tests remain exact.
export function currentRecoveryPrefix(prefix){
 const old="-e PHARA_WORKSPACE_M072_APPROVAL=31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02";one(prefix,old);return prefix.replace(old,"-e PHARA_WORKSPACE_M072_APPROVAL=31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02 -e PHARA_WORKSPACE_M073_APPROVAL=be31089e4528cadb32e32f4ade38bbe1215e8b8ad0bd01afa23720c26d36aa78 -e PHARA_WORKSPACE_M074_APPROVAL=f99ed3ede4cff15890fb6576f29ca1abd47ea9ffb7f85c2e5620fc01e0fc3149 -e PHARA_WORKSPACE_M075_APPROVAL=608fe516facfc63c2099f8f5aea195532e58029a8a4d96f6f6dc7d73cdc138df");
}
export function generate(raw){
 const p=partition(raw);
 const core=p.oldCore.replace(oldChecks,"  core:\n").replace(before,guard+staticReview+before).replace(go,provenance+go);
 // Recovery commands and every shell/browser argument stay exactly as reviewed;
 // only the two independent jobs select different contiguous original tails.
 const shard=(id,tail)=>isolatedJob(p,id)+currentRecoveryPrefix(p.prefix).replace(recovery,`      - name: Encrypted recovery, migration and browser ${id}\n`).replace("          set -euo pipefail\n","          set -euo pipefail\n"+verifyImage)+tail.trimEnd()+"\n"+verifyImage+"\n";
 const accounts=isolatedJob(p,"accounts")+`      - name: Install original browser dependencies for fresh account fixture\n        shell: bash\n        run: |\n          set -euo pipefail\n          source deploy/load/self-hosted-go-cache.sh\n`+p.deps+"\n"+p.oldAccount.replace("          set -euo pipefail\n","          set -euo pipefail\n"+verifyImage);
 return p.header+core+shard("browser-foundation",p.foundation)+shard("browser-tasks",p.tasks)+accounts+aggregate+p.oldContainerd;
}
if(process.argv[1]&&pathToFileURL(process.argv[1]).href===import.meta.url){process.stdout.write(generate(baseline()));}
