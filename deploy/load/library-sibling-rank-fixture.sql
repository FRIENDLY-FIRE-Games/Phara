-- TEST-ONLY additive migration rehearsal; non-root actual sibling buckets only.
CREATE TABLE phara_tree_rank_fixture (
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
INSERT INTO phara_tree_rank_fixture(space_id,folder_id,document_id,parent_folder_id,parent_document_id,rank)
SELECT space_id,folder_id,document_id,parent_folder_id,parent_document_id,row_number() OVER(PARTITION BY space_id,parent_folder_id,parent_document_id ORDER BY kind,title,id)*1024
FROM actual WHERE parent_folder_id IS NOT NULL OR parent_document_id IS NOT NULL;

-- Legacy insert/reparent writers retain their existing behavior and append in
-- the actual destination bucket. App writers take this tree lock before row
-- locks; deployment must rehearse any non-app import/restore writers too.
CREATE FUNCTION tree_rank_fixture_sync() RETURNS trigger LANGUAGE plpgsql AS $$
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
 DELETE FROM phara_tree_rank_fixture WHERE space_id=NEW.space_id AND node_kind=kind AND node_id=NEW.id;
 IF pf IS NULL AND pd IS NULL THEN RETURN NEW; END IF;
 SELECT coalesce(max(rank),0) INTO max_rank FROM phara_tree_rank_fixture r WHERE r.space_id=NEW.space_id AND r.parent_folder_id IS NOT DISTINCT FROM pf AND r.parent_document_id IS NOT DISTINCT FROM pd;
 IF max_rank>=8999999999998976 THEN
   UPDATE phara_tree_rank_fixture r SET rank=s.rank FROM (
      SELECT space_id,node_kind,node_id,row_number() OVER(ORDER BY rank,node_kind,node_id)*1024 AS rank FROM phara_tree_rank_fixture WHERE space_id=NEW.space_id AND parent_folder_id IS NOT DISTINCT FROM pf AND parent_document_id IS NOT DISTINCT FROM pd
   ) s WHERE r.space_id=s.space_id AND r.node_kind=s.node_kind AND r.node_id=s.node_id;
   SELECT coalesce(max(rank),0) INTO max_rank FROM phara_tree_rank_fixture r WHERE r.space_id=NEW.space_id AND r.parent_folder_id IS NOT DISTINCT FROM pf AND r.parent_document_id IS NOT DISTINCT FROM pd;
 END IF;
 INSERT INTO phara_tree_rank_fixture(space_id,folder_id,document_id,parent_folder_id,parent_document_id,rank)
 VALUES(NEW.space_id,CASE WHEN kind='folder' THEN NEW.id END,CASE WHEN kind='document' THEN NEW.id END,pf,pd,max_rank+1024);
 RETURN NEW;
END $$;
CREATE TRIGGER tree_rank_fixture_folder AFTER INSERT OR UPDATE OF parent_id,parent_document_id ON phara_folders FOR EACH ROW EXECUTE FUNCTION tree_rank_fixture_sync();
CREATE TRIGGER tree_rank_fixture_document AFTER INSERT OR UPDATE OF folder_id,parent_document_id ON phara_documents FOR EACH ROW EXECUTE FUNCTION tree_rank_fixture_sync();
