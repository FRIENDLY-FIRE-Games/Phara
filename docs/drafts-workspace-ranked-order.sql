-- REVIEW-ONLY, UNNUMBERED rank SQL. Not embedded by cmd/phara, no ledger row.
-- Provisional production names; runtime query rename and official migration review remain separate.
ALTER TABLE phara_navigation_preferences
  ADD COLUMN tab_order text[] NOT NULL DEFAULT ARRAY['overview','documents','tasks']::text[],
  ADD COLUMN tabs_version bigint NOT NULL DEFAULT 1,
  ADD CONSTRAINT phara_rank_rail_permutation CHECK (
    cardinality(tab_order)=3 AND array_position(tab_order,NULL) IS NULL
    AND tab_order @> ARRAY['overview','documents','tasks']::text[]),
  ADD CONSTRAINT phara_rank_rail_version_bounds CHECK(tabs_version BETWEEN 1 AND 9007199254740991);
-- Canonical visible set: old writers can change array order or include actions.
CREATE FUNCTION phara_rank_rail_visible(tabs text[]) RETURNS text[] LANGUAGE sql IMMUTABLE STRICT SET search_path = pg_catalog, public AS $$
  SELECT ARRAY(SELECT tab FROM unnest(ARRAY['overview','documents','tasks']::text[]) AS t(tab) WHERE tab=ANY(tabs));
$$;
CREATE FUNCTION phara_rank_rail_revision() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
BEGIN
  -- A legacy checkbox change invalidates pending drags even during a rolling
  -- release; visits and normalization-only updates do not invalidate them.
  NEW.tabs_version:=OLD.tabs_version;
  IF phara_rank_rail_visible(NEW.visible_tabs) IS DISTINCT FROM phara_rank_rail_visible(OLD.visible_tabs)
      OR NEW.tab_order IS DISTINCT FROM OLD.tab_order THEN
    NEW.tabs_version:=OLD.tabs_version+1;
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER phara_rank_rail_revision BEFORE UPDATE ON phara_navigation_preferences
FOR EACH ROW EXECUTE FUNCTION phara_rank_rail_revision();
CREATE TABLE phara_tree_rank (
 space_id bigint NOT NULL REFERENCES phara_spaces(id) ON DELETE CASCADE,
 folder_id bigint, document_id bigint, parent_folder_id bigint, parent_document_id bigint,
 node_kind text GENERATED ALWAYS AS (CASE WHEN folder_id IS NOT NULL THEN 'folder' ELSE 'document' END) STORED,
 node_id bigint GENERATED ALWAYS AS (coalesce(folder_id,document_id)) STORED,
 parent_kind text GENERATED ALWAYS AS (CASE WHEN parent_folder_id IS NOT NULL THEN 'folder' ELSE 'document' END) STORED,
 parent_id bigint GENERATED ALWAYS AS (coalesce(parent_folder_id,parent_document_id)) STORED,
 rank bigint NOT NULL CHECK(rank>0 AND rank<9000000000000000),
 CHECK((folder_id IS NULL)<>(document_id IS NULL)),
 CHECK((parent_folder_id IS NULL)<>(parent_document_id IS NULL)),
 PRIMARY KEY(space_id,node_kind,node_id),
 UNIQUE(space_id,parent_kind,parent_id,rank) DEFERRABLE INITIALLY DEFERRED,
 FOREIGN KEY(space_id,folder_id) REFERENCES phara_folders(space_id,id) ON DELETE CASCADE,
 FOREIGN KEY(space_id,document_id) REFERENCES phara_documents(space_id,id) ON DELETE CASCADE,
 FOREIGN KEY(space_id,parent_folder_id) REFERENCES phara_folders(space_id,id) ON DELETE CASCADE,
 FOREIGN KEY(space_id,parent_document_id) REFERENCES phara_documents(space_id,id) ON DELETE CASCADE
);
-- Old order for public nodes; never use another author's private draft title.
WITH actual AS (
 SELECT f.space_id,f.id AS folder_id,NULL::bigint AS document_id,f.parent_id AS parent_folder_id,f.parent_document_id,0 AS kind,lower(f.name) AS title,f.id AS id FROM phara_folders f
 UNION ALL
 SELECT d.space_id,NULL::bigint,d.id,d.folder_id,d.parent_document_id,1,coalesce(lower(v.title),''),d.id FROM phara_documents d LEFT JOIN phara_document_versions v ON v.document_id=d.id AND v.version=d.version
)
INSERT INTO phara_tree_rank(space_id,folder_id,document_id,parent_folder_id,parent_document_id,rank)
SELECT space_id,folder_id,document_id,parent_folder_id,parent_document_id,row_number() OVER(PARTITION BY space_id,parent_folder_id,parent_document_id ORDER BY kind,title,id)*1024
FROM actual WHERE parent_folder_id IS NOT NULL OR parent_document_id IS NOT NULL;

