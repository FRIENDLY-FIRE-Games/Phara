import {test} from "node:test";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import {spawnSync} from "node:child_process";
import {baseline,partition,generate,currentRecoveryPrefix} from "./ci-parallel-workflow-review.mjs";
const raw=baseline(),plan=partition(raw),actual=readFileSync(new URL("../../.github/workflows/ci.yml",import.meta.url),"utf8"),generated=generate(raw);
const bash=process.env.PHARA_REVIEW_BASH||(process.platform!=="win32"?"bash":undefined);
const between=(text,start,end)=>text.slice(text.indexOf(start),text.indexOf(end,text.indexOf(start)+start.length));
function occurrences(text,needle){return text.split(needle).length-1;}
const scripts=()=>{const lines=actual.split("\n"),out=[];for(let i=0;i<lines.length;i++)if(lines[i]==="        run: |"){const script=[];for(i++;i<lines.length&&(lines[i]===""||lines[i].startsWith("          "));i++)script.push(lines[i].slice(10));i--;out.push(script.join("\n")+"\n");}return out;};
test("workflow exactly reconstructs reviewed baseline without disappearing scenarios",()=>{
 assert.equal(actual,generated);assert.equal(plan.prefix+plan.foundation+plan.tasks,plan.oldRecovery);
 assert.equal(plan.inventory.foundation.length,24);assert.equal(plan.inventory.tasks.length,19);assert.equal(new Set([...plan.inventory.foundation,...plan.inventory.tasks]).size,43);
 assert.ok(actual.startsWith(plan.header));assert.ok(actual.endsWith(plan.oldContainerd));
 const core=between(actual,"  core:\n","  browser-foundation:\n"),foundation=between(actual,"  browser-foundation:\n","  browser-tasks:\n"),tasks=between(actual,"  browser-tasks:\n","  accounts:\n"),accounts=between(actual,"  accounts:\n","  checks:\n");
 const originalPreflight=between(plan.oldCore,"      - name: Test isolated runner admission and coordinator (synthetic only)\n","      - name: Build release (includes TypeScript checks)\n");
 const originalGoAndCompose=plan.oldCore.slice(plan.oldCore.indexOf("      - name: Go tests and vet\n"));
 assert.ok(core.includes(originalPreflight));assert.ok(core.includes(originalGoAndCompose));
 assert.ok(foundation.includes(plan.foundation.trimEnd()));assert.ok(tasks.includes(plan.tasks.trimEnd()));
 assert.ok(accounts.includes(plan.oldAccount.slice(plan.oldAccount.indexOf("          source deploy/load/workspace-fixed-ci.sh\n"))));
 for(const body of [core,foundation,tasks,accounts]){assert.ok(body.includes(plan.services));assert.ok(body.includes(plan.buildStep));assert.ok(body.includes(plan.markers));assert.match(body,/\[\[ "\$\(git rev-parse HEAD\)" == "\$GITHUB_SHA" \]\]/);assert.match(body,/RUNNER_ENVIRONMENT:-.*github-hosted/);assert.match(body,/persist-credentials: false/);}
 assert.ok(foundation.includes(currentRecoveryPrefix(plan.prefix).slice(plan.prefix.indexOf('          fixture_dir='))));assert.ok(tasks.includes(currentRecoveryPrefix(plan.prefix).slice(plan.prefix.indexOf('          fixture_dir='))));
 for(const name of [...plan.inventory.foundation,...plan.inventory.tasks]){const [command,file]=name.startsWith("node ")?["node",name.slice(5)]:["python3 -B",name.slice(11)];assert.equal(occurrences(actual,`${command} deploy/load/${file}`),1,name);}
 assert.equal(occurrences(actual,"python3 -B deploy/load/accounts.py"),1);assert.equal(occurrences(actual,"bash deploy/load/messenger-attachment-recovery.sh"),2);assert.equal(occurrences(actual,"go test -p 1 ./... && go vet ./..."),1);
});
test("required checks context is fail-closed and all service gates keep independent hosted fixtures",()=>{
 assert.equal(occurrences(actual,"  checks:\n"),1);const gate=between(actual,"  checks:\n","  containerd-image-identity:\n");
 assert.match(gate,/if: \$\{\{ always\(\) \}\}/);assert.match(gate,/needs: \[core, browser-foundation, browser-tasks, accounts, containerd-image-identity\]/);
 for(const [status,job] of [["CORE","core"],["FOUNDATION","browser-foundation"],["TASKS","browser-tasks"],["ACCOUNTS","accounts"],["CONTAINERD","containerd-image-identity"]]){assert.ok(gate.includes(`${status}: \${{ needs.${job}.result }}`));assert.ok(gate.includes(`test "$${status}" = success`));}
 assert.doesNotMatch(actual,/continue-on-error|pull_request_target|secrets\.|actions\/upload-artifact|actions\/download-artifact|paths-ignore|^\s+paths:/m);
 assert.throws(()=>partition(raw+"\n"),/exact baseline/);
});
test("all original/generated shell scripts parse and the aggregate rejects failure, missing, skipped or cancelled results",{skip:!bash},()=>{
 const commands=scripts();assert.ok(commands.length>=20);
 for(const command of commands){const res=spawnSync(bash,["-n","-"],{input:command,encoding:"utf8",windowsHide:true});assert.equal(res.status,0,res.stderr);}
 const gate=commands.find(s=>s.includes('test "$CORE" = success'));assert.ok(gate);
 const all={CORE:"success",FOUNDATION:"success",TASKS:"success",ACCOUNTS:"success",CONTAINERD:"success"};
 const run=env=>spawnSync(bash,["-c",gate],{env:{...process.env,...env},encoding:"utf8",windowsHide:true});
 assert.equal(run(all).status,0);for(const field of Object.keys(all))for(const result of ["failure","cancelled","skipped",""]){assert.notEqual(run({...all,[field]:result}).status,0,`${field}:${result}`);}
});
