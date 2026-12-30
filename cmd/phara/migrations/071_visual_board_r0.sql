-- PROPOSED M071 BOARD R0 ONLY. Not embedded, not registered, do not execute.
-- Root grouped managed transition after exact reviewed Presence M070.
-- Caller will own the outer quiesced approved migration transaction.
-- No ledger insertion here; combined managed migration appends exact M071 only
-- after predecessor, catalog, ACL and recovery admission assertions.
SET LOCAL search_path=public,pg_catalog;
DO $board_m071_pre$
DECLARE
    owner_oid oid;
    names constant text[] := ARRAY[
      'phara_presence_review_epoch','phara_presence_review_catalog','phara_presence_review_templates',
      'phara_presence_review_choices','phara_presence_review_activity','phara_presence_review_leases',
      'phara_presence_review_checkpoint','phara_presence_review_catalog_actions',
      'phara_presence_review_connection_handles','phara_presence_review_direct_requests',
      'phara_presence_review_direct_budget'];
BEGIN
    SELECT oid INTO owner_oid FROM pg_catalog.pg_roles WHERE rolname=current_user AND NOT rolsuper
      AND NOT rolcreaterole AND NOT rolcreatedb AND NOT rolreplication AND NOT rolbypassrls;
    IF current_schema()<>'public' OR replace(current_setting('search_path'),' ','')<>'public,pg_catalog'
        OR current_user<>session_user OR owner_oid IS NULL
        OR NOT EXISTS(SELECT 1 FROM pg_catalog.pg_database WHERE datname=current_database() AND datdba=owner_oid)
        OR (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)
            IS DISTINCT FROM ARRAY(SELECT generate_series(1,70)) THEN
        RAISE EXCEPTION 'Board M071 requires exact managed public schema70 owner';
    END IF;
    -- Independent grouped predecessor catalog/ACL fingerprint verification is
    -- required before this SQL; this guard additionally rejects missing/foreign
    -- Presence tables, persistence/owner/ACL drift and Board namespace collision.
    IF (SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
        WHERE n.nspname='public' AND c.relname=ANY(names) AND c.relkind='r') <> cardinality(names)
       OR EXISTS(SELECT 1 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
        WHERE left(c.relname,length('phara_presence_review_'))='phara_presence_review_'
          AND c.relkind='r' AND (n.nspname<>'public' OR NOT(c.relname=ANY(names))))
       OR EXISTS(SELECT 1 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
        WHERE n.nspname='public' AND c.relname=ANY(names)
          AND (c.relkind<>'r' OR c.relowner<>owner_oid OR c.relrowsecurity OR c.relforcerowsecurity OR c.relispartition
           OR c.relpersistence<>CASE WHEN c.relname IN ('phara_presence_review_activity','phara_presence_review_leases',
              'phara_presence_review_connection_handles') THEN 'u'::"char" ELSE 'p'::"char" END
           OR EXISTS(SELECT 1 FROM aclexplode(coalesce(c.relacl,acldefault('r',c.relowner))) a
                     WHERE a.grantee<>owner_oid OR a.grantor<>owner_oid)
           OR EXISTS(SELECT 1 FROM pg_catalog.pg_attribute a CROSS JOIN LATERAL aclexplode(a.attacl) acl
                     WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped
                       AND (acl.grantee<>owner_oid OR acl.grantor<>owner_oid)))) THEN
        RAISE EXCEPTION 'Board M071 predecessor Presence private relation mismatch';
    END IF;
    IF EXISTS(SELECT 1 FROM pg_catalog.pg_class c WHERE left(c.relname,length('phara_board_'))='phara_board_'
                  OR c.relname='phara_visual_boards' OR left(c.relname,length('phara_visual_boards_'))='phara_visual_boards_')
       OR EXISTS(SELECT 1 FROM pg_catalog.pg_type t WHERE left(t.typname,length('phara_board_'))='phara_board_'
                  OR t.typname='phara_visual_boards')
       OR EXISTS(SELECT 1 FROM pg_catalog.pg_proc p WHERE left(p.proname,length('phara_board_'))='phara_board_')
       OR EXISTS(SELECT 1 FROM pg_catalog.pg_trigger t WHERE left(t.tgname,length('phara_board_'))='phara_board_') THEN
        RAISE EXCEPTION 'Board M071 unexpected existing Board namespace';
    END IF;
    IF EXISTS(SELECT 1 FROM pg_catalog.pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a
                WHERE d.defaclrole=owner_oid AND d.defaclobjtype='r'
                 AND d.defaclnamespace IN(0,(SELECT oid FROM pg_catalog.pg_namespace WHERE nspname='public'))
                 AND (a.grantee<>owner_oid OR a.grantor<>owner_oid)) THEN
        RAISE EXCEPTION 'Board M071 foreign default table ACL';
    END IF;
