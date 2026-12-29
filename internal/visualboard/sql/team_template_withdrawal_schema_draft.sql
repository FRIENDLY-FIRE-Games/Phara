-- DRAFT ONLY. Separate immutable withdrawal marker; historical template bytes
-- and all previously committed destination objects/receipts are preserved.
CREATE TABLE phara_board_team_template_withdrawals (
 source_board_id phara_board_uuid NOT NULL,
 team_id bigint NOT NULL,
 template_id phara_board_uuid NOT NULL,
 actor_id bigint NOT NULL REFERENCES phara_accounts(id),
 payload_sha256 bytea NOT NULL CHECK(octet_length(payload_sha256)=32),
 withdrawn_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(source_board_id,team_id,template_id),
 FOREIGN KEY(source_board_id,team_id,template_id) REFERENCES phara_board_team_templates(source_board_id,team_id,id)
);
-- Defense in depth: direct draft fixture marker writes must also serialize
-- with transfer's shared source board lock and match immutable provenance.
CREATE FUNCTION phara_board_team_template_withdraw_guard() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
 PERFORM 1 FROM phara_visual_boards WHERE id=NEW.source_board_id FOR UPDATE;
 IF NOT FOUND OR NOT EXISTS(SELECT 1 FROM phara_board_team_templates WHERE source_board_id=NEW.source_board_id AND team_id=NEW.team_id AND id=NEW.template_id AND creator_id=NEW.actor_id AND payload_sha256=NEW.payload_sha256) THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid team template withdrawal';
 END IF;
 RETURN NEW;
END $$;
REVOKE EXECUTE ON FUNCTION phara_board_team_template_withdraw_guard() FROM PUBLIC;
CREATE TRIGGER phara_board_team_template_withdraw_guard BEFORE INSERT ON phara_board_team_template_withdrawals FOR EACH ROW EXECUTE FUNCTION phara_board_team_template_withdraw_guard();
CREATE TRIGGER phara_board_team_template_withdrawal_immutable BEFORE UPDATE OR DELETE ON phara_board_team_template_withdrawals FOR EACH ROW EXECUTE FUNCTION phara_board_team_template_immutable();
