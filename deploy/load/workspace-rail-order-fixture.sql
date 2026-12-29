-- TEST ONLY. Run exclusively after migration 054 in a fresh fixture database.
-- Additive migration candidate; old application writers continue to function.
ALTER TABLE phara_navigation_preferences
  ADD COLUMN tab_order text[] NOT NULL DEFAULT ARRAY['overview','documents','tasks']::text[],
  ADD COLUMN tabs_version bigint NOT NULL DEFAULT 1,
  ADD CONSTRAINT rail_fixture_order_permutation CHECK (
    cardinality(tab_order)=3 AND array_position(tab_order,NULL) IS NULL
    AND tab_order @> ARRAY['overview','documents','tasks']::text[]),
  ADD CONSTRAINT rail_fixture_version_bounds CHECK(tabs_version BETWEEN 1 AND 9007199254740991);
-- Canonical visible set: old writers can change array order or include actions.
CREATE FUNCTION rail_fixture_visible(tabs text[]) RETURNS text[] LANGUAGE sql IMMUTABLE STRICT AS $$
  SELECT ARRAY(SELECT tab FROM unnest(ARRAY['overview','documents','tasks']::text[]) AS t(tab) WHERE tab=ANY(tabs));
$$;
CREATE FUNCTION rail_fixture_revision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  -- A legacy checkbox change invalidates pending drags even during a rolling
  -- release; visits and normalization-only updates do not invalidate them.
  NEW.tabs_version:=OLD.tabs_version;
  IF rail_fixture_visible(NEW.visible_tabs) IS DISTINCT FROM rail_fixture_visible(OLD.visible_tabs)
      OR NEW.tab_order IS DISTINCT FROM OLD.tab_order THEN
    NEW.tabs_version:=OLD.tabs_version+1;
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER rail_fixture_revision BEFORE UPDATE ON phara_navigation_preferences
FOR EACH ROW EXECUTE FUNCTION rail_fixture_revision();
-- caller_account represents the already authenticated server principal, never
-- a request-body parameter. No app API or database access role is registered.
CREATE FUNCTION rail_fixture_move(caller_account bigint,expected bigint,source_tab text,anchor_tab text,side text,tasks_available boolean DEFAULT true)
RETURNS text LANGUAGE plpgsql AS $$
DECLARE
  current_row phara_navigation_preferences%ROWTYPE;
  visible text[]; reordered text[]; remaining text[]; next_order text[]:=ARRAY[]::text[];
  i integer:=1; item text;
BEGIN
  IF caller_account IS NULL OR NOT EXISTS(SELECT 1 FROM phara_accounts WHERE id=caller_account) THEN RETURN 'unauthorized'; END IF;
  IF expected IS NULL OR expected NOT BETWEEN 1 AND 9007199254740991 OR source_tab IS NULL OR anchor_tab IS NULL
    OR source_tab=anchor_tab OR side IS NULL OR side NOT IN('before','after') THEN RETURN 'invalid'; END IF;
  INSERT INTO phara_navigation_preferences(account_id) VALUES(caller_account) ON CONFLICT DO NOTHING;
  SELECT * INTO STRICT current_row FROM phara_navigation_preferences WHERE account_id=caller_account FOR UPDATE;
  IF current_row.tabs_version<>expected THEN RETURN 'conflict'; END IF;
  visible:=rail_fixture_visible(current_row.visible_tabs);
  IF tasks_available IS NOT TRUE THEN visible:=array_remove(visible,'tasks'); END IF;
  IF NOT(source_tab=ANY(visible) AND anchor_tab=ANY(visible)) THEN RETURN 'invalid'; END IF;
  remaining:=ARRAY(SELECT tab FROM unnest(current_row.tab_order) WITH ORDINALITY t(tab,pos)
    WHERE tab=ANY(visible) AND tab<>source_tab ORDER BY pos);
  reordered:=ARRAY[]::text[];
  FOREACH item IN ARRAY remaining LOOP
    IF item=anchor_tab AND side='before' THEN reordered:=array_append(reordered,source_tab); END IF;
    reordered:=array_append(reordered,item);
    IF item=anchor_tab AND side='after' THEN reordered:=array_append(reordered,source_tab); END IF;
  END LOOP;
  FOREACH item IN ARRAY current_row.tab_order LOOP
    IF item=ANY(visible) THEN next_order:=array_append(next_order,reordered[i]); i:=i+1;
    ELSE next_order:=array_append(next_order,item); END IF;
  END LOOP;
  IF next_order=current_row.tab_order THEN RETURN 'noop'; END IF;
  UPDATE phara_navigation_preferences SET tab_order=next_order WHERE account_id=caller_account;
  RETURN 'moved';
END $$;
