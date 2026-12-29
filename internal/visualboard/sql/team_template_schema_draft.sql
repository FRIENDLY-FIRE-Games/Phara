-- DRAFT ONLY: no production migration registration. Immutable bounded native
-- template captures, scoped to one current source board and one explicit team.
CREATE TABLE phara_board_team_templates (
 source_board_id phara_board_uuid NOT NULL REFERENCES phara_visual_boards(id),
 team_id bigint NOT NULL REFERENCES phara_teams(id),
 id phara_board_uuid NOT NULL,
 source_frame_id phara_board_uuid NOT NULL,
 generation bigint NOT NULL CHECK(generation BETWEEN 1 AND 9007199254740991),
 revision bigint NOT NULL CHECK(revision BETWEEN 1 AND 9007199254740991),
 creator_id bigint NOT NULL REFERENCES phara_accounts(id),
 name text NOT NULL CHECK(octet_length(name) BETWEEN 1 AND 480),
 include_text boolean NOT NULL,
 omitted boolean NOT NULL,
 payload bytea NOT NULL CHECK(octet_length(payload) BETWEEN 1 AND 262144),
 payload_sha256 bytea NOT NULL CHECK(octet_length(payload_sha256)=32),
 PRIMARY KEY(source_board_id,team_id,id)
);
CREATE FUNCTION phara_board_team_template_immutable() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$ BEGIN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='board team template immutable'; END $$;
REVOKE EXECUTE ON FUNCTION phara_board_team_template_immutable() FROM PUBLIC;
CREATE TRIGGER phara_board_team_template_immutable BEFORE UPDATE OR DELETE ON phara_board_team_templates FOR EACH ROW EXECUTE FUNCTION phara_board_team_template_immutable();