END $board_m071_pre$;
-- BEGIN EXACT REVIEW INPUT schema_draft.sql blob=2f1d553cd7adf2f304fdccd5ccde8051d238be8c1f01d7ce5e8ee1e3af98bc7b sha256(LF)=8110c45a36b9fb4598e7a170ae4736bb16626d94b939dee3e6fbed9a4c9a9771
-- DRAFT ONLY. Not embedded by cmd/phara/migrate.go, no schema version insert.
-- Review and test in a disposable synthetic schema before any workspace migration.
-- Adapt fixed search_path to the reviewed production schema if promoted.
CREATE DOMAIN phara_board_uuid AS uuid
    CHECK (VALUE <> '00000000-0000-0000-0000-000000000000'::uuid);

CREATE TABLE phara_board_policy (
    space_id bigint PRIMARY KEY REFERENCES phara_spaces(id),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    enabled boolean NOT NULL DEFAULT false,
    allow_view boolean NOT NULL DEFAULT false,
    allow_comment boolean NOT NULL DEFAULT false,
    allow_edit boolean NOT NULL DEFAULT false,
    allow_cross_space_references boolean NOT NULL DEFAULT false,
    CHECK (allow_view OR NOT (allow_comment OR allow_edit))
);

CREATE TABLE phara_visual_boards (
    id phara_board_uuid PRIMARY KEY,
    space_id bigint NOT NULL UNIQUE REFERENCES phara_board_policy(space_id),
    schema_version integer NOT NULL DEFAULT 1 CHECK (schema_version = 1),
    generation bigint NOT NULL DEFAULT 1 CHECK (generation > 0),
    revision bigint NOT NULL DEFAULT 0 CHECK (revision >= 0)
);

-- Local structural model only: rich text, edges, assets and canonical event
-- projection are later stages. Keep tombstones until reviewed compaction.
CREATE TABLE phara_board_objects (
    board_id phara_board_uuid NOT NULL REFERENCES phara_visual_boards(id),
    id phara_board_uuid NOT NULL,
    parent_id phara_board_uuid,
    kind text NOT NULL CHECK (kind IN ('frame','group','sticky','text','shape','connector','stroke','media','reference','mind-map','table','kanban','timeline')),
    revision bigint NOT NULL CHECK (revision > 0),
    x double precision NOT NULL CHECK (x BETWEEN -10000000 AND 10000000),
    y double precision NOT NULL CHECK (y BETWEEN -10000000 AND 10000000),
    width double precision NOT NULL CHECK (width > 0 AND width <= 10000000),
    height double precision NOT NULL CHECK (height > 0 AND height <= 10000000),
    rotation double precision NOT NULL CHECK (rotation BETWEEN -360 AND 360),
    reference_slot phara_board_uuid,
    deleted_at timestamptz,
    PRIMARY KEY (board_id,id),
    UNIQUE (board_id,reference_slot),
    UNIQUE (board_id,id,reference_slot),
    CONSTRAINT phara_board_parent_same_board FOREIGN KEY (board_id,parent_id)
        REFERENCES phara_board_objects(board_id,id) DEFERRABLE INITIALLY DEFERRED,
    CHECK (parent_id IS NULL OR parent_id <> id),
    CHECK ((kind='reference') = (reference_slot IS NOT NULL))
);
CREATE INDEX phara_board_live_parent ON phara_board_objects(board_id,parent_id,id) WHERE deleted_at IS NULL;

