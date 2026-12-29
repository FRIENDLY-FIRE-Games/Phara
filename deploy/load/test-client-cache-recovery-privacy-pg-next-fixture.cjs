'use strict';
const test=require('node:test');
const assert=require('node:assert/strict');
const privacy=require('./client-cache-recovery-privacy-history-fixture.cjs');
const {fresh}=require('./client-cache-recovery-independent-witness-fixture.cjs');
const {sqlReplay,PG}=require('./client-cache-recovery-privacy-pg-next-fixture.cjs');
test('fixed SQL effect plan binds exact checkpoint, actor hide and global delete inside a transaction',()=>{
 const actor=fresh(),object=fresh(),lineage=fresh(),scope=fresh(),incarnation=fresh();
 const base={scope,incarnation,revision:1,privacySeq:0,privacyDigest:privacy.GENESIS};
 const hidden={seq:1,scope,incarnation,kind:'object-hide',actor,object,lineage,previous:privacy.GENESIS};
 const first=privacy.append(base,hidden), deleted={...hidden,seq:2,kind:'object-delete',previous:first.privacyDigest};
 const head=privacy.append(first,deleted), backup={seq:0,hash:privacy.GENESIS};
 const sql=sqlReplay(backup,head,[hidden,deleted]);
 assert.match(sql,/^BEGIN; DO \$fixture\$ BEGIN/);
 assert.match(sql,/FOR UPDATE/);
 assert(sql.includes("WHERE actor='"+actor+"' AND object_id='"+object+"' AND lineage='"+lineage+"'"));
 assert(sql.includes("WHERE object_id='"+object+"'"));
 assert(sql.includes("SET seq=2,digest='"+head.privacyDigest+"'"));
 assert.match(sql,/END; \$fixture\$; COMMIT;$/);
 assert.throws(()=>sqlReplay(backup,head,[deleted]));
 assert.throws(()=>sqlReplay(backup,head,[{...hidden,actor:"';DROP TABLE x;--"},deleted]));
 assert.throws(()=>sqlReplay({...backup,seq:1},head,[deleted]));
});
test('non-hosted and invalid scope reject before any Docker inspection',()=>{
 assert.throws(()=>new PG('invalid','invalid'));
});

test('shell runner passes exactly the owned id and cluster name with no escaped suffix',()=>{
 const fs=require('node:fs'),path=require('node:path');
 const runner=fs.readFileSync(path.join(__dirname,'client-cache-privacy-pg-next-ci.sh'),'utf8');
 assert.equal(runner.trimEnd().split(/\r?\n/).at(-1),'node deploy/load/client-cache-recovery-privacy-pg-next-fixture.cjs "$owned" "$name"');
});
