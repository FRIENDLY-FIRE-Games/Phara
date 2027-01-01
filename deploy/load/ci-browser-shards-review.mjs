// Review-only template generator. Never install under .github/workflows without review.
import {createHash} from "node:crypto";
import {readFileSync} from "node:fs";
import {pathToFileURL} from "node:url";
const baseline="13e2b923e916226a1c454d0a46f1c07f33a93279a07e3780ac5aeF542249b714".toLowerCase();
const sha=s=>createHash("sha256").update(s).digest("hex");
function unique(s,needle){const i=s.indexOf(needle);if(i<0||s.indexOf(needle,i+needle.length)!==-1)throw Error(`Missing or ambiguous reviewed anchor: ${needle}`);return i;}
function block(s,start,end){const a=unique(s,start),b=unique(s,end);if(a>=b)throw Error("Invalid reviewed anchors");return s.slice(a,b);}
const recovery="      - name: Encrypted recovery, migration and browser workspace smoke\n";
const accounts="      - name: Account registration and recovery on fresh fixture\n";
const browserStart='          PHARA_LOAD_URL=http://127.0.0.1:8081 PHARA_LOAD_FIXTURE="$fixture_dir/fixture.json" \\\n            node deploy/load/run.mjs --smoke\n';
const boundary='          PHARA_LOAD_URL=http://127.0.0.1:8081 PHARA_LOAD_FIXTURE="$fixture_dir/fixture.json" \\\n            node deploy/load/task-workflow.mjs\n';
export function inspectReviewedWorkflow(raw){
 // This is a fixed baseline review, not a dynamic parser of arbitrary edits.
 // LF is enforced in this repository; no permissive normalization in the guard.
 if(typeof raw!=="string"||sha(raw)!==baseline)throw Error("CI source changed; re-review complete inventory before regenerating");
 const checks=raw.slice(0,unique(raw,"  containerd-image-identity:\n"));
 const services=block(checks,"    services:\n","    steps:\n");
 const build=block(raw,"      - name: Build release (includes TypeScript checks)\n","      - name: Go tests and vet\n");
 const markerStart='          docker run --rm --network host -e PGPASSWORD=fixture postgres:17.12 createdb -h 127.0.0.1 -U phara phara_platform_fixture\n';
 const markerBlock=block(raw,"      - name: Go tests and vet\n","      - name: Isolated platform and messenger Compose contracts\n");
 const markerEnd='          source deploy/load/self-hosted-go-cache.sh\n';
 const markers=block(markerBlock,markerStart,markerEnd);
 const original=block(raw,recovery,accounts),start=unique(original,browserStart),split=unique(original,boundary);
 const prefix=original.slice(0,start),foundation=original.slice(start,split),tasks=original.slice(split);
 if(!foundation.trim()||!tasks.trim()||prefix+foundation+tasks!==original)throw Error("Lossy partition");
 const inventory=text=>Array.from(text.matchAll(/\b(node|python3 -B) deploy\/load\/([a-z0-9-]+\.(?:mjs|py))\b/g),m=>`${m[1]} ${m[2]}`);
 const a=inventory(foundation),b=inventory(tasks);if(!a.length||!b.length||new Set([...a,...b]).size!==a.length+b.length)throw Error("Non-disjoint browser test inventory");
 return {services,build,markers,original,prefix,foundation,tasks,inventory:{foundation:a,tasks:b},hashes:{workflow:baseline,recovery:sha(original),foundation:sha(foundation),tasks:sha(tasks)}};
}
export function template(plan){
 const head=`# INACTIVE BENCHMARK TEMPLATE. Existing checks workflow remains mandatory and unchanged.\n# Source inventory ${plan.hashes.workflow}; same recovery setup in each disposable runner.\nname: Phara CI browser shard benchmark (non-required)\non:\n  workflow_dispatch:\npermissions:\n  contents: read\njobs:\n  browser-benchmark:\n    runs-on: ubuntu-24.04\n    timeout-minutes: 30\n    strategy:\n      fail-fast: false\n      matrix:\n        shard: [foundation, tasks]\n    name: benchmark browser (\${{ matrix.shard }})\n`;
 const setup=`    steps:\n      - uses: actions/checkout@9c091bb21b7c1c1d1991bb908d89e4e9dddfe3e0\n        with:\n          persist-credentials: false\n          fetch-depth: 0\n      - name: Require exact current candidate and disposable hosted runner\n        shell: bash\n        run: |\n          set -euo pipefail\n          [[ "\${RUNNER_ENVIRONMENT:-}" == github-hosted && "$GITHUB_EVENT_NAME" == workflow_dispatch && "$(uname -s)" == Linux ]]\n          [[ -z "\${DOCKER_HOST:-}" || "$DOCKER_HOST" == unix:///var/run/docker.sock ]]\n          [[ -z "\${DOCKER_CONTEXT:-}" || "$DOCKER_CONTEXT" == default ]]\n          [[ "$(docker context inspect default --format '{{.Endpoints.docker.Host}}')" == unix:///var/run/docker.sock ]]\n          [[ "$(git rev-parse HEAD)" == "$GITHUB_SHA" ]]\n          printf '%s  %s\\n' '${plan.hashes.workflow}' .github/workflows/ci.yml | sha256sum --check --status\n`;
 const markerStep=`      - name: Create exact isolated fixture marker and role (no Go-test bypass in original CI)\n        shell: bash\n        run: |\n          set -euo pipefail\n${plan.markers}`;
 const provenance=`      - name: Verify locally built exact candidate image\n        shell: bash\n        run: |\n          set -euo pipefail\n          [[ "$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' phara:ci)" == "$GITHUB_SHA" ]]\n          image_id=$(docker image inspect --format '{{.Id}}' phara:ci)\n          [[ "$image_id" =~ ^sha256:[0-9a-f]{64}$ ]]\n          printf 'PHARA_BENCH_IMAGE_ID=%s\\n' "$image_id" >> "$GITHUB_ENV"\n`;
 const prefix=plan.prefix.replace(recovery,`      - name: Full recovery and migration plus assigned browser shard\n        env:\n          PHARA_BROWSER_SHARD: \${{ matrix.shard }}\n`).replace('          set -euo pipefail\n','          set -euo pipefail\n          [[ "$(docker image inspect --format \'{{.Id}}\' phara:ci)" == "$PHARA_BENCH_IMAGE_ID" ]]\n');
 const indent=text=>text.trimEnd().split("\n").map(line=>line?"    "+line:"").join("\n")+"\n";
 const shard=`          case "$PHARA_BROWSER_SHARD" in\n            foundation)\n${indent(plan.foundation)}              ;;\n            tasks)\n${indent(plan.tasks)}              ;;\n            *) exit 2 ;;\n          esac\n          [[ "$(docker image inspect --format '{{.Id}}' phara:ci)" == "$PHARA_BENCH_IMAGE_ID" ]]\n`;
 const summary=`  benchmark-complete:\n    runs-on: ubuntu-24.04\n    if: \${{ always() }}\n    needs: [browser-benchmark]\n    steps:\n      - name: Fail closed unless every matrix shard succeeds\n        env:\n          SHARDS: \${{ needs.browser-benchmark.result }}\n        run: test "$SHARDS" = success\n`;
 return head+plan.services+setup+plan.build+provenance+markerStep+prefix+shard+summary;
}
if(process.argv[1]&&pathToFileURL(process.argv[1]).href===import.meta.url){
 const raw=readFileSync(new URL("../../.github/workflows/ci.yml",import.meta.url),"utf8"),plan=inspectReviewedWorkflow(raw);
 process.stdout.write(process.argv[2]==="--inventory"?JSON.stringify({inventory:plan.inventory,hashes:plan.hashes},null,2)+"\n":template(plan));
}