-- Never include this table in shared object, event, search, export, template
-- or receipt projections. No source FK: a deleted/inaccessible source must
-- resolve to a generic locked placeholder, never block source deletion.
CREATE TABLE phara_board_references (
    board_id phara_board_uuid NOT NULL,
    object_id phara_board_uuid NOT NULL,
    slot phara_board_uuid NOT NULL,
    source_kind text NOT NULL CHECK (source_kind IN ('task','document')),
    source_space_id bigint NOT NULL CHECK (source_space_id > 0),
    target_id bigint NOT NULL CHECK (target_id > 0),
    PRIMARY KEY (board_id,slot),
    FOREIGN KEY (board_id,object_id,slot) REFERENCES phara_board_objects(board_id,id,reference_slot)
);
REVOKE ALL ON phara_board_references FROM PUBLIC;

-- The operation row is the durable idempotency receipt header. The accepted
-- result is the ordered typed target rows below. No arbitrary JSON or source
-- IDs/fields in receipts. Keep receipts until reviewed retry-retention and
-- compaction rules exist; currently no pruning path is designed or enabled.
CREATE TABLE phara_board_operations (
    board_id phara_board_uuid NOT NULL REFERENCES phara_visual_boards(id),
    seq bigint NOT NULL CHECK (seq > 0),
    generation bigint NOT NULL CHECK (generation > 0),
    actor_id bigint NOT NULL REFERENCES phara_accounts(id),
    client_id phara_board_uuid NOT NULL,
    op_id phara_board_uuid NOT NULL,
    request_sha256 bytea NOT NULL CHECK (octet_length(request_sha256)=32 AND request_sha256<>decode(repeat('00',32),'hex')),
    accepted_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (board_id,seq),
    UNIQUE (board_id,generation,actor_id,op_id)
);

CREATE TABLE phara_board_operation_targets (
    board_id phara_board_uuid NOT NULL,
    seq bigint NOT NULL,
    position integer NOT NULL CHECK (position BETWEEN 1 AND 200),
    object_id phara_board_uuid NOT NULL,
    object_revision bigint NOT NULL CHECK (object_revision > 0),
    action text NOT NULL CHECK (action IN ('created','updated','deleted')),
    PRIMARY KEY (board_id,seq,position),
    UNIQUE (board_id,seq,object_id),
    FOREIGN KEY (board_id,seq) REFERENCES phara_board_operations(board_id,seq)
);

-- Database-level ordering defense. The authorized application transaction
-- has already locked workspace membership/policy and the board, validated
-- current permission, complete live hierarchy, expected object versions and
-- canonical request digest. This trigger is not an authorization mechanism.
-- The board sequence advances only on a successful operation INSERT and
-- rolls back with the typed results/object changes if the transaction fails.
CREATE FUNCTION phara_board_claim_sequence() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE
    allowed boolean;
    current_generation bigint;
    current_revision bigint;
BEGIN
    SELECT p.enabled AND p.allow_view AND p.allow_edit INTO allowed
      FROM phara_visual_boards b JOIN phara_board_policy p ON p.space_id=b.space_id
     WHERE b.id=NEW.board_id FOR SHARE OF p;
    IF NOT FOUND OR NOT allowed THEN
        RAISE EXCEPTION USING ERRCODE='23514', MESSAGE='board policy disabled';
    END IF;
    SELECT generation,revision INTO current_generation,current_revision
      FROM phara_visual_boards WHERE id=NEW.board_id FOR UPDATE;
    IF NOT FOUND OR NEW.generation<>current_generation OR current_revision=9223372036854775807 THEN
        RAISE EXCEPTION USING ERRCODE='23514', MESSAGE='board generation invalid';
    END IF;
    IF NEW.seq<>current_revision+1 THEN
        RAISE EXCEPTION USING ERRCODE='23514', MESSAGE='board sequence invalid';
    END IF;
    UPDATE phara_visual_boards SET revision=NEW.seq WHERE id=NEW.board_id;
    RETURN NEW;
