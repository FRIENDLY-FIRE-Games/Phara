// TEST ONLY. Fresh dedicated CI PostgreSQL database; no application schema, API,
// server configuration, release migration, real user or production connection.
import assert from "node:assert/strict";
import {execFileSync,spawn} from "node:child_process";
import {readFileSync} from "node:fs";
if(process.env.GITHUB_ACTIONS!=="true"||process.env.PHARA_RANK_PG_FIXTURE!=="1")throw Error("Dedicated CI PostgreSQL fixture only");
const image="postgres:17.12",database="phara_rank_fixture";
const base=["run","--rm","-i","--network","host","-e","PGPASSWORD=fixture",image];
const connect=["-h","127.0.0.1","-U","phara"];
const query=[...base,"psql",...connect,"-d",database,"-XAtq","-v","ON_ERROR_STOP=1"];
// Fail closed if database already exists. Never reuse/drop a preexisting DB.
execFileSync("docker",[...base,"createdb",...connect,database],{stdio:"pipe",timeout:30000});
const run=sql=>execFileSync("docker",query,{input:sql,encoding:"utf8",timeout:30000}).trim();
run(readFileSync(new URL("./universal-rank-fixture.sql",import.meta.url),"utf8"));
function txn(sql){
 return new Promise((resolve,reject)=>{
  const child=spawn("docker",query,{stdio:["pipe","pipe","pipe"]});let stdout="",stderr="";
  const timer=setTimeout(()=>{child.kill();reject(new Error("PostgreSQL race fixture timeout"));},30000);
  child.stdout.on("data",part=>stdout+=part);child.stderr.on("data",part=>stderr+=part);child.on("error",error=>{clearTimeout(timer);reject(error);});
  child.on("close",code=>{clearTimeout(timer);code===0?resolve(stdout.split(/\r?\n/).find(line=>line==="moved"||line==="conflict")):reject(new Error(stderr));});
  child.stdin.end(sql);
 });
}
// Two independent PostgreSQL connections contend for the same expected revision.
// One holds its write locks for a short interval; the other must see stale CAS.
const race=await Promise.all([
 txn("BEGIN; SELECT rank_fixture_move('race-from','race-to','task:7',1,1,'task:8','before'); SELECT pg_sleep(0.7); COMMIT;"),
 txn("BEGIN; SELECT rank_fixture_move('race-from','race-to','task:7',1,1,'task:9','after'); SELECT pg_sleep(0.7); COMMIT;"),
]);
assert.deepEqual(race.sort(),["conflict","moved"]);
assert.equal(run("SELECT count(*) FROM rank_fixture_item WHERE bucket='race-from';"),"0");
assert.equal(run("SELECT count(*)||':'||count(DISTINCT rank) FROM rank_fixture_item WHERE bucket='race-to';"),"3:3");
assert.equal(run("SELECT string_agg(version::text,',' ORDER BY bucket) FROM rank_fixture_bucket WHERE bucket IN ('race-from','race-to');"),"2,2");
console.log("PASS isolated PostgreSQL sparse rank: deferred uniqueness, mixed typed identities, cross-bucket move, rollback, stale CAS and two-connection lock race");
