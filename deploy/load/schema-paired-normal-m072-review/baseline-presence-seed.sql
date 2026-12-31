-- Synthetic paired M071 measurement only, actual Presence M070 11 relations.
-- No real account, token or device. Durable and ephemeral sample in same scope.
DO $presence_seed$
DECLARE
 actor bigint;
 scope_id uuid;
 inc constant uuid:='20000000-0000-4000-8000-000000000001';
 template constant uuid:='20000000-0000-4000-8000-000000000010';
 session_id constant uuid:='20000000-0000-4000-8000-000000000020';
 lease_id constant uuid:='20000000-0000-4000-8000-000000000021';
 stamp timestamptz:=clock_timestamp();
BEGIN
 IF current_database()<>'phara' OR current_user<>'phara' OR session_user<>'phara'
 OR (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)
 IS DISTINCT FROM ARRAY(SELECT generate_series(1,71))
 OR (SELECT count(*) FROM public.phara_presence_review_epoch WHERE singleton AND phase='open')<>1
 OR (SELECT count(*) FROM public.phara_presence_review_catalog WHERE singleton AND version=1)<>1
 OR EXISTS(SELECT 1 FROM public.phara_presence_review_templates)
 OR EXISTS(SELECT 1 FROM public.phara_presence_review_choices)
 OR EXISTS(SELECT 1 FROM public.phara_presence_review_activity)
 OR EXISTS(SELECT 1 FROM public.phara_presence_review_leases)
 OR EXISTS(SELECT 1 FROM public.phara_presence_review_checkpoint)
 OR EXISTS(SELECT 1 FROM public.phara_presence_review_catalog_actions)
 OR EXISTS(SELECT 1 FROM public.phara_presence_review_connection_handles)
 OR EXISTS(SELECT 1 FROM public.phara_presence_review_direct_requests)
 OR EXISTS(SELECT 1 FROM public.phara_presence_review_direct_budget)
 THEN RAISE EXCEPTION 'synthetic Presence M071 seed context mismatch'; END IF;
 SELECT server_scope INTO STRICT scope_id FROM public.phara_platform_config WHERE singleton;
 INSERT INTO public.phara_accounts(email,activated_at,totp_secret,is_first_admin)
 VALUES('presence-m071-fixture@example.test',stamp,'',false) RETURNING id INTO actor;
 INSERT INTO public.phara_web_sessions(token_hash,account_id,expires_at,mfa_verified,platform_session_id,platform_session_epoch)
 VALUES(decode(repeat('72',32),'hex'),actor,stamp+interval '1 hour',true,session_id,7);
 UPDATE public.phara_presence_review_epoch SET incarnation=inc,phase='open' WHERE singleton;
 UPDATE public.phara_presence_review_catalog SET version=2 WHERE singleton;
 INSERT INTO public.phara_presence_review_templates(id,name,emoji,enabled,version)
 VALUES(template,'Synthetic focus','?',true,2);
 INSERT INTO public.phara_presence_review_choices(account_id,mode,label_id,version,availability_revision)
 VALUES(actor,'away',template,2,2);
 INSERT INTO public.phara_presence_review_activity(account_id,incarnation,last_activity,last_confirmed)
 VALUES(actor,inc,stamp,stamp);
 INSERT INTO public.phara_presence_review_leases(id,connection_id,account_id,incarnation,session_id,session_epoch,sequence,confirmed_at,expires_at)
 VALUES(lease_id,'20000000-0000-4000-8000-000000000022',actor,inc,session_id,7,1,stamp,stamp+interval '1 minute');
 INSERT INTO public.phara_presence_review_connection_handles(handle_hash,lease_id)
 VALUES(decode(repeat('73',32),'hex'),lease_id);
 INSERT INTO public.phara_presence_review_checkpoint(account_id,incarnation,confirmed_at)
 VALUES(actor,inc,stamp);
 INSERT INTO public.phara_presence_review_catalog_actions(challenge_hash,server_scope,incarnation,actor_id,session_hash,session_epoch,authority_revision,purpose,intent_hash,issued_at,expires_at,state)
 VALUES
 (decode(repeat('74',32),'hex'),scope_id,inc,actor,decode(repeat('72',32),'hex'),7,0,'presence.catalogue.edit.v1',decode(repeat('75',32),'hex'),stamp,stamp+interval '1 minute','prepared'),
 (decode(repeat('76',32),'hex'),scope_id,inc,actor,decode(repeat('72',32),'hex'),7,0,'presence.catalogue.edit.v1',decode(repeat('77',32),'hex'),stamp,stamp+interval '1 minute','consumed');
 INSERT INTO public.phara_presence_review_direct_requests(incarnation,request_id,viewer_id,expires_at)
 VALUES(inc,'20000000-0000-4000-8000-000000000030',actor,stamp+interval '1 minute');
 INSERT INTO public.phara_presence_review_direct_budget(incarnation,viewer_id,window_start,count)
 VALUES(inc,actor,stamp,2);
END $presence_seed$;