END $$;
REVOKE EXECUTE ON FUNCTION phara_board_claim_sequence() FROM PUBLIC;
CREATE TRIGGER phara_board_claim_sequence BEFORE INSERT ON phara_board_operations
    FOR EACH ROW EXECUTE FUNCTION phara_board_claim_sequence();

-- A header without at least one typed accepted target is not a receipt.
-- Position and uniqueness constraints cap results at 200 distinct objects.
CREATE FUNCTION phara_board_require_receipt_targets() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM phara_board_operation_targets WHERE board_id=NEW.board_id AND seq=NEW.seq) THEN
        RAISE EXCEPTION USING ERRCODE='23514', MESSAGE='board receipt has no targets';
    END IF;
    RETURN NULL;
END $$;
REVOKE EXECUTE ON FUNCTION phara_board_require_receipt_targets() FROM PUBLIC;
CREATE CONSTRAINT TRIGGER phara_board_require_receipt_targets
    AFTER INSERT ON phara_board_operations DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION phara_board_require_receipt_targets();
-- END EXACT REVIEW INPUT schema_draft.sql

-- BEGIN EXACT REVIEW INPUT presentation_schema_draft.sql blob=c2565fdd40c8204333fbafb541fe2e310b706e6c6fee401ff521485b57f2dce3 sha256(LF)=c7a89dc6f9402c1247ba09c67ccbca51e2cb3cbcb92d263eca9156446f278ca3
-- DRAFT ONLY: additive to schema_draft.sql, NOT embedded by production
-- migrator. No schema-version registration. Synthetic PostgreSQL fixture only.
CREATE TABLE phara_board_labels (
    board_id phara_board_uuid NOT NULL,
    object_id phara_board_uuid NOT NULL,
    label text NOT NULL CHECK (char_length(label)<=500 AND octet_length(label)<=2000 AND translate(label, E'\n', '') !~ '[[:cntrl:]]'),
    color text NOT NULL CHECK (color IN ('sand','sky','mint','rose','slate')),
    PRIMARY KEY (board_id,object_id),
    FOREIGN KEY (board_id,object_id) REFERENCES phara_board_objects(board_id,id)
);
CREATE TABLE phara_board_lines (
    board_id phara_board_uuid NOT NULL REFERENCES phara_visual_boards(id),
    id phara_board_uuid NOT NULL,
    revision bigint NOT NULL CHECK (revision BETWEEN 1 AND 9007199254740991),
    color text NOT NULL CHECK (color IN ('sand','sky','mint','rose','slate')),
    arrow boolean NOT NULL,
    from_object phara_board_uuid, from_side text, from_x double precision, from_y double precision,
    to_object phara_board_uuid, to_side text, to_x double precision, to_y double precision,
    deleted_at timestamptz,
    PRIMARY KEY (board_id,id),
    FOREIGN KEY (board_id,from_object) REFERENCES phara_board_objects(board_id,id),
    FOREIGN KEY (board_id,to_object) REFERENCES phara_board_objects(board_id,id),
    CHECK ((from_object IS NOT NULL AND from_side IS NOT NULL AND from_side IN ('top','right','bottom','left') AND from_x IS NULL AND from_y IS NULL)
        OR (from_object IS NULL AND from_side IS NULL AND from_x IS NOT NULL AND from_y IS NOT NULL AND from_x BETWEEN -10000000 AND 10000000 AND from_y BETWEEN -10000000 AND 10000000)),
    CHECK ((to_object IS NOT NULL AND to_side IS NOT NULL AND to_side IN ('top','right','bottom','left') AND to_x IS NULL AND to_y IS NULL)
        OR (to_object IS NULL AND to_side IS NULL AND to_x IS NOT NULL AND to_y IS NOT NULL AND to_x BETWEEN -10000000 AND 10000000 AND to_y BETWEEN -10000000 AND 10000000)),
    CHECK (from_object IS NULL OR to_object IS NULL OR from_object<>to_object),
    CHECK (from_object IS NOT NULL OR to_object IS NOT NULL OR from_x<>to_x OR from_y<>to_y)
);
CREATE INDEX phara_board_live_lines_from ON phara_board_lines(board_id,from_object) WHERE deleted_at IS NULL;
CREATE INDEX phara_board_live_lines_to ON phara_board_lines(board_id,to_object) WHERE deleted_at IS NULL;