-- Legacy insert/reparent writers retain their existing behavior and append in
-- the actual destination bucket. App writers take this tree lock before row
-- locks; deployment must rehearse any non-app import/restore writers too.
CREATE FUNCTION phara_rank_tree_sync() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
DECLARE pf bigint; pd bigint; old_pf bigint; old_pd bigint; kind text; max_rank bigint;
BEGIN
 IF TG_TABLE_NAME='phara_folders' THEN kind:='folder';pf:=NEW.parent_id;ELSE kind:='document';pf:=NEW.folder_id;END IF;
 pd:=NEW.parent_document_id;
 IF TG_OP='UPDATE' THEN
   IF TG_TABLE_NAME='phara_folders' THEN old_pf:=OLD.parent_id;ELSE old_pf:=OLD.folder_id;END IF;
   old_pd:=OLD.parent_document_id;
   IF pf IS NOT DISTINCT FROM old_pf AND pd IS NOT DISTINCT FROM old_pd THEN RETURN NEW; END IF;
 END IF;
 PERFORM pg_advisory_xact_lock(hashtextextended('phara-library-tree:'||NEW.space_id::text,0));
 DELETE FROM phara_tree_rank WHERE space_id=NEW.space_id AND node_kind=kind AND node_id=NEW.id;
 IF pf IS NULL AND pd IS NULL THEN RETURN NEW; END IF;
 SELECT coalesce(max(rank),0) INTO max_rank FROM phara_tree_rank r WHERE r.space_id=NEW.space_id AND r.parent_folder_id IS NOT DISTINCT FROM pf AND r.parent_document_id IS NOT DISTINCT FROM pd;
 IF max_rank>=8999999999998976 THEN
   UPDATE phara_tree_rank r SET rank=s.rank FROM (
      SELECT space_id,node_kind,node_id,row_number() OVER(ORDER BY rank,node_kind,node_id)*1024 AS rank FROM phara_tree_rank WHERE space_id=NEW.space_id AND parent_folder_id IS NOT DISTINCT FROM pf AND parent_document_id IS NOT DISTINCT FROM pd
   ) s WHERE r.space_id=s.space_id AND r.node_kind=s.node_kind AND r.node_id=s.node_id;
   SELECT coalesce(max(rank),0) INTO max_rank FROM phara_tree_rank r WHERE r.space_id=NEW.space_id AND r.parent_folder_id IS NOT DISTINCT FROM pf AND r.parent_document_id IS NOT DISTINCT FROM pd;
 END IF;
 INSERT INTO phara_tree_rank(space_id,folder_id,document_id,parent_folder_id,parent_document_id,rank)
 VALUES(NEW.space_id,CASE WHEN kind='folder' THEN NEW.id END,CASE WHEN kind='document' THEN NEW.id END,pf,pd,max_rank+1024);
 RETURN NEW;
