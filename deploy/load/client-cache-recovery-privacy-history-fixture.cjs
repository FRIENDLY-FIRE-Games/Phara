'use strict';
// Fixture only. No user payload, actual event ingestion, production data or runtime import.
const crypto=require('node:crypto');
const GENESIS=crypto.createHash('sha256').update('phara-private-privacy-history-fixture-v1').digest('hex');
const fields=['seq','scope','incarnation','kind','actor','object','lineage','previous'];
const kinds=['session-revoke','account-change','server-change','membership-rejoin','object-hide','object-delete','attachment-delete','acl-revoke','expiry'];
const id=v=>typeof v==='string'&&/^[0-9a-f]{32}$/.test(v)&&!/^0+$/.test(v);
const digest=v=>typeof v==='string'&&/^[0-9a-f]{64}$/.test(v);
const requireThat=v=>{if(!v)throw Error('privacy history unavailable');};
const exact=(v,keys)=>v&&Object.getPrototypeOf(v)===Object.prototype&&Object.keys(v).sort().join(',')===[...keys].sort().join(',');
function canonicalEvent(e){
  requireThat(exact(e,fields)&&Number.isSafeInteger(e.seq)&&e.seq>=1&&[e.scope,e.incarnation,e.actor,e.object,e.lineage].every(id)&&kinds.includes(e.kind)&&digest(e.previous));
  return JSON.stringify(Object.fromEntries(fields.map(k=>[k,e[k]])));
}
const eventHash=e=>crypto.createHash('sha256').update(JSON.stringify(['phara-privacy-event-fixture-v1',canonicalEvent(e)])).digest('hex');
function checkpoint(seq,hash){requireThat(Number.isSafeInteger(seq)&&seq>=0&&digest(hash)&&(seq!==0||hash===GENESIS));return {seq,hash};}
function append(head,event){
  const before=checkpoint(head.privacySeq,head.privacyDigest);
  canonicalEvent(event);
  requireThat(before.seq<1000&&event.scope===head.scope&&event.incarnation===head.incarnation&&event.seq===before.seq+1&&event.previous===before.hash);
  return {...head,revision:head.revision+1,privacySeq:event.seq,privacyDigest:eventHash(event)};
}
function reconcile(backup,head,events) {
  const b=checkpoint(backup.seq,backup.hash),end=checkpoint(head.privacySeq,head.privacyDigest);
  requireThat(Array.isArray(events)&&events.length<=1000&&end.seq>=b.seq&&events.length===end.seq-b.seq);
  let current=b;
  for(const event of events){
    canonicalEvent(event);requireThat(event.scope===head.scope&&event.incarnation===head.incarnation&&event.seq===current.seq+1&&event.previous===current.hash);
    current=checkpoint(event.seq,eventHash(event));
  }
  requireThat(current.seq===end.seq&&current.hash===end.hash);
  return current;
}
// Synthetic deny ledger: no event can grant access or recreate content. Actor-wide changes
// invalidate every old lineage; narrower events deny only exact actor/object/lineage.
function applyDeny(db,events,backup,head) {
  const end=reconcile(backup,head,events);
  db.exec('BEGIN IMMEDIATE');
  try {
    const row=db.prepare('SELECT seq,hash FROM privacy_checkpoint WHERE id=1').get();
    requireThat(row&&row.seq===backup.seq&&row.hash===backup.hash);
    for(const e of events) {
      if(['session-revoke','account-change','server-change'].includes(e.kind))
        db.prepare('UPDATE private_visibility SET allowed=0 WHERE actor=?').run(e.actor);
      else if(['object-delete','attachment-delete'].includes(e.kind))
        db.prepare('UPDATE private_visibility SET allowed=0 WHERE object=?').run(e.object);
      else if(e.kind==='membership-rejoin')
        db.prepare('UPDATE private_visibility SET allowed=0 WHERE actor=? AND lineage=?').run(e.actor,e.lineage);
      else
        db.prepare('UPDATE private_visibility SET allowed=0 WHERE actor=? AND object=? AND lineage=?').run(e.actor,e.object,e.lineage);
    }
    requireThat(db.prepare('UPDATE privacy_checkpoint SET seq=?,hash=? WHERE id=1 AND seq=? AND hash=?').run(end.seq,end.hash,backup.seq,backup.hash).changes===1);
    db.exec('COMMIT');return end;
  }catch(e){db.exec('ROLLBACK');throw e;}
}
module.exports={GENESIS,checkpoint,canonicalEvent,eventHash,append,reconcile,applyDeny};
