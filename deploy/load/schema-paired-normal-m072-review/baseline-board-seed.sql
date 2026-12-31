-- Synthetic paired measurement only, adapted from the previously proved Board
-- pilot recovery seed. Dynamic account/space/document IDs avoid old69 collisions.
-- Exact fixed Board IDs and all fourteen durable tables. No real data/media.
DO $board_seed$
DECLARE
 actor bigint; reader bigint; enabled_space bigint; disabled_space bigint; doc bigint;
 fixture_board constant uuid:='10000000-0000-4000-8000-000000000001';
 disabled_id constant uuid:='10000000-0000-4000-8000-000000000002';
BEGIN
 IF current_database()<>'phara' OR current_user<>'phara' OR session_user<>'phara'
 OR (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)
 IS DISTINCT FROM ARRAY(SELECT generate_series(1,71))
 OR EXISTS(SELECT 1 FROM public.phara_board_policy)
 OR EXISTS(SELECT 1 FROM public.phara_visual_boards)
 OR (SELECT count(*) FROM public.phara_board_runtime_authority WHERE singleton AND epoch=0)<>1
 THEN RAISE EXCEPTION 'synthetic Board M071 seed context mismatch'; END IF;
 INSERT INTO public.phara_accounts(email,activated_at,totp_secret,is_first_admin)
 VALUES('board-m071-fixture@example.test',now(),'',false) RETURNING id INTO actor;
 INSERT INTO public.phara_accounts(email,activated_at,totp_secret,is_first_admin)
 VALUES('board-m071-reader@example.test',now(),'',false) RETURNING id INTO reader;
 INSERT INTO public.phara_spaces(name,owner_id) VALUES('Synthetic Board M071',actor) RETURNING id INTO enabled_space;
 INSERT INTO public.phara_spaces(name,owner_id) VALUES('Disabled Board M071',actor) RETURNING id INTO disabled_space;
 INSERT INTO public.phara_documents(space_id,version) VALUES(enabled_space,1) RETURNING id INTO doc;
 INSERT INTO public.phara_document_versions(document_id,version,title,body,author_id)
 VALUES(doc,1,'Synthetic Board M071 source','{"type":"doc","content":[{"type":"paragraph"}]}'::jsonb,actor);
 INSERT INTO public.phara_board_policy(space_id) VALUES(enabled_space),(disabled_space);
 IF EXISTS(SELECT 1 FROM public.phara_board_policy WHERE enabled OR allow_view OR allow_comment OR allow_edit OR allow_cross_space_references)
 THEN RAISE EXCEPTION 'Board policy default not OFF'; END IF;
 UPDATE public.phara_board_policy SET revision=2,enabled=true,allow_view=true,allow_comment=true,allow_edit=true WHERE space_id=enabled_space;
 INSERT INTO public.phara_board_policy_history(space_id,revision,actor_id,previous_revision,previous_enabled,previous_view,previous_comment,previous_edit,enabled,allow_view,allow_comment,allow_edit,allow_cross_space_references)
 VALUES(enabled_space,2,actor,1,false,false,false,false,true,true,true,true,false);
 INSERT INTO public.phara_visual_boards(id,space_id) VALUES(fixture_board,enabled_space),(disabled_id,disabled_space);
 UPDATE public.phara_board_runtime_authority SET epoch=1 WHERE singleton;
 PERFORM set_config('phara.board_runtime_epoch','1',true);
 INSERT INTO public.phara_board_operations(board_id,seq,generation,actor_id,client_id,op_id,request_sha256)
 VALUES(fixture_board,1,1,actor,'10000000-0000-4000-8000-000000000010','10000000-0000-4000-8000-000000000011',decode(repeat('ab',32),'hex'));
 INSERT INTO public.phara_board_objects(board_id,id,kind,revision,x,y,width,height,rotation) VALUES
 (fixture_board,'10000000-0000-4000-8000-000000000020','frame',1,0,0,300,200,0),
 (fixture_board,'10000000-0000-4000-8000-000000000021','sticky',1,20,20,80,60,0),
 (fixture_board,'10000000-0000-4000-8000-000000000022','shape',1,400,0,80,60,0);
 INSERT INTO public.phara_board_objects(board_id,id,kind,revision,x,y,width,height,rotation,reference_slot)
 VALUES(fixture_board,'10000000-0000-4000-8000-000000000023','reference',1,0,300,100,60,0,'10000000-0000-4000-8000-000000000024');
 INSERT INTO public.phara_board_references(board_id,object_id,slot,source_kind,source_space_id,target_id)
 VALUES(fixture_board,'10000000-0000-4000-8000-000000000023','10000000-0000-4000-8000-000000000024','document',enabled_space,doc);
 INSERT INTO public.phara_board_labels(board_id,object_id,label,color)
 VALUES(fixture_board,'10000000-0000-4000-8000-000000000021','Synthetic literal <img> & CAS','sand');
 INSERT INTO public.phara_board_lines(board_id,id,revision,color,arrow,from_object,from_side,to_object,to_side)
 VALUES(fixture_board,'10000000-0000-4000-8000-000000000025',1,'slate',true,
 '10000000-0000-4000-8000-000000000020','right','10000000-0000-4000-8000-000000000021','left');
 INSERT INTO public.phara_board_operation_targets(board_id,seq,position,object_id,object_revision,action)
 SELECT fixture_board,1,row_number() OVER(ORDER BY o.id),o.id,o.revision,'created'
 FROM public.phara_board_objects o WHERE o.board_id=fixture_board;
 INSERT INTO public.phara_board_operation_targets(board_id,seq,position,object_id,object_revision,action)
 VALUES(fixture_board,1,5,'10000000-0000-4000-8000-000000000025',1,'created');
 INSERT INTO public.phara_board_operations(board_id,seq,generation,actor_id,client_id,op_id,request_sha256)
 VALUES(fixture_board,2,1,actor,'10000000-0000-4000-8000-000000000010','10000000-0000-4000-8000-000000000012',decode(repeat('cd',32),'hex'));
 UPDATE public.phara_board_objects o SET deleted_at=now(),revision=2
 WHERE o.board_id=fixture_board AND o.id='10000000-0000-4000-8000-000000000022';
 INSERT INTO public.phara_board_operation_targets(board_id,seq,position,object_id,object_revision,action)
 VALUES(fixture_board,2,1,'10000000-0000-4000-8000-000000000022',2,'deleted');
 INSERT INTO public.phara_board_comment_state(board_id,generation,seq) VALUES(fixture_board,1,1);
 INSERT INTO public.phara_board_comment_threads(board_id,generation,id,creator_id,object_id,revision)
 VALUES(fixture_board,1,'10000000-0000-4000-8000-000000000030',reader,'10000000-0000-4000-8000-000000000021',1);
 INSERT INTO public.phara_board_comment_commands(board_id,generation,seq,actor_id,op_id,digest,thread_id,thread_revision,action)
 VALUES(fixture_board,1,1,reader,'10000000-0000-4000-8000-000000000031',decode(repeat('ef',32),'hex'),'10000000-0000-4000-8000-000000000030',1,'create');
 INSERT INTO public.phara_board_comment_messages(board_id,generation,thread_id,seq,actor_id,body)
 VALUES(fixture_board,1,'10000000-0000-4000-8000-000000000030',1,reader,'Synthetic comment');
END $board_seed$;
