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
