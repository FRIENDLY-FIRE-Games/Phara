-- Synthetic only; held by the exact hosted runner's fixture guards.
DO $$ BEGIN
 IF (SELECT array_agg(version ORDER BY version) FROM messenger_schema_migrations) IS DISTINCT FROM ARRAY(SELECT generate_series(1,13)) OR (SELECT server_scope FROM messenger_platform_config WHERE singleton)<>'72727272-7272-4272-8272-727272727272'::uuid OR EXISTS(SELECT 1 FROM messenger_discussion_follows) THEN RAISE EXCEPTION 'fixture guard'; END IF;
END $$;
INSERT INTO messenger_messages(id,channel_id,message_seq,author_id,client_message_id,schema_version,body_json,plain_text,request_hash,thread_root_id)
 SELECT ('00000000-0000-4000-8000-00000000030'||n)::uuid,'00000000-0000-4000-8000-000000000201',n-1,CASE WHEN n=6 THEN 1 ELSE 2 END,('00000000-0000-4000-8000-00000000040'||n)::uuid,1,'{"type":"fixture","text":"synthetic discussion"}', 'synthetic discussion',decode(repeat('43',32),'hex'),CASE WHEN n=6 THEN NULL WHEN n=7 THEN '00000000-0000-4000-8000-000000000306'::uuid ELSE '00000000-0000-4000-8000-000000000301'::uuid END FROM generate_series(3,7) n;
INSERT INTO messenger_channel_event_log(channel_id,event_seq,event_type,message_id) SELECT channel_id,message_seq,'message.created',id FROM messenger_messages WHERE channel_id='00000000-0000-4000-8000-000000000201' AND message_seq BETWEEN 2 AND 6;
UPDATE messenger_channel_streams SET message_seq=6,event_seq=6 WHERE channel_id='00000000-0000-4000-8000-000000000201';
INSERT INTO messenger_discussion_follows(membership_id,channel_id,account_id,root_id)
 SELECT id,channel_id,account_id,'00000000-0000-4000-8000-000000000301' FROM messenger_channel_members WHERE channel_id='00000000-0000-4000-8000-000000000201' AND left_at IS NULL;
INSERT INTO messenger_discussion_follows(membership_id,channel_id,account_id,root_id)
 SELECT id,channel_id,account_id,'00000000-0000-4000-8000-000000000306' FROM messenger_channel_members WHERE channel_id='00000000-0000-4000-8000-000000000201' AND account_id=1 AND left_at IS NULL;
UPDATE messenger_channel_members SET left_at=clock_timestamp() WHERE channel_id='00000000-0000-4000-8000-000000000201' AND account_id=2 AND left_at IS NULL;
INSERT INTO messenger_channel_members(channel_id,account_id,role) VALUES('00000000-0000-4000-8000-000000000201',2,'member');
INSERT INTO messenger_message_hides(message_id,account_id) VALUES('00000000-0000-4000-8000-000000000305',1),('00000000-0000-4000-8000-000000000306',1);
INSERT INTO messenger_receipt_checkpoints(membership_id,channel_id,account_id,delivered,read_ranges) SELECT id,channel_id,account_id,'{[2,3)}','{[2,3)}' FROM messenger_channel_members WHERE channel_id='00000000-0000-4000-8000-000000000201' AND account_id=1 AND left_at IS NULL;
INSERT INTO messenger_receipt_ranges(membership_id,state,ranges,acknowledged_at) SELECT membership_id,state,'{[2,3)}',clock_timestamp() FROM messenger_receipt_checkpoints CROSS JOIN (VALUES('delivered'),('read')) s(state) WHERE channel_id='00000000-0000-4000-8000-000000000201' AND account_id=1;