-- Defense in depth, NOT authorization. The repository locks board/policy and
-- validates the complete prospective live graph, versioned receipt and cap.
-- Serialize direct draft writes on the same board row as repository writes;
-- prevent ID collisions even with tombstones, and live dangling anchors.
CREATE FUNCTION phara_board_presentation_guard() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    PERFORM 1 FROM phara_visual_boards WHERE id=NEW.board_id FOR UPDATE;
    IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='board absent'; END IF;
    IF TG_TABLE_NAME='phara_board_objects' THEN
        IF TG_OP='UPDATE' THEN
            IF OLD.board_id<>NEW.board_id OR OLD.id<>NEW.id OR (OLD.deleted_at IS NOT NULL AND NEW.deleted_at IS NULL) THEN
                RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='board object identity/tombstone immutable';
            END IF;
        END IF;
        IF EXISTS(SELECT 1 FROM phara_board_lines WHERE board_id=NEW.board_id AND id=NEW.id) THEN
            RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='board entity ID collision';
        END IF;
        IF NEW.deleted_at IS NOT NULL OR NEW.kind NOT IN ('frame','sticky','text','shape') THEN
            IF EXISTS(SELECT 1 FROM phara_board_labels WHERE board_id=NEW.board_id AND object_id=NEW.id)
               OR EXISTS(SELECT 1 FROM phara_board_lines WHERE board_id=NEW.board_id AND deleted_at IS NULL AND (from_object=NEW.id OR to_object=NEW.id)) THEN
                RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='live presentation dependency';
            END IF;
        END IF;
    ELSIF TG_TABLE_NAME='phara_board_lines' THEN
        IF TG_OP='UPDATE' THEN
            IF OLD.board_id<>NEW.board_id OR OLD.id<>NEW.id OR (OLD.deleted_at IS NOT NULL AND NEW.deleted_at IS NULL) THEN
                RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='board line identity/tombstone immutable';
            END IF;
        END IF;
        IF EXISTS(SELECT 1 FROM phara_board_objects WHERE board_id=NEW.board_id AND id=NEW.id) THEN
            RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='board entity ID collision';
        END IF;
        IF NEW.deleted_at IS NULL AND (
            (NEW.from_object IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_board_objects WHERE board_id=NEW.board_id AND id=NEW.from_object AND deleted_at IS NULL AND kind IN ('frame','sticky','text','shape')))
            OR (NEW.to_object IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_board_objects WHERE board_id=NEW.board_id AND id=NEW.to_object AND deleted_at IS NULL AND kind IN ('frame','sticky','text','shape')))) THEN
            RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid live line anchor';
        END IF;
    ELSIF TG_TABLE_NAME='phara_board_labels' THEN
        IF TG_OP='UPDATE' THEN
            IF OLD.board_id<>NEW.board_id OR OLD.object_id<>NEW.object_id THEN
                RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='board label identity immutable';
            END IF;
        END IF;
        IF NOT EXISTS(SELECT 1 FROM phara_board_objects WHERE board_id=NEW.board_id AND id=NEW.object_id AND deleted_at IS NULL AND kind IN ('frame','sticky','text','shape')) THEN
            RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid live label object';
        END IF;
    ELSE RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid presentation trigger';
    END IF;
    RETURN NEW;
