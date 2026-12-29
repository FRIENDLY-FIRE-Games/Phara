-- TEST-ONLY migration rehearsal. Shared active card order per actual status.
CREATE TABLE phara_kanban_rank_bucket_fixture (
 space_id bigint NOT NULL, status_id bigint NOT NULL,
 revision bigint NOT NULL DEFAULT 1 CHECK(revision BETWEEN 1 AND 9007199254740991),
 PRIMARY KEY(space_id,status_id),
 FOREIGN KEY(space_id,status_id) REFERENCES phara_task_statuses(space_id,id) ON DELETE CASCADE
);
CREATE TABLE phara_kanban_rank_fixture (
 space_id bigint NOT NULL,status_id bigint NOT NULL,task_id bigint PRIMARY KEY,
 rank bigint NOT NULL CHECK(rank>0 AND rank<9000000000000000),
 FOREIGN KEY(space_id,status_id) REFERENCES phara_kanban_rank_bucket_fixture(space_id,status_id) ON DELETE CASCADE,
 FOREIGN KEY(space_id,task_id) REFERENCES phara_tasks(space_id,id) ON DELETE CASCADE,
 UNIQUE(space_id,status_id,rank) DEFERRABLE INITIALLY DEFERRED
);
INSERT INTO phara_kanban_rank_bucket_fixture(space_id,status_id) SELECT space_id,id FROM phara_task_statuses;
INSERT INTO phara_kanban_rank_fixture(space_id,status_id,task_id,rank)
SELECT space_id,status_id,id,row_number() OVER(PARTITION BY space_id,status_id ORDER BY number DESC,id DESC)*1024
FROM phara_tasks WHERE NOT archived;
CREATE FUNCTION kanban_rank_fixture_status() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO phara_kanban_rank_bucket_fixture(space_id,status_id) VALUES(NEW.space_id,NEW.id) ON CONFLICT DO NOTHING;RETURN NEW;
END $$;
CREATE TRIGGER kanban_rank_fixture_status AFTER INSERT ON phara_task_statuses FOR EACH ROW EXECUTE FUNCTION kanban_rank_fixture_status();
CREATE FUNCTION kanban_rank_fixture_sync() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE old_status bigint; new_status bigint; sp bigint; id bigint; top_rank bigint;
BEGIN
 IF TG_OP<>'INSERT' THEN sp:=OLD.space_id;id:=OLD.id;IF NOT OLD.archived THEN old_status:=OLD.status_id;END IF;END IF;
 IF TG_OP<>'DELETE' THEN sp:=NEW.space_id;id:=NEW.id;IF NOT NEW.archived THEN new_status:=NEW.status_id;END IF;END IF;
 IF old_status IS NOT DISTINCT FROM new_status THEN RETURN NULL;END IF;
 -- App locks task row first; lock both destination/source buckets in stable
 -- order. Rank writers take existing exclusive space policy lock before tasks.
 PERFORM status_id FROM phara_kanban_rank_bucket_fixture b WHERE b.space_id=sp AND b.status_id IN(old_status,new_status) ORDER BY b.status_id FOR UPDATE;
 DELETE FROM phara_kanban_rank_fixture r WHERE r.task_id=id;
 IF new_status IS NOT NULL THEN
  SELECT coalesce(max(rank),0) INTO top_rank FROM phara_kanban_rank_fixture r WHERE r.space_id=sp AND r.status_id=new_status;
  IF top_rank>=8999999999998976 THEN
   UPDATE phara_kanban_rank_fixture r SET rank=s.rank FROM (SELECT task_id,row_number() OVER(ORDER BY rank,task_id)*1024 AS rank FROM phara_kanban_rank_fixture WHERE space_id=sp AND status_id=new_status) s WHERE r.task_id=s.task_id;
   SELECT coalesce(max(rank),0) INTO top_rank FROM phara_kanban_rank_fixture r WHERE r.space_id=sp AND r.status_id=new_status;
  END IF;
  INSERT INTO phara_kanban_rank_fixture(space_id,status_id,task_id,rank) VALUES(sp,new_status,id,top_rank+1024);
 END IF;
 UPDATE phara_kanban_rank_bucket_fixture b SET revision=revision+1 WHERE b.space_id=sp AND b.status_id IN(old_status,new_status);
 RETURN NULL;
END $$;
CREATE TRIGGER kanban_rank_fixture_task AFTER INSERT OR UPDATE OF status_id,archived OR DELETE ON phara_tasks FOR EACH ROW EXECUTE FUNCTION kanban_rank_fixture_sync();
