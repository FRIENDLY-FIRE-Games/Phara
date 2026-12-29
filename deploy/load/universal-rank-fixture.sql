-- TEST ONLY: dedicated disposable CI database, never app migrations.
CREATE TABLE rank_fixture_bucket (
  bucket text PRIMARY KEY, version bigint NOT NULL CHECK(version>0)
);
CREATE TABLE rank_fixture_item (
  item text PRIMARY KEY, bucket text NOT NULL REFERENCES rank_fixture_bucket(bucket),
  rank bigint NOT NULL CHECK(rank>0 AND rank<9000000000000000),
  UNIQUE(bucket,rank) DEFERRABLE INITIALLY DEFERRED
);
CREATE FUNCTION rank_fixture_move(src text,dst text,item_id text,expected_src bigint,expected_dst bigint,anchor_id text,side text)
RETURNS text LANGUAGE plpgsql AS $$
DECLARE
  src_version bigint; dst_version bigint; old_rank bigint; anchor_rank bigint;
  lo bigint; hi bigint; new_rank bigint; attempt integer;
  max_rank constant bigint:=9000000000000000; step constant bigint:=1024;
BEGIN
  -- Same stable bucket lock order for either transfer direction.
  PERFORM bucket FROM rank_fixture_bucket WHERE bucket IN (src,dst) ORDER BY bucket FOR UPDATE;
  SELECT version INTO src_version FROM rank_fixture_bucket WHERE bucket=src;
  SELECT version INTO dst_version FROM rank_fixture_bucket WHERE bucket=dst;
  IF src_version IS DISTINCT FROM expected_src OR dst_version IS DISTINCT FROM expected_dst THEN RETURN 'conflict'; END IF;
  SELECT rank INTO old_rank FROM rank_fixture_item WHERE item=item_id AND bucket=src;
  IF old_rank IS NULL OR item_id=anchor_id OR side NOT IN ('before','after','append') OR ((side='append') IS DISTINCT FROM (anchor_id IS NULL)) THEN RETURN 'invalid'; END IF;
  FOR attempt IN 1..2 LOOP
    IF side='append' THEN
      SELECT coalesce(max(rank),0) INTO lo FROM rank_fixture_item WHERE bucket=dst AND item<>item_id;
      hi:=max_rank;
    ELSE
      SELECT rank INTO anchor_rank FROM rank_fixture_item WHERE bucket=dst AND item=anchor_id;
      IF anchor_rank IS NULL THEN RETURN 'invalid'; END IF;
      IF side='before' THEN
        hi:=anchor_rank;
        SELECT coalesce(max(rank),0) INTO lo FROM rank_fixture_item WHERE bucket=dst AND item<>item_id AND rank<anchor_rank;
      ELSE
        lo:=anchor_rank;
        SELECT coalesce(min(rank),max_rank) INTO hi FROM rank_fixture_item WHERE bucket=dst AND item<>item_id AND rank>anchor_rank;
      END IF;
    END IF;
    IF attempt=1 AND src=dst AND old_rank>lo AND old_rank<hi THEN RETURN 'noop'; END IF;
    EXIT WHEN hi-lo>1;
    IF attempt=2 OR (SELECT (count(*)+1)*step>=max_rank FROM rank_fixture_item WHERE bucket=dst AND item<>item_id) THEN RAISE EXCEPTION 'rank overflow'; END IF;
    -- The constraint is deferred: temporary rank collisions while shifting
    -- are allowed, but duplicate committed ranks cannot escape.
    UPDATE rank_fixture_item r SET rank=ordered.new_rank
      FROM (SELECT item,row_number() OVER(ORDER BY rank,item)*step AS new_rank FROM rank_fixture_item WHERE bucket=dst AND item<>item_id) ordered
      WHERE r.item=ordered.item;
  END LOOP;
  new_rank:=CASE WHEN hi=max_rank AND lo+step<max_rank THEN lo+step ELSE lo+(hi-lo)/2 END;
  IF new_rank<=lo OR new_rank>=hi THEN RAISE EXCEPTION 'rank gap unavailable'; END IF;
  UPDATE rank_fixture_item SET bucket=dst,rank=new_rank WHERE item=item_id;
  UPDATE rank_fixture_bucket SET version=version+1 WHERE bucket IN(src,dst);
  RETURN 'moved';
END $$;
INSERT INTO rank_fixture_bucket VALUES ('tree',1),('from',3),('to',7),('race-from',1),('race-to',1);
INSERT INTO rank_fixture_item VALUES
 ('folder:1','tree',1024),('document:1','tree',1025),('hidden:2','tree',1026),('folder:3','tree',1027),
 ('task:1','from',1024),('task:2','from',2048),('task:3','to',1024),
 ('task:7','race-from',1024),('task:8','race-to',1024),('task:9','race-to',2048);
DO $$
BEGIN
 IF rank_fixture_move('tree','tree','folder:3',1,1,'document:1','before')<>'moved' THEN RAISE EXCEPTION 'rebalance failed'; END IF;
 IF (SELECT array_agg(item ORDER BY rank) FROM rank_fixture_item WHERE bucket='tree')<>ARRAY['folder:1','folder:3','document:1','hidden:2'] THEN RAISE EXCEPTION 'mixed identity/order lost'; END IF;
 IF (SELECT version FROM rank_fixture_bucket WHERE bucket='tree')<>2 THEN RAISE EXCEPTION 'same bucket bump'; END IF;
 IF rank_fixture_move('from','to','task:2',3,7,'task:3','after')<>'moved' THEN RAISE EXCEPTION 'cross bucket failed'; END IF;
 IF rank_fixture_move('from','to','task:2',3,7,'task:3','before')<>'conflict' THEN RAISE EXCEPTION 'stale CAS accepted'; END IF;
 IF rank_fixture_move('to','to','task:2',8,8,'task:3','after')<>'noop' THEN RAISE EXCEPTION 'no-op altered ranks'; END IF;
 IF rank_fixture_move('from','to','task:1',4,8,'folder:1','before')<>'invalid' THEN RAISE EXCEPTION 'foreign anchor accepted'; END IF;
 IF (SELECT array_agg(item ORDER BY rank) FROM rank_fixture_item WHERE bucket='to')<>ARRAY['task:3','task:2'] THEN RAISE EXCEPTION 'cross order lost'; END IF;
END $$;
BEGIN;
SELECT rank_fixture_move('from','to','task:1',4,8,NULL,'append');
ROLLBACK;
DO $$
BEGIN
 IF (SELECT bucket FROM rank_fixture_item WHERE item='task:1')<>'from' OR (SELECT version FROM rank_fixture_bucket WHERE bucket='from')<>4 THEN RAISE EXCEPTION 'rollback leaked'; END IF;
 BEGIN
   UPDATE rank_fixture_item SET rank=(SELECT rank FROM rank_fixture_item WHERE item='task:3') WHERE item='task:2';
   SET CONSTRAINTS ALL IMMEDIATE;
   RAISE EXCEPTION 'duplicate committed rank accepted';
 EXCEPTION WHEN unique_violation THEN NULL;
 END;
END $$;