END $$;
REVOKE EXECUTE ON FUNCTION phara_board_presentation_guard() FROM PUBLIC;
CREATE TRIGGER phara_board_presentation_object_guard BEFORE INSERT OR UPDATE ON phara_board_objects FOR EACH ROW EXECUTE FUNCTION phara_board_presentation_guard();
CREATE TRIGGER phara_board_presentation_line_guard BEFORE INSERT OR UPDATE ON phara_board_lines FOR EACH ROW EXECUTE FUNCTION phara_board_presentation_guard();
CREATE TRIGGER phara_board_presentation_label_guard BEFORE INSERT OR UPDATE ON phara_board_labels FOR EACH ROW EXECUTE FUNCTION phara_board_presentation_guard();
-- END EXACT REVIEW INPUT presentation_schema_draft.sql

-- BEGIN EXACT REVIEW INPUT policy_history_schema_draft.sql blob=542311b51af6f9411d174e744a83c5eadf6361c96a89c0b0684dae17093aec12 sha256(LF)=24139dd5d66179af914a3607945a455629dd302257a2fccb6fca60cc7e4670a9
-- DRAFT ONLY: no deployed migration. Immutable policy transition history.
CREATE TABLE phara_board_policy_history (
 space_id bigint NOT NULL REFERENCES phara_board_policy(space_id),
 revision bigint NOT NULL CHECK(revision BETWEEN 1 AND 9007199254740991),
 actor_id bigint NOT NULL REFERENCES phara_accounts(id),
 previous_revision bigint NOT NULL CHECK(previous_revision>=0 AND previous_revision=revision-1),
 previous_enabled boolean NOT NULL,
 previous_view boolean NOT NULL,
 previous_comment boolean NOT NULL,
 previous_edit boolean NOT NULL,
 enabled boolean NOT NULL,
 allow_view boolean NOT NULL,
 allow_comment boolean NOT NULL,
 allow_edit boolean NOT NULL,
 allow_cross_space_references boolean NOT NULL,
 changed_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(space_id,revision)
);
CREATE FUNCTION phara_board_policy_history_immutable() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$ BEGIN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='board policy history immutable'; END $$;
REVOKE EXECUTE ON FUNCTION phara_board_policy_history_immutable() FROM PUBLIC;
CREATE TRIGGER phara_board_policy_history_immutable BEFORE UPDATE OR DELETE ON phara_board_policy_history FOR EACH ROW EXECUTE FUNCTION phara_board_policy_history_immutable();
-- END EXACT REVIEW INPUT policy_history_schema_draft.sql

