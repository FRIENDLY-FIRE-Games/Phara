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
