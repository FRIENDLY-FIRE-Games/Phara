package visualboard

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	maxCommentThreads  = 1000
	maxCommentMessages = 10000
	maxThreadMessages  = 100
	maxCommentCommands = 20000
	MaxCommentPage     = 50
)

type CommentPoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}
type CommentAnchor struct {
	ObjectID ID            `json:"objectId,omitempty"`
	Point    *CommentPoint `json:"point,omitempty"`
}
type CommentRequest struct {
	BoardID          ID
	Generation       int64
	OpID             ID
	ThreadID         ID
	Action           string
	ExpectedRevision int64
	Anchor           *CommentAnchor
	Body             string
}
type CommentReceipt struct {
	Seq      int64  `json:"seq"`
	ThreadID ID     `json:"threadId"`
	Revision int64  `json:"revision"`
	Action   string `json:"action"`
}
type CommentThread struct {
	ID                ID             `json:"id"`
	CreatorID         int64          `json:"creatorId"`
	Anchor            *CommentAnchor `json:"anchor,omitempty"`
	AnchorUnavailable bool           `json:"anchorUnavailable"`
	Revision          int64          `json:"revision"`
	Resolved          bool           `json:"resolved"`
	CanResolve        bool           `json:"canResolve"`
}
type CommentMessage struct {
	Seq       int64     `json:"seq"`
	ActorID   int64     `json:"actorId"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
}
type CommentPage struct {
	Seq        int64            `json:"seq"`
	CanComment bool             `json:"canComment"`
	Threads    []CommentThread  `json:"threads,omitempty"`
	Messages   []CommentMessage `json:"messages,omitempty"`
	More       bool             `json:"more"`
}
type CommentReadRequest struct {
	BoardID                ID
	Generation, CommentSeq int64
	ThreadID, After        ID
	AfterSeq               int64
	Limit                  int
}

func (q CommentReadRequest) Validate() error {
	if !q.BoardID.Valid() || q.Generation < 1 || q.Generation > MaxWireInteger || q.CommentSeq < 0 || q.CommentSeq > maxCommentCommands || q.Limit < 1 || q.Limit > MaxCommentPage || q.AfterSeq < 0 || q.AfterSeq > maxCommentCommands || q.AfterSeq > q.CommentSeq || q.ThreadID != "" && !q.ThreadID.Valid() || q.After != "" && !q.After.Valid() || q.ThreadID != "" && q.After != "" || q.ThreadID == "" && q.AfterSeq != 0 || q.CommentSeq == 0 && (q.After != "" || q.AfterSeq != 0) {
		return ErrInvalid
	}
	return nil
}
func (p CommentPage) Validate(q CommentReadRequest) error {
	if q.Validate() != nil || p.Seq < 0 || p.Seq > maxCommentCommands || q.CommentSeq > 0 && p.Seq != q.CommentSeq {
		return ErrInvalid
	}
	if q.ThreadID == "" {
		if p.Threads == nil || p.Messages != nil || len(p.Threads) > q.Limit || p.More && len(p.Threads) != q.Limit {
			return ErrInvalid
		}
		prev := q.After
		for _, t := range p.Threads {
			if !t.ID.Valid() || t.ID <= prev || t.CreatorID < 1 || t.CreatorID > MaxWireInteger || t.Revision < 1 || t.Revision > p.Seq || t.AnchorUnavailable && t.Anchor != nil || !t.AnchorUnavailable && !t.Anchor.valid() || t.CanResolve && !p.CanComment {
				return ErrInvalid
			}
			prev = t.ID
		}
		return nil
	}
	if p.Messages == nil || p.Threads != nil || len(p.Messages) > q.Limit || p.More && len(p.Messages) != q.Limit {
		return ErrInvalid
	}
	prev := q.AfterSeq
	for _, m := range p.Messages {
		if m.Seq <= prev || m.Seq > p.Seq || m.ActorID < 1 || m.ActorID > MaxWireInteger || !validCommentBody(m.Body) || m.CreatedAt.IsZero() {
			return ErrInvalid
		}
		prev = m.Seq
	}
	return nil
}
func (r CommentReceipt) Validate(q CommentRequest) error {
	if q.Validate() != nil || r.ThreadID != q.ThreadID || r.Action != q.Action || r.Seq < 1 || r.Seq > maxCommentCommands || r.Revision != q.ExpectedRevision+1 || r.Revision > r.Seq {
		return ErrInvalid
	}
	return nil
}
func validCommentPoint(p *CommentPoint) bool {
	return p != nil && !math.IsNaN(p.X) && !math.IsNaN(p.Y) && math.Abs(p.X) <= MaxCoordinate && math.Abs(p.Y) <= MaxCoordinate
}
func (a *CommentAnchor) valid() bool {
	return a != nil && (a.ObjectID.Valid() && a.Point == nil || a.ObjectID == "" && validCommentPoint(a.Point))
}
func validCommentBody(body string) bool {
	if len(body) > 2000 || !utf8.ValidString(body) || strings.TrimSpace(body) == "" {
		return false
	}
	for _, c := range body {
		if c < 32 && c != '\n' || c >= 127 && c <= 159 {
			return false
		}
	}
	return true
}
func (q CommentRequest) Validate() error {
	if !q.BoardID.Valid() || q.Generation < 1 || q.Generation > MaxWireInteger || !q.OpID.Valid() || !q.ThreadID.Valid() {
		return ErrInvalid
	}
	switch q.Action {
	case "create":
		if q.ExpectedRevision == 0 && q.Anchor.valid() && validCommentBody(q.Body) {
			return nil
		}
	case "reply":
		if q.ExpectedRevision > 0 && q.ExpectedRevision < MaxWireInteger && q.Anchor == nil && validCommentBody(q.Body) {
			return nil
		}
	case "resolve", "reopen":
		if q.ExpectedRevision > 0 && q.ExpectedRevision < MaxWireInteger && q.Anchor == nil && q.Body == "" {
			return nil
		}
	}
	return ErrInvalid
}
func commentDigest(q CommentRequest) ([32]byte, error) {
	if err := q.Validate(); err != nil {
		return [32]byte{}, err
	}
	raw, err := json.Marshal(q)
	if err != nil {
		return [32]byte{}, ErrInvalid
	}
	return sha256.Sum256(raw), nil
}
func (r *Repository) commentScope(ctx context.Context, tx pgx.Tx, scope Scope, boardID ID, generation int64, write bool) (Board, Viewer, Permission, error) {
	v, p, err := r.lockScope(ctx, tx, scope)
	if err != nil {
		return Board{}, Viewer{}, 0, err
	}
	b, err := readBoard(ctx, tx, scope.SpaceID, write)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrForbidden
	}
	if err != nil {
		return Board{}, Viewer{}, 0, err
	}
	perm := Permissions(b, v, p)
	if !v.Human || perm&View == 0 || write && perm&Comment == 0 || !r.boundBoardMatches(b) || b.ID != boardID {
		return Board{}, Viewer{}, 0, ErrForbidden
	}
	if b.Generation != generation {
		return Board{}, Viewer{}, 0, ErrConflict
	}
	return b, v, perm, nil
}

// All comment mutations serialize under the existing workspace/policy/board
// locks. Separate sequence avoids requiring Edit or invalidating geometry.
// This unregistered draft intentionally excludes mentions/notification fanout.
func (r *Repository) ApplyComment(ctx context.Context, scope Scope, q CommentRequest) (CommentReceipt, error) {
	digest, err := commentDigest(q)
	if err != nil {
		return CommentReceipt{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var ack CommentReceipt
	err = pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		b, v, perm, err := r.commentScope(ctx, tx, scope, q.BoardID, q.Generation, true)
		if err != nil {
			return err
		}
		board, g := string(b.ID), b.Generation
		var oldDigest []byte
		var thread string
		err = tx.QueryRow(ctx, `SELECT digest,seq,thread_id::text,thread_revision,action FROM phara_board_comment_commands WHERE board_id=$1::uuid AND generation=$2 AND actor_id=$3 AND op_id=$4::uuid`, board, g, v.AccountID, string(q.OpID)).Scan(&oldDigest, &ack.Seq, &thread, &ack.Revision, &ack.Action)
		if err == nil {
			if string(oldDigest) != string(digest[:]) {
				return ErrConflict
			}
			ack.ThreadID = ID(thread)
			if (ack.Action == "resolve" || ack.Action == "reopen") && perm&Edit == 0 {
				var creator int64
				if err = tx.QueryRow(ctx, `SELECT creator_id FROM phara_board_comment_threads WHERE board_id=$1::uuid AND generation=$2 AND id=$3::uuid`, board, g, thread).Scan(&creator); err != nil {
					return err
				}
				if creator != v.AccountID {
					return ErrForbidden
				}
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO phara_board_comment_state(board_id,generation) VALUES($1::uuid,$2) ON CONFLICT DO NOTHING`, board, g); err != nil {
			return err
		}
		var seq int64
		if err = tx.QueryRow(ctx, `SELECT seq FROM phara_board_comment_state WHERE board_id=$1::uuid AND generation=$2`, board, g).Scan(&seq); err != nil {
			return err
		}
		if seq >= maxCommentCommands {
			return ErrConflict
		}
		var revision int64
		var owner int64
		var resolved bool
		err = tx.QueryRow(ctx, `SELECT revision,creator_id,resolved FROM phara_board_comment_threads WHERE board_id=$1::uuid AND generation=$2 AND id=$3::uuid`, board, g, string(q.ThreadID)).Scan(&revision, &owner, &resolved)
		if q.Action == "create" {
			if err == nil {
				return ErrConflict
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			var count int
			if err = tx.QueryRow(ctx, `SELECT count(*) FROM phara_board_comment_threads WHERE board_id=$1::uuid AND generation=$2`, board, g).Scan(&count); err != nil {
				return err
			}
			if count >= maxCommentThreads {
				return ErrConflict
			}
			var x, y *float64
			if q.Anchor.ObjectID != "" {
				var valid bool
				if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM phara_board_objects WHERE board_id=$1::uuid AND id=$2::uuid AND deleted_at IS NULL AND kind IN ('frame','group','sticky','text','shape'))`, board, string(q.Anchor.ObjectID)).Scan(&valid); err != nil {
					return err
				}
				if !valid {
					return ErrForbidden
				}
			} else {
				x = &q.Anchor.Point.X
				y = &q.Anchor.Point.Y
			}
			if _, err = tx.Exec(ctx, `INSERT INTO phara_board_comment_threads(board_id,generation,id,creator_id,object_id,x,y,revision) VALUES($1::uuid,$2,$3::uuid,$4,NULLIF($5,'')::uuid,$6,$7,1)`, board, g, string(q.ThreadID), v.AccountID, string(q.Anchor.ObjectID), x, y); err != nil {
				return err
			}
			revision = 1
		} else {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrForbidden
			}
			if err != nil {
				return err
			}
			if revision != q.ExpectedRevision {
				return ErrConflict
			}
			if q.Action == "reply" && resolved {
				return ErrConflict
			}
			if q.Action == "resolve" || q.Action == "reopen" {
				if owner != v.AccountID && perm&Edit == 0 {
					return ErrForbidden
				}
				if resolved == (q.Action == "resolve") {
					return ErrConflict
				}
				resolved = q.Action == "resolve"
			}
			revision++
			if _, err = tx.Exec(ctx, `UPDATE phara_board_comment_threads SET revision=$4,resolved=$5 WHERE board_id=$1::uuid AND generation=$2 AND id=$3::uuid`, board, g, string(q.ThreadID), revision, resolved); err != nil {
				return err
			}
		}
		if q.Action == "create" || q.Action == "reply" {
			var total, threadCount int
			if err = tx.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE thread_id=$3::uuid) FROM phara_board_comment_messages WHERE board_id=$1::uuid AND generation=$2`, board, g, string(q.ThreadID)).Scan(&total, &threadCount); err != nil {
				return err
			}
			if total >= maxCommentMessages || threadCount >= maxThreadMessages {
				return ErrConflict
			}
		}
		seq++
		if _, err = tx.Exec(ctx, `INSERT INTO phara_board_comment_commands(board_id,generation,seq,actor_id,op_id,digest,thread_id,thread_revision,action) VALUES($1::uuid,$2,$3,$4,$5::uuid,$6,$7::uuid,$8,$9)`, board, g, seq, v.AccountID, string(q.OpID), digest[:], string(q.ThreadID), revision, q.Action); err != nil {
			return err
		}
		if q.Action == "create" || q.Action == "reply" {
			if _, err = tx.Exec(ctx, `INSERT INTO phara_board_comment_messages(board_id,generation,thread_id,seq,actor_id,body) VALUES($1::uuid,$2,$3::uuid,$4,$5,$6)`, board, g, string(q.ThreadID), seq, v.AccountID, q.Body); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE phara_board_comment_state SET seq=$3 WHERE board_id=$1::uuid AND generation=$2`, board, g, seq); err != nil {
			return err
		}
		ack = CommentReceipt{Seq: seq, ThreadID: q.ThreadID, Revision: revision, Action: q.Action}
		return nil
	})
	if err != nil {
		return CommentReceipt{}, err
	}
	return ack, nil
}

// A read is reauthorized on every page, including empty and historic cursors.
// Pinned commentSeq isolates pagination; board tombstones redact object anchors.
func (r *Repository) ReadComments(ctx context.Context, scope Scope, board ID, generation, commentSeq int64, thread, after ID, afterSeq int64, limit int) (CommentPage, error) {
	if (CommentReadRequest{BoardID: board, Generation: generation, CommentSeq: commentSeq, ThreadID: thread, After: after, AfterSeq: afterSeq, Limit: limit}).Validate() != nil {
		return CommentPage{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var page CommentPage
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		b, viewer, perm, err := r.commentScope(ctx, tx, scope, board, generation, false)
		if err != nil {
			return err
		}
		page.CanComment = perm&Comment != 0
		id, g := string(b.ID), b.Generation
		err = tx.QueryRow(ctx, `SELECT seq FROM phara_board_comment_state WHERE board_id=$1::uuid AND generation=$2`, id, g).Scan(&page.Seq)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if commentSeq > 0 && commentSeq != page.Seq {
			return ErrConflict
		}
		if thread == "" {
			rows, err := tx.Query(ctx, `SELECT t.id::text,t.creator_id,COALESCE(t.object_id::text,''),t.x,t.y,t.revision,t.resolved,COALESCE(o.deleted_at IS NULL AND o.kind IN ('frame','group','sticky','text','shape'),false) FROM phara_board_comment_threads t LEFT JOIN phara_board_objects o ON o.board_id=t.board_id AND o.id=t.object_id WHERE t.board_id=$1::uuid AND t.generation=$2 AND ($3='' OR t.id>NULLIF($3,'')::uuid) ORDER BY t.id LIMIT $4`, id, g, string(after), limit+1)
			if err != nil {
				return err
			}
			defer rows.Close()
			page.Threads = []CommentThread{}
			for rows.Next() {
				var t CommentThread
				var sid, oid string
				var x, y *float64
				var available bool
				if err = rows.Scan(&sid, &t.CreatorID, &oid, &x, &y, &t.Revision, &t.Resolved, &available); err != nil {
					return err
				}
				t.ID = ID(sid)
				t.CanResolve = page.CanComment && (viewer.AccountID == t.CreatorID || perm&Edit != 0)
				if oid != "" {
					if available {
						t.Anchor = &CommentAnchor{ObjectID: ID(oid)}
					} else {
						t.AnchorUnavailable = true
					}
				} else if x != nil && y != nil {
					t.Anchor = &CommentAnchor{Point: &CommentPoint{X: *x, Y: *y}}
				}
				if len(page.Threads) == limit {
					page.More = true
					break
				}
				page.Threads = append(page.Threads, t)
			}
			return rows.Err()
		}
		var present bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM phara_board_comment_threads WHERE board_id=$1::uuid AND generation=$2 AND id=$3::uuid)`, id, g, string(thread)).Scan(&present); err != nil {
			return err
		}
		if !present {
			return ErrForbidden
		}
		rows, err := tx.Query(ctx, `SELECT seq,actor_id,body,created_at FROM phara_board_comment_messages WHERE board_id=$1::uuid AND generation=$2 AND thread_id=$3::uuid AND seq>$4 ORDER BY seq LIMIT $5`, id, g, string(thread), afterSeq, limit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		page.Messages = []CommentMessage{}
		for rows.Next() {
			var m CommentMessage
			if err = rows.Scan(&m.Seq, &m.ActorID, &m.Body, &m.CreatedAt); err != nil {
				return err
			}
			if len(page.Messages) == limit {
				page.More = true
				break
			}
			page.Messages = append(page.Messages, m)
		}
		return rows.Err()
	})
	if err != nil {
		return CommentPage{}, err
	}
	return page, nil
}
