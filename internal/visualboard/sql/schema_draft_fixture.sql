\set ON_ERROR_STOP on
-- NOT a production migration. Run only on an empty, disposable loopback PG17
-- database called phara_visual_board_fixture_<12 lowercase hex>, port 55xxx.
SELECT current_database() ~ '^phara_visual_board_fixture_[0-9a-f]{12}$'
   AND COALESCE(inet_server_addr() IN ('127.0.0.1'::inet,'::1'::inet),false)
   AND inet_server_port() BETWEEN 55000 AND 55999
   AND to_regclass('public.phara_spaces') IS NULL
   AND to_regclass('public.phara_accounts') IS NULL
   AND NOT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname='visualboard_fixture') AS fixture_ok \gset
\if :fixture_ok
\else
    \echo 'Refusing non-disposable board fixture database'
    SELECT 1/0; -- ON_ERROR_STOP makes refusal a nonzero exit; no SQL writes.
\endif
BEGIN;
CREATE SCHEMA visualboard_fixture;
SET LOCAL search_path=visualboard_fixture,pg_catalog;
-- Minimal synthetic identity tables. No production rows or auth simulation.
CREATE TABLE phara_spaces (id bigint PRIMARY KEY);
CREATE TABLE phara_accounts (id bigint PRIMARY KEY);
INSERT INTO phara_spaces VALUES (1),(2);
INSERT INTO phara_accounts VALUES (1),(2);
\ir schema_draft.sql

INSERT INTO phara_board_policy(space_id) VALUES (1),(2);
INSERT INTO phara_visual_boards(id,space_id) VALUES
    ('10000000-0000-4000-8000-000000000001',1),
    ('10000000-0000-4000-8000-000000000002',2);

DO $$
DECLARE
    b phara_board_uuid:='10000000-0000-4000-8000-000000000001';
    other phara_board_uuid:='10000000-0000-4000-8000-000000000002';
    client phara_board_uuid:='10000000-0000-4000-8000-000000000010';
    operation phara_board_uuid:='10000000-0000-4000-8000-000000000011';
    digest bytea:=decode(repeat('ab',32),'hex');
BEGIN
    IF EXISTS (SELECT 1 FROM phara_board_policy WHERE enabled OR allow_view OR allow_comment OR allow_edit OR allow_cross_space_references) THEN
        RAISE EXCEPTION 'policy default not OFF';
    END IF;
    BEGIN
        INSERT INTO phara_visual_boards(id,space_id) VALUES ('10000000-0000-4000-8000-000000000003',1);
        RAISE EXCEPTION 'duplicate board accepted';
    EXCEPTION WHEN unique_violation THEN NULL; END;
    BEGIN
        UPDATE phara_board_policy SET allow_edit=true WHERE space_id=1;
        RAISE EXCEPTION 'edit without view accepted';
    EXCEPTION WHEN check_violation THEN NULL; END;
    BEGIN
        INSERT INTO phara_board_operations(board_id,seq,generation,actor_id,client_id,op_id,request_sha256) VALUES (b,1,1,1,client,operation,digest);
        RAISE EXCEPTION 'disabled operation accepted';
    EXCEPTION WHEN check_violation THEN NULL; END;
    IF (SELECT revision FROM phara_visual_boards WHERE id=b)<>0 THEN RAISE EXCEPTION 'disabled op advanced revision'; END IF;
END $$;

UPDATE phara_board_policy SET enabled=true,allow_view=true,allow_comment=true,allow_edit=true WHERE space_id=1;
INSERT INTO phara_board_objects(board_id,id,kind,revision,x,y,width,height,rotation) VALUES
    ('10000000-0000-4000-8000-000000000002','10000000-0000-4000-8000-000000000030','frame',1,0,0,100,100,0);
SET CONSTRAINTS phara_board_parent_same_board IMMEDIATE;
DO $$
DECLARE
    b phara_board_uuid:='10000000-0000-4000-8000-000000000001';
    foreign_parent phara_board_uuid:='10000000-0000-4000-8000-000000000030';
    object_id phara_board_uuid:='10000000-0000-4000-8000-000000000020';
    slot phara_board_uuid:='10000000-0000-4000-8000-000000000021';
    client phara_board_uuid:='10000000-0000-4000-8000-000000000010';
    operation phara_board_uuid:='10000000-0000-4000-8000-000000000011';
    next_operation phara_board_uuid:='10000000-0000-4000-8000-000000000012';
    digest bytea:=decode(repeat('ab',32),'hex');