-- BEGIN EXACT REVIEW INPUT comment_schema_draft.sql blob=2312dbab3b97dcedae00c87fb8af5eb950a4aea6c270bf22c155b713fc444202 sha256(LF)=4a5b92e1fcd8117713ad4987b1c2f1587df001583477489a79f13f85d6967eaf
-- DRAFT ONLY. Separate comment stream: no structural edit grant or sequence.
CREATE TABLE phara_board_comment_state (
 board_id phara_board_uuid NOT NULL REFERENCES phara_visual_boards(id),
 generation bigint NOT NULL CHECK (generation > 0),
 seq bigint NOT NULL DEFAULT 0 CHECK (seq BETWEEN 0 AND 20000),
 PRIMARY KEY(board_id,generation)
);
CREATE TABLE phara_board_comment_threads (
 board_id phara_board_uuid NOT NULL, generation bigint NOT NULL,
 id phara_board_uuid NOT NULL, creator_id bigint NOT NULL REFERENCES phara_accounts(id),
 object_id phara_board_uuid, x double precision, y double precision,
 revision bigint NOT NULL CHECK (revision BETWEEN 1 AND 20000),
 resolved boolean NOT NULL DEFAULT false,
 PRIMARY KEY(board_id,generation,id),
 FOREIGN KEY(board_id,generation) REFERENCES phara_board_comment_state(board_id,generation),
 FOREIGN KEY(board_id,object_id) REFERENCES phara_board_objects(board_id,id),
 CHECK ((object_id IS NOT NULL AND x IS NULL AND y IS NULL) OR
        (object_id IS NULL AND x IS NOT NULL AND y IS NOT NULL AND x BETWEEN -10000000 AND 10000000 AND y BETWEEN -10000000 AND 10000000))
);
CREATE TABLE phara_board_comment_commands (
 board_id phara_board_uuid NOT NULL, generation bigint NOT NULL, seq bigint NOT NULL CHECK (seq BETWEEN 1 AND 20000),
 actor_id bigint NOT NULL REFERENCES phara_accounts(id), op_id phara_board_uuid NOT NULL,
 digest bytea NOT NULL CHECK(octet_length(digest)=32), thread_id phara_board_uuid NOT NULL,
 thread_revision bigint NOT NULL CHECK(thread_revision BETWEEN 1 AND 20000), action text NOT NULL CHECK(action IN ('create','reply','resolve','reopen')),
 PRIMARY KEY(board_id,generation,seq), UNIQUE(board_id,generation,actor_id,op_id),
 UNIQUE(board_id,generation,seq,thread_id,actor_id),
 FOREIGN KEY(board_id,generation,thread_id) REFERENCES phara_board_comment_threads(board_id,generation,id)
);
CREATE TABLE phara_board_comment_messages (
 board_id phara_board_uuid NOT NULL, generation bigint NOT NULL, thread_id phara_board_uuid NOT NULL,
 seq bigint NOT NULL, actor_id bigint NOT NULL,
 body text NOT NULL CHECK(octet_length(body) BETWEEN 1 AND 2000), created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(board_id,generation,seq),
 FOREIGN KEY(board_id,generation,seq,thread_id,actor_id) REFERENCES phara_board_comment_commands(board_id,generation,seq,thread_id,actor_id)
);
CREATE INDEX phara_board_comment_thread_messages ON phara_board_comment_messages(board_id,generation,thread_id,seq);
-- END EXACT REVIEW INPUT comment_schema_draft.sql

-- BEGIN EXACT REVIEW INPUT runtime_authority_schema_draft.sql blob=6ebe1a20ef22020f4f169d5d20d2a7e0694225bb92a115cc96b0fb2a7240182c sha256(LF)=d4a2ffa442a091a455e54290100ffb0292ef6873519fc07b0af8e0d4bcdd82ea
-- DRAFT ONLY: no registered workspace migration. Epoch 0 permits existing
-- isolated draft fixtures. Once activated, only a transaction admitted by the
-- current runtime authority may mutate structural projections/receipts.
CREATE TABLE phara_board_runtime_authority (
 singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
 epoch bigint NOT NULL CHECK (epoch >= 0 AND epoch < 9007199254740991)
);
INSERT INTO phara_board_runtime_authority(singleton,epoch) VALUES(true,0);
CREATE FUNCTION phara_board_runtime_epoch_monotonic() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
 IF TG_OP='DELETE' THEN RAISE EXCEPTION 'board runtime epoch cannot be removed' USING ERRCODE='42501'; END IF;
 IF NEW.singleton IS DISTINCT FROM OLD.singleton OR NEW.epoch<>OLD.epoch+1 THEN
   RAISE EXCEPTION 'board runtime epoch must advance exactly once' USING ERRCODE='42501';
 END IF;
 RETURN NEW;
END $$;
REVOKE EXECUTE ON FUNCTION phara_board_runtime_epoch_monotonic() FROM PUBLIC;
CREATE TRIGGER phara_board_runtime_epoch_monotonic BEFORE UPDATE OR DELETE ON phara_board_runtime_authority FOR EACH ROW EXECUTE FUNCTION phara_board_runtime_epoch_monotonic();

