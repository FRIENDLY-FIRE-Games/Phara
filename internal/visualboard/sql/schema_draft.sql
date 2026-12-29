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