BEGIN
    BEGIN
        INSERT INTO phara_board_objects(board_id,id,parent_id,kind,revision,x,y,width,height,rotation) VALUES(b,object_id,foreign_parent,'sticky',1,0,0,100,100,0);
        RAISE EXCEPTION 'other-board parent accepted';
    EXCEPTION WHEN foreign_key_violation THEN NULL; END;
    BEGIN
        INSERT INTO phara_board_objects(board_id,id,kind,revision,x,y,width,height,rotation) VALUES(b,object_id,'sticky',1,'NaN'::float8,0,100,100,0);
        RAISE EXCEPTION 'NaN accepted';
    EXCEPTION WHEN check_violation THEN NULL; END;
    -- Equivalent to the future atomic structural transaction after ACL/domain validation.
    INSERT INTO phara_board_operations(board_id,seq,generation,actor_id,client_id,op_id,request_sha256) VALUES(b,1,1,1,client,operation,digest);
    INSERT INTO phara_board_objects(board_id,id,kind,revision,x,y,width,height,rotation,reference_slot) VALUES(b,object_id,'reference',1,0,0,100,100,0,slot);
    INSERT INTO phara_board_references VALUES(b,object_id,slot,'task',99,999);
    INSERT INTO phara_board_operation_targets VALUES(b,1,1,object_id,1,'created');
    IF (SELECT revision FROM phara_visual_boards WHERE id=b)<>1 THEN RAISE EXCEPTION 'sequence did not advance'; END IF;
    BEGIN
        INSERT INTO phara_board_references VALUES(b,object_id,'10000000-0000-4000-8000-000000000022','task',99,999);
        RAISE EXCEPTION 'different reference slot accepted';
    EXCEPTION WHEN foreign_key_violation THEN NULL; END;
    BEGIN
        INSERT INTO phara_board_operations(board_id,seq,generation,actor_id,client_id,op_id,request_sha256) VALUES(b,3,1,1,client,next_operation,digest);
        RAISE EXCEPTION 'sequence gap accepted';
    EXCEPTION WHEN check_violation THEN NULL; END;
    BEGIN
        INSERT INTO phara_board_operations(board_id,seq,generation,actor_id,client_id,op_id,request_sha256) VALUES(b,2,2,1,client,next_operation,digest);
        RAISE EXCEPTION 'future generation accepted';
    EXCEPTION WHEN check_violation THEN NULL; END;
    BEGIN
        INSERT INTO phara_board_operations(board_id,seq,generation,actor_id,client_id,op_id,request_sha256) VALUES(b,2,1,1,client,operation,decode(repeat('cd',32),'hex'));
        RAISE EXCEPTION 'duplicate operation key accepted';
    EXCEPTION WHEN unique_violation THEN NULL; END;
    IF (SELECT revision FROM phara_visual_boards WHERE id=b)<>1 THEN RAISE EXCEPTION 'failed op advanced sequence'; END IF;
    IF (SELECT request_sha256 FROM phara_board_operations WHERE board_id=b AND generation=1 AND actor_id=1 AND op_id=operation)<>digest THEN RAISE EXCEPTION 'original receipt diverged'; END IF;
    -- Distinct actor can use its own op ID. Failure during target write must
    -- roll back BOTH sequence and header (including duplicate-key trigger effects).
    BEGIN
        INSERT INTO phara_board_operations(board_id,seq,generation,actor_id,client_id,op_id,request_sha256) VALUES(b,2,1,2,client,operation,digest);
        INSERT INTO phara_board_operation_targets VALUES(b,2,201,object_id,2,'updated');
        RAISE EXCEPTION 'target bound ignored';
    EXCEPTION WHEN check_violation THEN NULL; END;
    IF (SELECT revision FROM phara_visual_boards WHERE id=b)<>1 OR EXISTS(SELECT 1 FROM phara_board_operations WHERE board_id=b AND seq=2) THEN RAISE EXCEPTION 'partial operation retained'; END IF;
    INSERT INTO phara_board_operations(board_id,seq,generation,actor_id,client_id,op_id,request_sha256) VALUES(b,2,1,2,client,operation,digest);
    UPDATE phara_board_objects SET revision=2 WHERE board_id=b AND id=object_id;
    INSERT INTO phara_board_operation_targets VALUES(b,2,1,object_id,2,'updated');
END $$;
-- Force pending deferred receipt checks, then demonstrate the missing-target
-- check independently. No production commit: all fixture work rolls back.
SET CONSTRAINTS phara_board_require_receipt_targets IMMEDIATE;
SET CONSTRAINTS phara_board_require_receipt_targets DEFERRED;
DO $$
DECLARE
    b phara_board_uuid:='10000000-0000-4000-8000-000000000001';
    object_id phara_board_uuid:='10000000-0000-4000-8000-000000000020';
    client phara_board_uuid:='10000000-0000-4000-8000-000000000010';
    operation phara_board_uuid:='10000000-0000-4000-8000-000000000013';
    digest bytea:=decode(repeat('ab',32),'hex');
BEGIN
    BEGIN
        INSERT INTO phara_board_operations(board_id,seq,generation,actor_id,client_id,op_id,request_sha256) VALUES(b,3,1,1,client,operation,digest);
        SET CONSTRAINTS phara_board_require_receipt_targets IMMEDIATE;
        RAISE EXCEPTION 'empty receipt accepted';
    EXCEPTION WHEN check_violation THEN NULL; END;
    IF (SELECT revision FROM phara_visual_boards WHERE id=b)<>2 OR EXISTS(SELECT 1 FROM phara_board_operations WHERE board_id=b AND seq=3) THEN RAISE EXCEPTION 'empty receipt advanced sequence'; END IF;
    -- Emulate future authorized generation change, NOT a reset implementation.
    UPDATE phara_visual_boards SET generation=generation+1 WHERE id=b;
    BEGIN
        INSERT INTO phara_board_operations(board_id,seq,generation,actor_id,client_id,op_id,request_sha256) VALUES(b,3,1,1,client,operation,digest);
        RAISE EXCEPTION 'old generation accepted';
    EXCEPTION WHEN check_violation THEN NULL; END;
    INSERT INTO phara_board_operations(board_id,seq,generation,actor_id,client_id,op_id,request_sha256) VALUES(b,3,2,1,client,operation,digest);
    UPDATE phara_board_objects SET revision=3 WHERE board_id=b AND id=object_id;
    INSERT INTO phara_board_operation_targets VALUES(b,3,1,object_id,3,'updated');
    IF (SELECT revision FROM phara_visual_boards WHERE id=b)<>3 OR (SELECT count(*) FROM phara_board_operations WHERE board_id=b)<>3 THEN RAISE EXCEPTION 'wrong final sequence/receipt count'; END IF;
END $$;
SET CONSTRAINTS ALL IMMEDIATE;
ROLLBACK;
\echo 'visual board isolated SQL draft fixture PASS'