END $$;
CREATE TRIGGER phara_rank_tree_folder AFTER INSERT OR UPDATE OF parent_id,parent_document_id ON phara_folders FOR EACH ROW EXECUTE FUNCTION phara_rank_tree_sync();
CREATE TRIGGER phara_rank_tree_document AFTER INSERT OR UPDATE OF folder_id,parent_document_id ON phara_documents FOR EACH ROW EXECUTE FUNCTION phara_rank_tree_sync();
CREATE TABLE phara_kanban_rank_bucket (
 space_id bigint NOT NULL, status_id bigint NOT NULL,
 revision bigint NOT NULL DEFAULT 1 CHECK(revision BETWEEN 1 AND 9007199254740991),
 PRIMARY KEY(space_id,status_id),
 FOREIGN KEY(space_id,status_id) REFERENCES phara_task_statuses(space_id,id) ON DELETE CASCADE
);
CREATE TABLE phara_kanban_rank (
 space_id bigint NOT NULL,status_id bigint NOT NULL,task_id bigint PRIMARY KEY,
 rank bigint NOT NULL CHECK(rank>0 AND rank<9000000000000000),
 FOREIGN KEY(space_id,status_id) REFERENCES phara_kanban_rank_bucket(space_id,status_id) ON DELETE CASCADE,
 FOREIGN KEY(space_id,task_id) REFERENCES phara_tasks(space_id,id) ON DELETE CASCADE,
 UNIQUE(space_id,status_id,rank) DEFERRABLE INITIALLY DEFERRED
);
INSERT INTO phara_kanban_rank_bucket(space_id,status_id) SELECT space_id,id FROM phara_task_statuses;
INSERT INTO phara_kanban_rank(space_id,status_id,task_id,rank)
SELECT space_id,status_id,id,row_number() OVER(PARTITION BY space_id,status_id ORDER BY number DESC,id DESC)*1024
FROM phara_tasks WHERE NOT archived;
CREATE FUNCTION phara_rank_kanban_status() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
BEGIN
 INSERT INTO phara_kanban_rank_bucket(space_id,status_id) VALUES(NEW.space_id,NEW.id) ON CONFLICT DO NOTHING;RETURN NEW;
END $$;
CREATE TRIGGER phara_rank_kanban_status AFTER INSERT ON phara_task_statuses FOR EACH ROW EXECUTE FUNCTION phara_rank_kanban_status();
CREATE FUNCTION phara_rank_kanban_sync() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
DECLARE old_status bigint; new_status bigint; sp bigint; id bigint; top_rank bigint;
BEGIN
 IF TG_OP<>'INSERT' THEN sp:=OLD.space_id;id:=OLD.id;IF NOT OLD.archived THEN old_status:=OLD.status_id;END IF;END IF;
 IF TG_OP<>'DELETE' THEN sp:=NEW.space_id;id:=NEW.id;IF NOT NEW.archived THEN new_status:=NEW.status_id;END IF;END IF;
 IF old_status IS NOT DISTINCT FROM new_status THEN RETURN NULL;END IF;
 -- App locks task row first; lock both destination/source buckets in stable
 -- order. Rank writers take existing exclusive space policy lock before tasks.
 PERFORM status_id FROM phara_kanban_rank_bucket b WHERE b.space_id=sp AND b.status_id IN(old_status,new_status) ORDER BY b.status_id FOR UPDATE;
 DELETE FROM phara_kanban_rank r WHERE r.task_id=id;
 IF new_status IS NOT NULL THEN
  SELECT coalesce(max(rank),0) INTO top_rank FROM phara_kanban_rank r WHERE r.space_id=sp AND r.status_id=new_status;
  IF top_rank>=8999999999998976 THEN
   UPDATE phara_kanban_rank r SET rank=s.rank FROM (SELECT task_id,row_number() OVER(ORDER BY rank,task_id)*1024 AS rank FROM phara_kanban_rank WHERE space_id=sp AND status_id=new_status) s WHERE r.task_id=s.task_id;
   SELECT coalesce(max(rank),0) INTO top_rank FROM phara_kanban_rank r WHERE r.space_id=sp AND r.status_id=new_status;
  END IF;
  INSERT INTO phara_kanban_rank(space_id,status_id,task_id,rank) VALUES(sp,new_status,id,top_rank+1024);
 END IF;
 UPDATE phara_kanban_rank_bucket b SET revision=revision+1 WHERE b.space_id=sp AND b.status_id IN(old_status,new_status);
 RETURN NULL;
END $$;
CREATE TRIGGER phara_rank_kanban_task AFTER INSERT OR UPDATE OF status_id,archived OR DELETE ON phara_tasks FOR EACH ROW EXECUTE FUNCTION phara_rank_kanban_sync();

REVOKE EXECUTE ON FUNCTION public.phara_rank_rail_visible(text[]) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_rank_rail_revision() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_rank_tree_sync() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_rank_kanban_status() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION public.phara_rank_kanban_sync() FROM PUBLIC;
