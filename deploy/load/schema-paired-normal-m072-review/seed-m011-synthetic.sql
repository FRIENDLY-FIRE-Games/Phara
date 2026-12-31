-- Only guarded hosted disposable Messenger11 after independently restored M010 pair.
DO $$ BEGIN
 IF current_database()<>'messenger' OR current_user<>'phara_messenger' OR session_user<>current_user
 OR (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations) IS DISTINCT FROM ARRAY(SELECT generate_series(1,11))
 OR NOT EXISTS(SELECT 1 FROM public.messenger_platform_config WHERE singleton AND server_scope='72727272-7272-4272-8272-727272727272')
 OR NOT EXISTS(SELECT 1 FROM public.messenger_draft_quiet_fence_context WHERE singleton AND phase='unknown' AND incarnation<>'72727272-7272-4272-8272-727272727287')
 OR EXISTS(SELECT 1 FROM public.messenger_channel_personal_preferences) OR EXISTS(SELECT 1 FROM public.messenger_channel_info_metadata)
 THEN RAISE EXCEPTION 'exact disposable M011 seed refused'; END IF;
END $$;
INSERT INTO public.messenger_channel_personal_preferences(membership_id,version,favorite,mute_requested)
 SELECT id,3,true,false FROM public.messenger_channel_members WHERE channel_id='00000000-0000-4000-8000-000000000201' AND account_id=1 AND left_at IS NULL;
INSERT INTO public.messenger_channel_info_metadata(channel_id,kind,visibility,version,header,handle)
 VALUES('00000000-0000-4000-8000-000000000201','text','private',4,'Synthetic M011 header','synthetic_handle');
-- This is isolated fixture data only; ordinary source cannot reopen quiet or activate audio.
UPDATE public.messenger_draft_quiet_fence_context SET incarnation='72727272-7272-4272-8272-727272727288',phase='open',event_id=NULL WHERE singleton;
INSERT INTO public.messenger_draft_quiet_fence_recipient VALUES(2,1,'open',NULL);
INSERT INTO public.messenger_draft_quiet_fence_inbox(event_id,server_scope,incarnation,kind,recipient_id,generation,body_hash,deadline,drain_state)
 VALUES('72727272-7272-4272-8272-727272727294','72727272-7272-4272-8272-727272727272','72727272-7272-4272-8272-727272727288','global',0,1,decode(repeat('12',32),'hex'),clock_timestamp()+interval '60 seconds','pending');
INSERT INTO public.messenger_draft_quiet_fence_nonces VALUES('fixture-m011','72727272-7272-4272-8272-727272727300','72727272-7272-4272-8272-727272727294',decode(repeat('12',32),'hex'),clock_timestamp()+interval '60 seconds');
INSERT INTO public.messenger_draft_quiet_receiver_leases VALUES('72727272-7272-4272-8272-727272727297','72727272-7272-4272-8272-727272727298',2,'72727272-7272-4272-8272-727272727296',1,'72727272-7272-4272-8272-727272727299',clock_timestamp()+interval '60 seconds',1,1,'active');
INSERT INTO public.messenger_channel_mention_review_intent(scope,incarnation,channel_id,message_id,message_version,sender_id,recipient_id,membership_id,reasons,dispatch_id)
 SELECT '72727272-7272-4272-8272-727272727272',e.inc,m.channel_id,'00000000-0000-4000-8000-000000000301',1,1,2,m.id,1,e.dispatch
 FROM public.messenger_channel_members m CROSS JOIN (VALUES('72727272-7272-4272-8272-727272727288'::uuid,'72727272-7272-4272-8272-727272727305'::uuid),('72727272-7272-4272-8272-727272727287'::uuid,'72727272-7272-4272-8272-727272727306'::uuid)) e(inc,dispatch)
 WHERE m.channel_id='00000000-0000-4000-8000-000000000201' AND m.account_id=2;
INSERT INTO public.messenger_channel_mention_review_dispatch(dispatch_id,surface,state) VALUES('72727272-7272-4272-8272-727272727305','in-app','pending');
INSERT INTO public.messenger_channel_mention_review_dispatch(dispatch_id,surface,state,lease_id,lease_until,permit_digest,acknowledged_at)
 VALUES('72727272-7272-4272-8272-727272727306','in-app','app-accepted','72727272-7272-4272-8272-727272727307','2026-01-02T00:00:00Z',decode(repeat('13',32),'hex'),'2026-01-01T00:00:00Z');
