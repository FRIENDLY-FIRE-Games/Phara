-- Synthetic stable workspace seed for paired old69 recovery, no real data.
INSERT INTO phara_accounts(email,activated_at) VALUES('editor@example.test',now());
INSERT INTO phara_spaces(name,owner_id) VALUES('Synthetic',1);
INSERT INTO phara_navigation_preferences(account_id,visible_tabs,recent_spaces) VALUES(1,ARRAY['overview','documents','tasks'],ARRAY[1]::bigint[]);
INSERT INTO phara_folders(space_id,name) VALUES(1,'Folder');
INSERT INTO phara_documents(space_id,folder_id,version) VALUES(1,1,1),(1,1,1);
INSERT INTO phara_document_versions(document_id,version,title,body,author_id) VALUES(1,1,'Alpha','{}',1),(2,1,'Zeta','{}',1);
INSERT INTO phara_task_spaces(space_id,code,last_number,restrict_transitions) VALUES(1,'FIX',2,false);
INSERT INTO phara_task_statuses(space_id,name,position,is_start,is_completed) VALUES(1,'Todo',1,true,false),(1,'Doing',2,false,false);
INSERT INTO phara_tasks(space_id,number,status_id,title,version,author_id) VALUES(1,1,1,'One',1,1),(1,2,1,'Two',1,1);
INSERT INTO phara_task_versions(task_id,version,title,status_id,status,author_id,created_at) SELECT t.id,t.version,t.title,t.status_id,s.name,t.author_id,now() FROM phara_tasks t JOIN phara_task_statuses s ON s.space_id=t.space_id AND s.id=t.status_id;
-- Exact synthetic history, no real credentials or peer addresses.
INSERT INTO phara_accounts(email,activated_at) VALUES('voice-review@example.test',now());
UPDATE phara_platform_config SET capture_enabled=true;
INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified,platform_session_id,platform_session_epoch) VALUES(decode(repeat('51',32),'hex'),(SELECT id FROM phara_accounts WHERE email='voice-review@example.test'),clock_timestamp()+interval '1 hour',true,'00000000-0000-4000-8000-000000005100',7);
INSERT INTO phara_draft_voice_canary_owner_actions(permit_id,challenge_hash,server_scope,actor_id,session_hash,session_epoch,authority_revision,purpose,intent_hash,channel_id,account_a,account_b,manifest_sha256,membership_sha256,maintenance_sha256,start_unix,end_unix,issued_at,expires_at,approved_at,claim_nonce_sha256,claimed_at,claim_lease_until,observer_sha256,state)
SELECT ('00000000-0000-4000-8000-00000000000'||i)::uuid,sha256(convert_to('challenge'||i,'UTF8')),CASE WHEN i=1 THEN (SELECT server_scope FROM phara_platform_config WHERE singleton) ELSE ('00000000-0000-4000-8000-00000000010'||i)::uuid END,(SELECT id FROM phara_accounts WHERE email='voice-review@example.test'),decode(repeat('51',32),'hex'),7,0,'phara.messenger.voice-canary-approve.v1',sha256(convert_to('intent'||i,'UTF8')),'00000000-0000-4000-8000-000000005101',1,2,repeat('a',64),repeat('b',64),repeat('c',64),extract(epoch from t)::bigint,extract(epoch from t)::bigint+3600,t-interval '60 seconds',t+interval '60 seconds',CASE WHEN i IN(2,3) THEN t-interval '1 second' END,CASE WHEN i=3 THEN repeat('d',64) END,CASE WHEN i=3 THEN t+interval '1 second' END,CASE WHEN i=3 THEN t+interval '30 seconds' END,CASE WHEN i=3 THEN repeat('e',64) END,CASE i WHEN 1 THEN 'prepared' WHEN 2 THEN 'approved' WHEN 3 THEN 'claimed' WHEN 4 THEN 'revoked' ELSE 'expired' END FROM generate_series(1,5) i CROSS JOIN (SELECT date_trunc('second',clock_timestamp()) t) x;
INSERT INTO phara_draft_voice_supervised_device_diagnostics(permit_id,challenge_sha256,instance_nonce_sha256,challenge_nonce,device_key_sha256,issued_unix,expires_unix,consumed_unix,evidence_sha256)
SELECT permit_id,repeat('1',64),repeat('2',64),repeat('3',64),repeat('4',64),start_unix,start_unix+60,start_unix+1,repeat('5',64) FROM phara_draft_voice_canary_owner_actions WHERE state='claimed';
INSERT INTO phara_draft_voice_runtime_bindings(permit_id,server_scope,intent_sha256,manifest_sha256,instance_nonce_sha256,runtime_public_key,runtime_key_sha256,authority_ipv4,runtime_ipv4,authority_cert_sha256,runtime_cert_sha256,issued_unix,expires_unix)
SELECT permit_id,server_scope,encode(intent_hash,'hex'),manifest_sha256,repeat('2',64),decode(repeat('66',32),'hex'),encode(sha256(decode(repeat('66',32),'hex')),'hex'),'192.0.2.1/32','192.0.2.2/32',repeat('8',64),repeat('9',64),start_unix,start_unix+3600 FROM phara_draft_voice_canary_owner_actions WHERE state='claimed';
