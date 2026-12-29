// TEST ONLY. Dedicated CI PostgreSQL database; migration 054 is executed as-is.
import assert from "node:assert/strict";
import {execFileSync,spawn} from "node:child_process";
import {readFileSync} from "node:fs";
if(process.env.GITHUB_ACTIONS!=="true"||process.env.PHARA_RANK_PG_FIXTURE!=="1")throw Error("Dedicated CI PostgreSQL fixture only");
const base=["run","--rm","-i","--network","host","-e","PGPASSWORD=fixture","postgres:17.12"];
const connect=["-h","127.0.0.1","-U","phara"],db="phara_rail_order_fixture";
const query=[...base,"psql",...connect,"-d",db,"-XAtq","-v","ON_ERROR_STOP=1"];
execFileSync("docker",[...base,"createdb",...connect,db],{stdio:"pipe",timeout:30000});
const run=sql=>execFileSync("docker",query,{input:sql,encoding:"utf8",timeout:30000}).trim();
const file=path=>readFileSync(new URL(path,import.meta.url),"utf8");
run("CREATE TABLE phara_accounts(id bigint PRIMARY KEY); CREATE TABLE phara_schema_migrations(version integer PRIMARY KEY); INSERT INTO phara_accounts VALUES (1),(2),(3),(4);");
run(file("../../cmd/phara/migrations/054_navigation_preferences.sql"));
run("INSERT INTO phara_navigation_preferences(account_id,visible_tabs,recent_spaces) VALUES(1,ARRAY['tasks','overview','search'],ARRAY[8,9]::bigint[]),(2,ARRAY['documents'],ARRAY[11]::bigint[]);");
run(file("./workspace-rail-order-fixture.sql"));
const state=id=>run(`SELECT array_to_string(tab_order,',')||':'||tabs_version||':'||array_to_string(visible_tabs,',')||':'||array_to_string(recent_spaces,',') FROM phara_navigation_preferences WHERE account_id=${id};`);
const move=(id,v,source,anchor,side)=>run(`SELECT rail_fixture_move(${id},${v},'${source}','${anchor}','${side}');`);
assert.equal(state(1),"overview,documents,tasks:1:tasks,overview,search:8,9");
assert.equal(move(1,1,"tasks","overview","before"),"moved");
assert.equal(state(1),"tasks,documents,overview:2:tasks,overview,search:8,9");
assert.equal(move(1,2,"tasks","overview","before"),"noop");
assert.equal(move(1,1,"tasks","overview","after"),"conflict");
assert.equal(move(1,2,"documents","overview","before"),"invalid");
assert.equal(move(1,2,"settings","overview","before"),"invalid");
assert.equal(run("SELECT rail_fixture_move(1,2,'tasks','overview','before',false);"),"invalid");
assert.equal(move(99,1,"tasks","overview","before"),"unauthorized");
assert.equal(state(2),"overview,documents,tasks:1:documents:11");
// Same statement as legacy setNavigationTabs. Existing preference survives.
const legacy=(id,tabs)=>run(`INSERT INTO phara_navigation_preferences(account_id,visible_tabs) VALUES(${id},ARRAY[${tabs.map(t=>`'${t}'`).join(",")}]::text[]) ON CONFLICT(account_id) DO UPDATE SET visible_tabs=EXCLUDED.visible_tabs;`);
legacy(1,["overview","tasks"]);assert.equal(state(1),"tasks,documents,overview:2:overview,tasks:8,9");
legacy(1,["overview","documents","tasks"]);assert.equal(state(1),"tasks,documents,overview:3:overview,documents,tasks:8,9");
assert.equal(move(1,2,"tasks","overview","after"),"conflict");
run("INSERT INTO phara_navigation_preferences(account_id,recent_spaces) VALUES(1,ARRAY[17]::bigint[]) ON CONFLICT(account_id) DO UPDATE SET recent_spaces=(array_prepend(17::bigint,array_remove(phara_navigation_preferences.recent_spaces,17::bigint)))[1:5];");
assert.equal(state(1),"tasks,documents,overview:3:overview,documents,tasks:17,8,9");
assert.equal(move(3,1,"tasks","overview","before"),"moved");
assert.equal(state(3),"tasks,overview,documents:2:overview,documents,tasks:");
assert.equal(run("SELECT count(*) FROM phara_navigation_preferences WHERE account_id=99;"),"0");
assert.throws(()=>run("UPDATE phara_navigation_preferences SET tab_order=ARRAY['tasks','tasks','overview'] WHERE account_id=1;"));
function txn(sql){return new Promise((resolve,reject)=>{
 const child=spawn("docker",query,{stdio:["pipe","pipe","pipe"]});let stdout="",stderr="";
 const timer=setTimeout(()=>{child.kill();reject(Error("rail fixture timeout"));},30000);
 child.stdout.on("data",v=>stdout+=v);child.stderr.on("data",v=>stderr+=v);child.on("error",e=>{clearTimeout(timer);reject(e);});
 child.on("close",code=>{clearTimeout(timer);code===0?resolve(stdout.split(/\r?\n/).find(v=>v==="moved"||v==="conflict")):reject(Error(stderr));});child.stdin.end(sql);
});}
const outcomes=await Promise.all([
 txn("BEGIN; SELECT rail_fixture_move(1,3,'tasks','overview','after'); SELECT pg_sleep(0.7); COMMIT;"),
 txn("BEGIN; SELECT rail_fixture_move(1,3,'documents','tasks','before'); SELECT pg_sleep(0.7); COMMIT;"),
]);
assert.deepEqual(outcomes.sort(),["conflict","moved"]);
assert.match(state(1),/^[a-z,]+:4:overview,documents,tasks:17,8,9$/);
assert.equal(state(2),"overview,documents,tasks:1:documents:11");
console.log("PASS isolated workspace rail order: exact legacy 054 backfill, hidden slots, legacy clients, account isolation, stale CAS, no-op, invalid order, independent visits and two-connection race");