CREATE FUNCTION phara_board_require_runtime_authority() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE current_epoch bigint;
BEGIN
 SELECT epoch INTO STRICT current_epoch FROM phara_board_runtime_authority WHERE singleton FOR SHARE;
 IF current_epoch > 0 AND current_setting('phara.board_runtime_epoch',true) IS DISTINCT FROM current_epoch::text THEN
   RAISE EXCEPTION 'board structural runtime authority required' USING ERRCODE='42501';
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;
 RETURN NEW;
END $$;
REVOKE EXECUTE ON FUNCTION phara_board_require_runtime_authority() FROM PUBLIC;
CREATE TRIGGER phara_board_runtime_objects BEFORE INSERT OR UPDATE OR DELETE ON phara_board_objects FOR EACH ROW EXECUTE FUNCTION phara_board_require_runtime_authority();
CREATE TRIGGER phara_board_runtime_labels BEFORE INSERT OR UPDATE OR DELETE ON phara_board_labels FOR EACH ROW EXECUTE FUNCTION phara_board_require_runtime_authority();
CREATE TRIGGER phara_board_runtime_lines BEFORE INSERT OR UPDATE OR DELETE ON phara_board_lines FOR EACH ROW EXECUTE FUNCTION phara_board_require_runtime_authority();
CREATE TRIGGER phara_board_runtime_refs BEFORE INSERT OR UPDATE OR DELETE ON phara_board_references FOR EACH ROW EXECUTE FUNCTION phara_board_require_runtime_authority();
CREATE TRIGGER phara_board_runtime_receipts BEFORE INSERT OR UPDATE OR DELETE ON phara_board_operations FOR EACH ROW EXECUTE FUNCTION phara_board_require_runtime_authority();
CREATE TRIGGER phara_board_runtime_targets BEFORE INSERT OR UPDATE OR DELETE ON phara_board_operation_targets FOR EACH ROW EXECUTE FUNCTION phara_board_require_runtime_authority();
CREATE TRIGGER phara_board_runtime_revision BEFORE UPDATE OR DELETE ON phara_visual_boards FOR EACH ROW EXECUTE FUNCTION phara_board_require_runtime_authority();
-- END EXACT REVIEW INPUT runtime_authority_schema_draft.sql

-- No auto policy/board provision; singleton runtime authority remains epoch0.
-- Current ordinary runtime cannot claim it until grouped managed admission.
DO $board_m071_post$
BEGIN
 IF EXISTS(SELECT 1 FROM public.phara_board_policy)
 OR EXISTS(SELECT 1 FROM public.phara_visual_boards)
 OR EXISTS(SELECT 1 FROM public.phara_board_objects)
 OR EXISTS(SELECT 1 FROM public.phara_board_references)
 OR EXISTS(SELECT 1 FROM public.phara_board_operations)
 OR EXISTS(SELECT 1 FROM public.phara_board_operation_targets)
 OR EXISTS(SELECT 1 FROM public.phara_board_labels)
 OR EXISTS(SELECT 1 FROM public.phara_board_lines)
 OR EXISTS(SELECT 1 FROM public.phara_board_policy_history)
 OR EXISTS(SELECT 1 FROM public.phara_board_comment_state)
 OR EXISTS(SELECT 1 FROM public.phara_board_comment_threads)
 OR EXISTS(SELECT 1 FROM public.phara_board_comment_commands)
 OR EXISTS(SELECT 1 FROM public.phara_board_comment_messages)
 OR (SELECT count(*) FROM public.phara_board_runtime_authority WHERE singleton AND epoch=0)<>1
 OR (SELECT count(*) FROM public.phara_board_runtime_authority)<>1
 OR (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)
    IS DISTINCT FROM ARRAY(SELECT generate_series(1,70)) THEN
    RAISE EXCEPTION 'Board M071 new board schema must be empty and ledger unchanged';
 END IF;
END $board_m071_post$;
-- Managed wrapper must validate exact catalog/ACL and only then append M071.

INSERT INTO public.phara_schema_migrations(version) VALUES (71);
