-- DRAFT ONLY. Separate comment stream: no structural edit grant or sequence.
CREATE TABLE phara_board_comment_state (
 board_id phara_board_uuid NOT NULL REFERENCES phara_visual_boards(id),
 generation bigint NOT NULL CHECK (generation > 0),
 seq bigint NOT NULL DEFAULT 0 CHECK (seq BETWEEN 0 AND 20000),
 PRIMARY KEY(board_id,generation)
);
CREATE TABLE phara_board_comment_threads (
 board_id phara_board_uuid NOT NULL, generation bigint NOT NULL,
 id phara_board_uuid NOT NULL, creator_id bigint NOT NULL REFERENCES phara_accounts(id),
 object_id phara_board_uuid, x double precision, y double precision,
 revision bigint NOT NULL CHECK (revision BETWEEN 1 AND 20000),
 resolved boolean NOT NULL DEFAULT false,
 PRIMARY KEY(board_id,generation,id),
 FOREIGN KEY(board_id,generation) REFERENCES phara_board_comment_state(board_id,generation),
 FOREIGN KEY(board_id,object_id) REFERENCES phara_board_objects(board_id,id),
 CHECK ((object_id IS NOT NULL AND x IS NULL AND y IS NULL) OR
        (object_id IS NULL AND x IS NOT NULL AND y IS NOT NULL AND x BETWEEN -10000000 AND 10000000 AND y BETWEEN -10000000 AND 10000000))
);
CREATE TABLE phara_board_comment_commands (
 board_id phara_board_uuid NOT NULL, generation bigint NOT NULL, seq bigint NOT NULL CHECK (seq BETWEEN 1 AND 20000),
 actor_id bigint NOT NULL REFERENCES phara_accounts(id), op_id phara_board_uuid NOT NULL,
 digest bytea NOT NULL CHECK(octet_length(digest)=32), thread_id phara_board_uuid NOT NULL,
 thread_revision bigint NOT NULL CHECK(thread_revision BETWEEN 1 AND 20000), action text NOT NULL CHECK(action IN ('create','reply','resolve','reopen')),
 PRIMARY KEY(board_id,generation,seq), UNIQUE(board_id,generation,actor_id,op_id),
 UNIQUE(board_id,generation,seq,thread_id,actor_id),
 FOREIGN KEY(board_id,generation,thread_id) REFERENCES phara_board_comment_threads(board_id,generation,id)
);
CREATE TABLE phara_board_comment_messages (
 board_id phara_board_uuid NOT NULL, generation bigint NOT NULL, thread_id phara_board_uuid NOT NULL,
 seq bigint NOT NULL, actor_id bigint NOT NULL,
 body text NOT NULL CHECK(octet_length(body) BETWEEN 1 AND 2000), created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(board_id,generation,seq),
 FOREIGN KEY(board_id,generation,seq,thread_id,actor_id) REFERENCES phara_board_comment_commands(board_id,generation,seq,thread_id,actor_id)
);
CREATE INDEX phara_board_comment_thread_messages ON phara_board_comment_messages(board_id,generation,thread_id,seq);
