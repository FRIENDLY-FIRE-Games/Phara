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
