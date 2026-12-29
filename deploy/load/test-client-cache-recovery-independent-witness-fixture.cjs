'use strict';
const test=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const os=require('node:os');
const path=require('node:path');
const crypto=require('node:crypto');
const {spawn}=require('node:child_process');
const {DatabaseSync}=require('node:sqlite');
const {canonical,verify,fresh,challenge}=require('./client-cache-recovery-independent-witness-fixture.cjs');
const service=path.join(__dirname,'client-cache-recovery-independent-witness-fixture.cjs');
function call(root, request) {
  return new Promise((resolve,reject)=>{
    const child=spawn(process.execPath,[service,root],{env:{...process.env,PHARA_INDEPENDENT_WITNESS_FIXTURE:'1'},stdio:['pipe','pipe','pipe'],windowsHide:true});
    let out='',done=false;
    const finish=(error,result)=>{if(done)return;done=true;clearTimeout(timer);error?reject(error):resolve(result);};
    const timer=setTimeout(()=>{child.kill();finish(Error('witness timeout'));},10000);
    child.once('error',()=>finish(Error('witness unavailable')));
    child.stdout.on('data',data=>{out+=data;if(out.length>16384){child.kill();finish(Error('oversize reply'));}});
    child.stderr.resume();child.stdin.on('error',()=>finish(Error('witness unavailable')));
    child.once('close',code=>{if(code!==0)return finish(Error('witness refused'));try{finish(null,JSON.parse(out));}catch{finish(Error('invalid witness response'));}});
    child.stdin.end(JSON.stringify(request));
  });
}
function temp(t,prefix){const p=fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(),prefix)));t.after(()=>fs.rmSync(p,{recursive:true,force:true}));return p;}
function head(){return {scope:fresh(),incarnation:fresh(),epoch:1,revision:1,phase:'active',workspace:fresh(),messenger:fresh(),attempt:fresh()};}
function next(h){return {...h,epoch:h.epoch+1,revision:h.revision+1,phase:'pending',workspace:fresh(),messenger:fresh(),attempt:fresh()};}
function activate(h){return {...h,revision:h.revision+1,phase:'active'};}
async function witness(t,initial=head()) {
  const root=temp(t,'phara-independent-witness-'),admin=challenge();
  const pub=await call(root,{op:'bootstrap',head:initial,admin});
  const pin=crypto.createPublicKey(pub.publicKey);
  const read=(scope,nonce)=>call(root,{op:'read',scope,nonce});
  const cas=(expected,n,token=admin)=>call(root,{op:'cas',expected,next:n,admin:token});
  return {root,initial,pin,read,cas};
}
function writeEcho(pathname,service,h){
  const db=new DatabaseSync(pathname);
  try{db.exec('CREATE TABLE IF NOT EXISTS echo (value TEXT NOT NULL); DELETE FROM echo;');
    db.prepare('INSERT INTO echo VALUES (?)').run(JSON.stringify([service,h.scope,h.incarnation,h.epoch,h[service]]));}
  finally{db.close();}
}
function readEcho(pathname){
  const db=new DatabaseSync(pathname,{readOnly:true});
  try {const rows=db.prepare('SELECT value FROM echo').all();assert.equal(rows.length,1);return rows[0].value;}
  finally{db.close();}
}
const vector=Buffer.from('synthetic private task fixture only');
class Host {
  constructor(root,pin,read){this.root=root;this.pin=pin;this.readWitness=read;this.key=crypto.randomBytes(32);this.reads=0;this.unwraps=0;}
  install(h){
    fs.writeFileSync(path.join(this.root,'anchor.json'),canonical(h));
    for(const service of ['workspace','messenger'])writeEcho(path.join(this.root,service+'.sqlite'),service,h);
  }
  snapshot(){return Object.fromEntries(['anchor.json','workspace.sqlite','messenger.sqlite','private.bin'].map(n=>[n,fs.readFileSync(path.join(this.root,n))]));}
  rollback(snapshot){for(const [n,b] of Object.entries(snapshot))fs.writeFileSync(path.join(this.root,n),b);}
  local(){
    const raw=fs.readFileSync(path.join(this.root,'anchor.json'),'utf8'), h=JSON.parse(raw);
    assert.equal(raw,canonical(h));assert.equal(h.phase,'active');
    for(const service of ['workspace','messenger'])assert.equal(readEcho(path.join(this.root,service+'.sqlite')),JSON.stringify([service,h.scope,h.incarnation,h.epoch,h[service]]));
    return h;
  }
  async gate(){
    const h=this.local(),nonce=challenge();
    verify(await this.readWitness(h.scope,nonce),nonce,this.pin,h);
    assert.equal(canonical(this.local()),canonical(h));
    return h;
  }
  async write(){
    const h=await this.gate();const iv=crypto.randomBytes(12),c=crypto.createCipheriv('aes-256-gcm',this.key,iv);
    c.setAAD(Buffer.from(canonical(h)));const enc=Buffer.concat([c.update(vector),c.final()]);
    assert.equal(canonical(await this.gate()),canonical(h));
    fs.writeFileSync(path.join(this.root,'private.bin'),Buffer.concat([iv,c.getAuthTag(),enc]));
  }
  async restore(after=async()=>{}){
    let plain;
    try{
      const h=await this.gate();
      this.reads++;const encrypted=fs.readFileSync(path.join(this.root,'private.bin'));
      assert.equal(canonical(await this.gate()),canonical(h));
      this.unwraps++;const d=crypto.createDecipheriv('aes-256-gcm',this.key,encrypted.subarray(0,12));
      d.setAAD(Buffer.from(canonical(h)));d.setAuthTag(encrypted.subarray(12,28));
      plain=Buffer.concat([d.update(encrypted.subarray(28)),d.final()]);
      await after();
      assert.equal(canonical(await this.gate()),canonical(h));assert.deepEqual(plain,vector);
      return Buffer.from(plain);
    }catch{ return null; }
    finally{if(plain)plain.fill(0);}
  }
}
test('exact signed current head survives independent processes; replay/foreign/key invalid/outage denied before unwrap',async t=>{
  const w=await witness(t),h=new Host(temp(t,'phara-local-host-'),w.pin,w.read);h.install(w.initial);await h.write();
  const nonce=challenge(),saved=await w.read(w.initial.scope,nonce);
  assert.deepEqual(verify(saved,nonce,w.pin,w.initial),w.initial);
  assert.throws(()=>verify(saved,challenge(),w.pin,w.initial));
  assert.throws(()=>verify({...saved,head:{...saved.head,epoch:2}},nonce,w.pin,w.initial));
  assert.throws(()=>verify(saved,nonce,crypto.generateKeyPairSync('ed25519').publicKey,w.initial));
  await assert.rejects(w.read(fresh(),challenge()));
  const foreign=await witness(t,{...w.initial,scope:fresh()});
  for(const read of [async()=>saved,async(scope,n)=>foreign.read(foreign.initial.scope,n),async()=>{throw Error('offline');},async(scope,n)=>({...await w.read(scope,n),signature:Buffer.alloc(64).toString('base64')})]){
    h.readWitness=read;assert.equal(await h.restore(),null);assert.equal(h.reads,0);assert.equal(h.unwraps,0);
  }
  h.readWitness=w.read;assert.deepEqual(await h.restore(),vector);assert.equal(h.unwraps,1);
});
test('process-concurrent exact CAS, pending denial, independent witness defeats simultaneous local DB/anchor rollback',async t=>{
  const w=await witness(t),h=new Host(temp(t,'phara-local-host-'),w.pin,w.read);h.install(w.initial);await h.write();
  const old=h.snapshot(),p=next(w.initial),competitor=next(w.initial);
  const results=await Promise.allSettled([w.cas(w.initial,p),w.cas(w.initial,competitor)]);
  assert.equal(results.filter(x=>x.status==='fulfilled').length,1);
  const won=results[0].status==='fulfilled'?p:competitor;
  const n=challenge(),pending=await w.read(w.initial.scope,n);
  assert.equal(canonical(pending.head),canonical(won));assert.throws(()=>verify(pending,n,w.pin,won));
  await assert.rejects(w.cas(won,activate(won),challenge()));
  await assert.rejects(w.cas(won,{...activate(won),revision:won.revision+2}));
  await assert.rejects(w.cas(won,{...activate(won),epoch:won.epoch-1}));
  assert.equal(await h.restore(),null);assert.equal(h.unwraps,0);
  const active=activate(won);await w.cas(won,active);h.install(active);await h.write();
  assert.deepEqual(await h.restore(),vector);const reads=h.reads,unwraps=h.unwraps;
  h.rollback(old);assert.equal(canonical(h.local()),canonical(w.initial));
  assert.equal(await h.restore(),null);assert.equal(h.reads,reads);assert.equal(h.unwraps,unwraps);
  const latest=challenge();assert.deepEqual(verify(await w.read(active.scope,latest),latest,w.pin,active),active);
  await assert.rejects(w.cas(active,w.initial));
  await assert.rejects(w.cas(active,{...next(active),workspace:w.initial.workspace}));
});
test('post-unwrap outage or advance denies release; detached witness is not re-created',async t=>{
  const w=await witness(t),h=new Host(temp(t,'phara-local-host-'),w.pin,w.read);h.install(w.initial);await h.write();
  assert.equal(await h.restore(async()=>{h.readWitness=async()=>{throw Error('unavailable');};}),null);
  assert.equal(h.unwraps,1);h.readWitness=w.read;
  const pending=next(w.initial);assert.equal(await h.restore(async()=>{await w.cas(w.initial,pending);}),null);
  assert.equal(h.unwraps,2);assert.equal(await h.restore(),null);assert.equal(h.unwraps,2);
  const signer=path.join(w.root,'signer.pem');fs.renameSync(signer,signer+'.lost');
  await assert.rejects(w.read(w.initial.scope,challenge()));
  assert.equal(fs.existsSync(signer),false);
  const missing=temp(t,'phara-independent-witness-');await assert.rejects(call(missing,{op:'read',scope:w.initial.scope,nonce:challenge()}));
  assert.equal(fs.existsSync(path.join(missing,'witness.sqlite')),false);
});


test('negative control: rolling back the witness itself defeats this same-host fixture',async t=>{
  const w=await witness(t),h=new Host(temp(t,'phara-local-host-'),w.pin,w.read);h.install(w.initial);await h.write();
  const local=h.snapshot(), witnessDb=path.join(w.root,'witness.sqlite'), prior=fs.readFileSync(witnessDb);
  const pending=next(w.initial);await w.cas(w.initial,pending);const active=activate(pending);await w.cas(pending,active);
  h.install(active);await h.write();h.rollback(local);
  assert.equal(await h.restore(),null);
  // Only for the negative fixture: intentionally revert the separately retained witness too.
  fs.writeFileSync(witnessDb,prior);
  // Same pinned key signs a fresh challenge over stale restored storage: external retention is indispensable.
  assert.deepEqual(await h.restore(),vector);
});
