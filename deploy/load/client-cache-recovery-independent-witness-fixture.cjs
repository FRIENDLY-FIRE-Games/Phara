'use strict';
// Test-only independent process/store protocol. No network listener, production route, provider or key.
const { DatabaseSync } = require('node:sqlite');
const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const privacy = require('./client-cache-recovery-privacy-history-fixture.cjs');
const fixture = process.env.PHARA_INDEPENDENT_WITNESS_FIXTURE === '1';
const fields = ['scope','incarnation','epoch','revision','phase','workspace','messenger','attempt','privacySeq','privacyDigest'];
const id = v => typeof v === 'string' && /^[0-9a-f]{32}$/.test(v) && !/^0+$/.test(v);
const fresh = () => crypto.randomBytes(16).toString('hex');
const challenge = () => crypto.randomBytes(32).toString('hex');
const isChallenge = v => typeof v === 'string' && /^[0-9a-f]{64}$/.test(v) && !/^0+$/.test(v);
const requireThat = v => { if (!v) throw new Error('fixture unavailable'); };
function exact(v, keys) { return v && Object.getPrototypeOf(v) === Object.prototype && Object.keys(v).sort().join(',') === [...keys].sort().join(','); }
function canonical(h) {
  requireThat(exact(h,fields) && [h.scope,h.incarnation,h.workspace,h.messenger,h.attempt].every(id)
    && new Set([h.scope,h.incarnation,h.workspace,h.messenger,h.attempt]).size===5
    && Number.isSafeInteger(h.epoch) && h.epoch>=1 && Number.isSafeInteger(h.revision) && h.revision>=1
    && ['pending','active'].includes(h.phase));
  privacy.checkpoint(h.privacySeq,h.privacyDigest);
  return JSON.stringify(Object.fromEntries(fields.map(k=>[k,h[k]])));
}
const hash = b => crypto.createHash('sha256').update(b).digest('hex');
const keyId = publicKey => hash(publicKey.export({type:'spki',format:'der'}));
function statement(head,nonce,kid) {
  requireThat(isChallenge(nonce)&&isChallenge(kid));
  return Buffer.from(JSON.stringify(['phara-independent-witness-fixture-v2',kid,nonce,canonical(head)]));
}
function verifyCurrent(reply, nonce, pinnedPublic) {
  requireThat(exact(reply,['head','nonce','kid','signature'])&&reply.nonce===nonce&&reply.kid===keyId(pinnedPublic)
    && typeof reply.signature==='string' && /^[A-Za-z0-9+/]{86}==$/.test(reply.signature));
  const sig=Buffer.from(reply.signature,'base64');
  requireThat(sig.length===64&&sig.toString('base64')===reply.signature
    && crypto.verify(null,statement(reply.head,nonce,reply.kid),pinnedPublic,sig));
  canonical(reply.head);
  return reply.head;
}
function verify(reply,nonce,pinnedPublic,expected) {
  const h=verifyCurrent(reply,nonce,pinnedPublic);requireThat(h.phase==='active'&&canonical(h)===canonical(expected));return h;
}
function transition(current,next) {
  canonical(current);canonical(next);
  requireThat(current.scope===next.scope && current.incarnation===next.incarnation
    && next.revision===current.revision+1&&next.privacySeq===current.privacySeq&&next.privacyDigest===current.privacyDigest
    && (current.phase==='active' && next.phase==='pending' && next.epoch===current.epoch+1
      && [next.workspace,next.messenger,next.attempt].every(v=>![current.workspace,current.messenger,current.attempt].includes(v))
      || current.phase==='pending' && next.phase==='active' && next.epoch===current.epoch
      && ['workspace','messenger','attempt'].every(k=>next[k]===current[k])));
}
function rootCheck(root) {
  requireThat(fixture && typeof root==='string' && path.isAbsolute(root)
    && /^phara-independent-witness-[a-zA-Z0-9_-]+$/.test(path.basename(root))
    && !fs.lstatSync(root).isSymbolicLink() && fs.realpathSync(root)===root);
}
function service(root, input) {
  rootCheck(root); const file=path.join(root,'witness.sqlite'),keyfile=path.join(root,'signer.pem');
  requireThat(input && typeof input.op==='string');
  if (input.op==='bootstrap') {
    requireThat(exact(input,['op','head','admin'])&&!fs.existsSync(file)&&!fs.existsSync(keyfile)&&isChallenge(input.admin));
    const head=canonical(input.head);
    requireThat(input.head.epoch===1&&input.head.revision===1&&input.head.phase==='active'&&input.head.privacySeq===0&&input.head.privacyDigest===privacy.GENESIS);
    const key=crypto.generateKeyPairSync('ed25519');
    const privatePem=key.privateKey.export({type:'pkcs8',format:'pem'});
    const publicPem=key.publicKey.export({type:'spki',format:'pem'});
    fs.writeFileSync(keyfile,privatePem,{flag:'wx',mode:0o600});const fd=fs.openSync(file,'wx',0o600);fs.closeSync(fd);
    const db=new DatabaseSync(file);
    try {
      db.exec('PRAGMA synchronous=FULL; BEGIN IMMEDIATE; CREATE TABLE authority (id INTEGER PRIMARY KEY CHECK(id=1), head TEXT NOT NULL, admin TEXT NOT NULL, kid TEXT NOT NULL); CREATE TABLE history (revision INTEGER PRIMARY KEY, head TEXT NOT NULL); CREATE TABLE privacy_events (seq INTEGER PRIMARY KEY, event TEXT NOT NULL, digest TEXT NOT NULL);');
      db.prepare('INSERT INTO authority VALUES (1,?,?,?)').run(head,hash(input.admin),keyId(key.publicKey));
      db.prepare('INSERT INTO history VALUES (?,?)').run(1,head);db.exec('COMMIT');
      return {publicKey:publicPem};
    } finally {db.close();}
  }
  requireThat(fs.existsSync(file)&&fs.lstatSync(file).isFile()&&!fs.lstatSync(file).isSymbolicLink()&&fs.existsSync(keyfile)&&fs.lstatSync(keyfile).isFile()&&!fs.lstatSync(keyfile).isSymbolicLink());
  const db=new DatabaseSync(file);
  try {
    db.exec('PRAGMA busy_timeout=5000; PRAGMA synchronous=FULL;');
    if(input.op==='append-privacy') {
      requireThat(exact(input,['op','expected','event','admin'])&&isChallenge(input.admin));
      db.exec('BEGIN IMMEDIATE');
      try {
        const row=db.prepare('SELECT head,admin,kid FROM authority WHERE id=1').get();
        requireThat(row&&row.kid===keyId(crypto.createPublicKey(crypto.createPrivateKey(fs.readFileSync(keyfile))))&&crypto.timingSafeEqual(Buffer.from(row.admin),Buffer.from(hash(input.admin)))&&row.head===canonical(input.expected));
        const next=privacy.append(input.expected,input.event),encoded=canonical(next);
        db.prepare('INSERT INTO privacy_events VALUES (?,?,?)').run(input.event.seq,privacy.canonicalEvent(input.event),next.privacyDigest);
        requireThat(db.prepare('UPDATE authority SET head=? WHERE id=1 AND head=?').run(encoded,row.head).changes===1);
        db.prepare('INSERT INTO history VALUES (?,?)').run(next.revision,encoded);db.exec('COMMIT');
        return {head:next};
      }catch(e){db.exec('ROLLBACK');throw e;}
    }
    if(input.op==='cas') {
      requireThat(exact(input,['op','expected','next','admin'])&&isChallenge(input.admin));
      db.exec('BEGIN IMMEDIATE');
      try {
        const row=db.prepare('SELECT head,admin,kid FROM authority WHERE id=1').get();
        requireThat(row&&row.kid===keyId(crypto.createPublicKey(crypto.createPrivateKey(fs.readFileSync(keyfile))))&&crypto.timingSafeEqual(Buffer.from(row.admin),Buffer.from(hash(input.admin)))&&row.head===canonical(input.expected));
        transition(input.expected,input.next);
        const next=canonical(input.next);
        if(input.next.phase==='pending') for(const row of db.prepare('SELECT head FROM history').all()) {
          const prior=JSON.parse(row.head);requireThat([input.next.workspace,input.next.messenger,input.next.attempt].every(v=>![prior.workspace,prior.messenger,prior.attempt].includes(v)));
        }
        requireThat(db.prepare('UPDATE authority SET head=? WHERE id=1 AND head=?').run(next,row.head).changes===1);
        db.prepare('INSERT INTO history VALUES (?,?)').run(input.next.revision,next);db.exec('COMMIT');
        return {ok:true};
      } catch(e) {db.exec('ROLLBACK');throw e;}
    }
    requireThat((input.op==='read'&&exact(input,['op','scope','nonce'])||input.op==='read-privacy'&&exact(input,['op','scope','nonce','backup']))&&id(input.scope)&&isChallenge(input.nonce));
    db.exec('BEGIN');
    // Direct exact head read, not LIST/history entry; signer key never leaves service.
    const row=db.prepare('SELECT head,kid FROM authority WHERE id=1').get();
    const head=JSON.parse(row.head);requireThat(canonical(head)===row.head&&head.scope===input.scope);
    const history=db.prepare('SELECT revision,head FROM history ORDER BY revision DESC LIMIT 1').get();
    requireThat(history&&history.revision===head.revision&&history.head===row.head);
    const privateKey=crypto.createPrivateKey(fs.readFileSync(keyfile)),kid=keyId(crypto.createPublicKey(privateKey));
    requireThat(kid===row.kid);
    const complete=db.prepare('SELECT event FROM privacy_events ORDER BY seq').all().map(row=>JSON.parse(row.event));
    privacy.reconcile({seq:0,hash:privacy.GENESIS},head,complete);
    const signed={head,nonce:input.nonce,kid,signature:crypto.sign(null,statement(head,input.nonce,kid),privateKey).toString('base64')};
    if(input.op==='read-privacy'){
      requireThat(exact(input.backup,['seq','hash']));
      const backup=privacy.checkpoint(input.backup.seq,input.backup.hash);
      const retained=backup.seq===0?privacy.GENESIS:db.prepare('SELECT digest FROM privacy_events WHERE seq=?').get(backup.seq)?.digest;
      requireThat(retained===backup.hash&&head.privacySeq-backup.seq<=1000);
      const events=db.prepare('SELECT event FROM privacy_events WHERE seq>? AND seq<=? ORDER BY seq').all(backup.seq,head.privacySeq).map(row=>JSON.parse(row.event));
      privacy.reconcile(backup,head,events);db.exec('COMMIT');
      return {signed,events};
    }
    db.exec('COMMIT');return signed;
  } finally {db.close();}
}
if(require.main===module) {
  try {
    requireThat(process.argv.length===3&&fixture);
    const bytes=fs.readFileSync(0);requireThat(bytes.length>0&&bytes.length<=16384);
    const result=service(process.argv[2],JSON.parse(bytes.toString('utf8')));
    process.stdout.write(JSON.stringify(result));
  } catch {process.stderr.write('fixture witness refused\n');process.exitCode=1;}
}
module.exports={canonical,verify,verifyCurrent,transition,fresh,challenge};
