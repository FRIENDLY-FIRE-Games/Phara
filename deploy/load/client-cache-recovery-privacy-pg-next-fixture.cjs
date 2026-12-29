'use strict';
// Hosted disposable PG rehearsal only. No ordinary database, route, schema or real backup.
const assert=require('node:assert/strict');
const fs=require('node:fs');
const os=require('node:os');
const path=require('node:path');
const crypto=require('node:crypto');
const {spawnSync}=require('node:child_process');
const privacy=require('./client-cache-recovery-privacy-history-fixture.cjs');
const {canonical,verifyCurrent,verify,fresh,challenge}=require('./client-cache-recovery-independent-witness-fixture.cjs');
const witnessScript=path.join(__dirname,'client-cache-recovery-independent-witness-fixture.cjs');
const CONTROL='phara_restoration_authority_fixture';
const SOURCES=['phara_privacy_next_workspace','phara_privacy_next_messenger'];
const TARGETS=['phara_privacy_next_workspace_restored','phara_privacy_next_messenger_restored'];
const DBS=[CONTROL,...SOURCES,...TARGETS];
const id=v=>typeof v==='string'&&/^[0-9a-f]{32}$/.test(v)&&!/^0+$/.test(v);
let phase='entry';
function need(ok){if(!ok)throw Error('privacy PG fixture refused');}
function stage(name){phase=name;console.log('cache-recovery-privacy-pg-phase='+name);}
function quoteId(v){need(id(v));return "'"+v+"'";}
function quoteHash(v){need(typeof v==='string'&&/^[0-9a-f]{64}$/.test(v));return "'"+v+"'";}
function sqlReplay(backup,head,events) {
  const end=privacy.reconcile(backup,head,events);
  const old=privacy.checkpoint(backup.seq,backup.hash);
  let body="IF NOT EXISTS(SELECT 1 FROM cache_privacy_next_checkpoint WHERE id=1 AND seq="+old.seq+" AND digest="+quoteHash(old.hash)+" FOR UPDATE) THEN RAISE EXCEPTION 'fixture checkpoint mismatch'; END IF;\n";
  for(const e of events){
    const actor=quoteId(e.actor),object=quoteId(e.object),lineage=quoteId(e.lineage);
    const predicate=['session-revoke','account-change','server-change'].includes(e.kind)?'actor='+actor:
      ['object-delete','attachment-delete'].includes(e.kind)?'object_id='+object:
      e.kind==='membership-rejoin'?'actor='+actor+' AND lineage='+lineage:
      'actor='+actor+' AND object_id='+object+' AND lineage='+lineage;
    body+='UPDATE cache_privacy_next_visibility SET allowed=false WHERE '+predicate+';\n';
  }
  body+='UPDATE cache_privacy_next_checkpoint SET seq='+end.seq+',digest='+quoteHash(end.hash)+' WHERE id=1;';
  return 'BEGIN; DO $fixture$ BEGIN\n'+body+'\nEND; $fixture$; COMMIT;';
}
function run(cmd,args,input,timeout=40000,env=process.env){
  const r=spawnSync(cmd,args,{input,env,timeout,maxBuffer:16*1024*1024,windowsHide:true});
  need(!r.error&&r.status===0&&Buffer.isBuffer(r.stdout));
  return r.stdout;
}
class PG {
  constructor(cid,cluster){
    stage('hosted-admission');
    need(process.platform==='linux'&&process.env.GITHUB_ACTIONS==='true'&&process.env.RUNNER_ENVIRONMENT==='github-hosted'&&process.env.RUNNER_OS==='Linux'
      &&process.env.PHARA_TEST_CACHE_RECOVERY_PRIVACY_PG==='1'&&(!process.env.DOCKER_HOST||process.env.DOCKER_HOST==='unix:///var/run/docker.sock')
      &&(!process.env.DOCKER_CONTEXT||process.env.DOCKER_CONTEXT==='default')&&/^[a-f0-9]{64}$/.test(cid)&&/^phara-cache-proof-[a-f0-9]{24}$/.test(cluster));
    stage('docker-context');this.cid=cid;this.cluster=cluster;
    need(run('docker',['context','inspect','default','--format','{{.Endpoints.docker.Host}}']).toString().trim()==='unix:///var/run/docker.sock');
    stage('owned-cluster');this.verify(CONTROL);
  }
  owned(){
    const got=run('docker',['--context','default','container','inspect','-f','{{index .Config.Labels "phara.cache-proof"}}:{{.Name}}:{{.HostConfig.NetworkMode}}',this.cid]).toString().trim();
    need(got===this.cluster.slice('phara-cache-proof-'.length)+':/'+this.cluster+':host');
  }
  pg(command,db,args=[],input){
    need(DBS.includes(db));this.owned();
    return run('docker',['--context','default','exec','-i','-e','PGPASSWORD=fixture',this.cid,command,'-h','127.0.0.1','-p','55439','-U','phara_fixture','-d',db,...args],input,60000);
  }
  sql(db,sql){return this.pg('psql',db,['-X','-v','ON_ERROR_STOP=1','-Atq','-c',sql]).toString().trim();}
  verify(db,empty=false){
    need(this.sql(db,"SELECT current_database()='"+db+"' AND inet_server_addr()=inet '127.0.0.1' AND inet_client_addr()=inet '127.0.0.1' AND inet_server_port()=55439 AND current_setting('cluster_name')='"+this.cluster+"' AND current_setting('listen_addresses')='127.0.0.1'"+(empty?" AND NOT EXISTS(SELECT 1 FROM pg_tables WHERE schemaname='public')":''))==='t');
  }
  create(db){
    need([...SOURCES,...TARGETS].includes(db));this.verify(CONTROL);
    need(this.sql(CONTROL,"SELECT NOT EXISTS(SELECT 1 FROM pg_database WHERE datname='"+db+"')")==='t');
    this.sql(CONTROL,'CREATE DATABASE '+db);this.verify(db,true);
  }
  setup(db,records){
    this.create(db);
    this.sql(db,'CREATE TABLE cache_privacy_next_checkpoint(id integer PRIMARY KEY CHECK(id=1),seq bigint NOT NULL,digest text NOT NULL); CREATE TABLE cache_privacy_next_visibility(actor text NOT NULL,object_id text NOT NULL,lineage text NOT NULL,allowed boolean NOT NULL); INSERT INTO cache_privacy_next_checkpoint VALUES(1,0,'+quoteHash(privacy.GENESIS)+');');
    for(const r of records)this.sql(db,'INSERT INTO cache_privacy_next_visibility VALUES('+r.map(quoteId).join(',')+',true)');
  }
  dump(db){
    need(SOURCES.includes(db));this.verify(db);
    const raw=this.pg('pg_dump',db,['--format=custom','--no-owner','--no-acl']);need(raw.length>0&&raw.length<=16*1024*1024&&raw.subarray(0,5).toString()==='PGDMP');return raw;
  }
  restore(source,target,raw){
    need(SOURCES[TARGETS.indexOf(target)]===source&&Buffer.isBuffer(raw)&&raw.length<=16*1024*1024&&raw.subarray(0,5).toString()==='PGDMP');
    this.verify(source);this.create(target);this.pg('pg_restore',target,['--single-transaction','--exit-on-error','--no-owner','--no-acl'],raw);this.verify(target);
  }
  checkpoint(db){this.verify(db);return JSON.parse(this.sql(db,"SELECT json_build_object('seq',seq,'hash',digest)::text FROM cache_privacy_next_checkpoint WHERE id=1"));}
  allowed(db){this.verify(db);return JSON.parse(this.sql(db,"SELECT COALESCE(json_agg(json_build_array(actor,object_id,lineage) ORDER BY actor,object_id,lineage),'[]'::json)::text FROM cache_privacy_next_visibility WHERE allowed"));}
  replay(db,old,head,events){this.verify(db);this.sql(db,sqlReplay(old,head,events));return this.checkpoint(db);}
}
function request(root,input){
  return JSON.parse(run(process.execPath,[witnessScript,root],JSON.stringify(input),10000,{...process.env,PHARA_INDEPENDENT_WITNESS_FIXTURE:'1'}));
}
function execute(pg){
  stage('independent-witness-bootstrap');
  const root=fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(),'phara-independent-witness-')));
  try{
    const admin=challenge(),base={scope:fresh(),incarnation:fresh(),epoch:1,revision:1,phase:'active',workspace:fresh(),messenger:fresh(),attempt:fresh(),privacySeq:0,privacyDigest:privacy.GENESIS};
    const pin=crypto.createPublicKey(request(root,{op:'bootstrap',head:base,admin}).publicKey);
    const owner=[fresh(),fresh(),fresh()],hidden=[fresh(),fresh(),fresh()],otherReader=[fresh(),hidden[1],fresh()],deleted=[fresh(),fresh(),fresh()],deletedOther=[fresh(),deleted[1],fresh()],rejoin=[fresh(),fresh(),fresh()],attachment=[fresh(),fresh(),fresh()],revoked=[fresh(),fresh(),fresh()],revokedOther=[revoked[0],fresh(),fresh()];
    const rows=[owner,hidden,otherReader,deleted,deletedOther,rejoin,attachment,revoked,revokedOther];
    stage('synthetic-source-dbs');for(const db of SOURCES)pg.setup(db,rows);
    let current=base;
    const event=(h,kind,[actor,object,lineage])=>({seq:h.privacySeq+1,scope:h.scope,incarnation:h.incarnation,kind,actor,object,lineage,previous:h.privacyDigest});
    const append=(kind,row)=>{current=request(root,{op:'append-privacy',expected:current,event:event(current,kind,row),admin}).head;};
    const checkpoint=h=>({seq:h.privacySeq,hash:h.privacyDigest});
    const range=(h,old)=>{
      const nonce=challenge(),r=request(root,{op:'read-privacy',scope:h.scope,nonce,backup:old});
      need(canonical(verifyCurrent(r.signed,nonce,pin))===canonical(h));privacy.reconcile(old,h,r.events);return r.events;
    };
    append('expiry',revokedOther);
    const backup=checkpoint(current),genesis=checkpoint(base),initial=range(current,genesis);
    for(const db of SOURCES)assert.deepEqual(pg.replay(db,genesis,current,initial),backup);
    stage('actual-synthetic-dumps');const snapshots=SOURCES.map(db=>pg.dump(db));
    for(const [kind,row] of [['object-hide',hidden],['object-delete',deleted],['membership-rejoin',rejoin],['attachment-delete',attachment],['session-revoke',revoked]])append(kind,row);
    const pending={...current,epoch:current.epoch+1,revision:current.revision+1,phase:'pending',workspace:fresh(),messenger:fresh(),attempt:fresh()};
    request(root,{op:'cas',expected:current,next:pending,admin});current=pending;
    stage('actual-synthetic-restores');for(let i=0;i<2;i++)pg.restore(SOURCES[i],TARGETS[i],snapshots[i]);
    for(const db of TARGETS)need(pg.allowed(db).some(r=>r[1]===deleted[1]));
    stage('signed-range-validation');const retained=range(current,backup);
    for(const malformed of [retained.slice(1),retained.slice(0,-1),[{...retained[0],actor:fresh()},...retained.slice(1)]]){
      for(const db of TARGETS){assert.throws(()=>pg.replay(db,backup,current,malformed));assert.deepEqual(pg.checkpoint(db),backup);}
    }
    const activation=()=>{
      const nonce=challenge();need(canonical(verifyCurrent(request(root,{op:'read',scope:current.scope,nonce}),nonce,pin))===canonical(current));
      for(const db of TARGETS)assert.deepEqual(pg.checkpoint(db),checkpoint(current));
      const active={...current,phase:'active',revision:current.revision+1};request(root,{op:'cas',expected:current,next:active,admin});current=active;
    };
    stage('actual-pg-effect-replay');pg.replay(TARGETS[0],backup,current,retained);assert.throws(activation);pg.replay(TARGETS[1],backup,current,retained);
    const unaffected=[owner,otherReader].sort((a,b)=>a.join().localeCompare(b.join()));
    for(const db of TARGETS)assert.deepEqual(pg.allowed(db).sort((a,b)=>a.join().localeCompare(b.join())),unaffected);
    stage('pending-activation-race');const before=checkpoint(current),stale=current;append('object-hide',otherReader);
    assert.throws(()=>request(root,{op:'cas',expected:stale,next:{...stale,phase:'active',revision:stale.revision+1},admin}));
    assert.throws(activation);const delta=range(current,before);
    for(const db of TARGETS){pg.replay(db,before,current,delta);assert.deepEqual(pg.allowed(db),[owner]);}
    stage('final-activation');activation();const nonce=challenge();verify(request(root,{op:'read',scope:current.scope,nonce}),nonce,pin,current);
    console.log('cache-recovery-privacy-pg: PASS actual two synthetic PG dumps/restores; independently retained signed privacy replay; mixed checkpoint and stale activation denied; unrelated reader preserved until own hide');
  } finally {fs.rmSync(root,{recursive:true,force:true});}
}
if(require.main===module){
  try{need(process.argv.length===4);execute(new PG(process.argv[2],process.argv[3]));}
  catch{console.error('cache-recovery-privacy-pg: FAIL phase='+phase+' (redacted)');process.exitCode=1;}
}
module.exports={sqlReplay,PG};
