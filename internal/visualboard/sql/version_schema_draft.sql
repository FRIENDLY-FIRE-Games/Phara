-- DRAFT ONLY: no deployed migration. Immutable bounded native snapshots.
CREATE TABLE phara_board_named_versions (
 board_id phara_board_uuid NOT NULL REFERENCES phara_visual_boards(id),
 id phara_board_uuid NOT NULL,
 generation bigint NOT NULL CHECK(generation BETWEEN 1 AND 9007199254740991),
 revision bigint NOT NULL CHECK(revision BETWEEN 0 AND 9007199254740991),
 creator_id bigint NOT NULL REFERENCES phara_accounts(id),
 name text NOT NULL CHECK(octet_length(name) BETWEEN 1 AND 480),
 created_at timestamptz NOT NULL DEFAULT now(),
 omitted_geometry boolean NOT NULL,
 payload bytea NOT NULL CHECK(octet_length(payload) BETWEEN 1 AND 2097152),
 payload_sha256 bytea NOT NULL CHECK(octet_length(payload_sha256)=32),
 PRIMARY KEY(board_id,id)
);
CREATE INDEX phara_board_named_versions_history ON phara_board_named_versions(board_id,created_at,id);
CREATE FUNCTION phara_board_named_version_immutable() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$ BEGIN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='named board version immutable'; END $$;
REVOKE EXECUTE ON FUNCTION phara_board_named_version_immutable() FROM PUBLIC;
CREATE TRIGGER phara_board_named_version_immutable BEFORE UPDATE OR DELETE ON phara_board_named_versions FOR EACH ROW EXECUTE FUNCTION phara_board_named_version_immutable();
