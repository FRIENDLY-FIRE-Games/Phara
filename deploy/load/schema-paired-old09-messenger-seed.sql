-- Synthetic old Messenger9 durable text and ordinary channel membership.
INSERT INTO messenger_channels(id,kind,visibility,name,creator_id) VALUES
 ('00000000-0000-4000-8000-000000000201','text','private','Fixture text',1),
 ('00000000-0000-4000-8000-000000000202','voice','private','Fixture voice',1);
INSERT INTO messenger_channel_members(channel_id,account_id,role) VALUES
 ('00000000-0000-4000-8000-000000000201',1,'creator'),
 ('00000000-0000-4000-8000-000000000201',2,'member'),
 ('00000000-0000-4000-8000-000000000202',1,'creator'),
 ('00000000-0000-4000-8000-000000000202',2,'member');
INSERT INTO messenger_channel_streams(channel_id,message_seq,event_seq) VALUES
 ('00000000-0000-4000-8000-000000000201',1,1),
 ('00000000-0000-4000-8000-000000000202',0,0);
INSERT INTO messenger_messages(id,channel_id,message_seq,author_id,client_message_id,schema_version,body_json,plain_text,request_hash)
VALUES('00000000-0000-4000-8000-000000000301','00000000-0000-4000-8000-000000000201',1,1,
 '00000000-0000-4000-8000-000000000302',1,'{"type":"fixture","text":"synthetic"}','synthetic',decode(repeat('42',32),'hex'));
INSERT INTO messenger_channel_event_log(channel_id,event_seq,event_type,message_id)
VALUES('00000000-0000-4000-8000-000000000201',1,'message.created','00000000-0000-4000-8000-000000000301');
