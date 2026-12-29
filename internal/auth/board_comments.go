package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"phara/internal/visualboard"
)

// Factory only: absent from Service.Register; no deployed schema/config switch.
type boardCommentRead func(*http.Request, visualboard.Scope, visualboard.CommentReadRequest) (visualboard.CommentPage, error)
type boardCommentApply func(*http.Request, visualboard.Scope, visualboard.CommentRequest) (visualboard.CommentReceipt, error)

func (s *Service) boardCommentsHandler(enabled bool) http.HandlerFunc {
	return boardCommentsHTTP(enabled, s.origin, s.requireAccount, func(r *http.Request, scope visualboard.Scope, q visualboard.CommentReadRequest) (visualboard.CommentPage, error) {
		repo, err := s.boardRepository(r, scope)
		if err != nil {
			return visualboard.CommentPage{}, err
		}
		return repo.ReadComments(r.Context(), scope, q.BoardID, q.Generation, q.CommentSeq, q.ThreadID, q.After, q.AfterSeq, q.Limit)
	}, func(r *http.Request, scope visualboard.Scope, q visualboard.CommentRequest) (visualboard.CommentReceipt, error) {
		repo, err := s.boardRepository(r, scope)
		if err != nil {
			return visualboard.CommentReceipt{}, err
		}
		return repo.ApplyComment(r.Context(), scope, q)
	})
}

var commentKeys = map[string]bool{"boardId": true, "generation": true, "opId": true, "threadId": true, "action": true, "expectedRevision": true, "anchor": true, "objectId": true, "point": true, "x": true, "y": true, "body": true}

type wireCommentPoint struct{ X, Y *float64 }
type wireCommentAnchor struct {
	ObjectID *visualboard.ID   `json:"objectId"`
	Point    *wireCommentPoint `json:"point"`
}
type wireComment struct {
	BoardID    visualboard.ID     `json:"boardId"`
	Generation *int64             `json:"generation"`
	OpID       visualboard.ID     `json:"opId"`
	ThreadID   visualboard.ID     `json:"threadId"`
	Action     string             `json:"action"`
	Expected   *int64             `json:"expectedRevision"`
	Anchor     *wireCommentAnchor `json:"anchor"`
	Body       string             `json:"body"`
}

func (w wireComment) domain() (visualboard.CommentRequest, error) {
	q := visualboard.CommentRequest{BoardID: w.BoardID, OpID: w.OpID, ThreadID: w.ThreadID, Action: w.Action, Body: w.Body}
	if w.Generation == nil || w.Expected == nil {
		return q, visualboard.ErrInvalid
	}
	q.Generation = *w.Generation
	q.ExpectedRevision = *w.Expected
	if w.Anchor != nil {
		q.Anchor = &visualboard.CommentAnchor{}
		if w.Anchor.ObjectID != nil {
			if !w.Anchor.ObjectID.Valid() {
				return q, visualboard.ErrInvalid
			}
			q.Anchor.ObjectID = *w.Anchor.ObjectID
		}
		if w.Anchor.Point != nil {
			if w.Anchor.Point.X == nil || w.Anchor.Point.Y == nil {
				return q, visualboard.ErrInvalid
			}
			q.Anchor.Point = &visualboard.CommentPoint{X: *w.Anchor.Point.X, Y: *w.Anchor.Point.Y}
		}
	}
	return q, q.Validate()
}
func parseCommentQuery(raw string) (visualboard.CommentReadRequest, bool) {
	q := visualboard.CommentReadRequest{Limit: visualboard.MaxCommentPage}
	if len(raw) > 512 {
		return q, false
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return q, false
	}
	for k, v := range values {
		if len(v) != 1 || v[0] == "" {
			return q, false
		}
		value := v[0]
		switch k {
		case "boardId":
			q.BoardID = visualboard.ID(value)
		case "threadId":
			q.ThreadID = visualboard.ID(value)
		case "after":
			q.After = visualboard.ID(value)
		case "generation", "commentSeq", "afterSeq", "limit":
			min := int64(0)
			if k == "generation" || k == "limit" {
				min = 1
			}
			n, ok := boardSnapshotInteger(value, min)
			if !ok {
				return q, false
			}
			switch k {
			case "generation":
				q.Generation = n
			case "commentSeq":
				q.CommentSeq = n
			case "afterSeq":
				q.AfterSeq = n
			case "limit":
				if n > visualboard.MaxCommentPage {
					return q, false
				}
				q.Limit = int(n)
			}
		default:
			return q, false
		}
	}
	return q, q.Validate() == nil
}
func boardCommentsHTTP(enabled bool, origin string, authorize boardSnapshotAuth, read boardCommentRead, apply boardCommentApply) http.HandlerFunc {
	unavailable := func(w http.ResponseWriter) { respond(w, http.StatusNotFound, map[string]string{"error": "board"}) }
	invalid := func(w http.ResponseWriter) {
		respond(w, http.StatusBadRequest, map[string]string{"error": "board-request"})
	}
	failure := func(w http.ResponseWriter, err error) {
		switch {
		case errors.Is(err, errBoardSession):
			invalidCredentials(w)
		case errors.Is(err, visualboard.ErrForbidden):
			unavailable(w)
		case errors.Is(err, visualboard.ErrConflict):
			respond(w, http.StatusConflict, map[string]string{"error": "board-comment-conflict"})
		case errors.Is(err, visualboard.ErrInvalid):
			invalid(w)
		default:
			internalError(w, err)
		}
	}
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !enabled || origin == "" || authorize == nil || read == nil || apply == nil {
			unavailable(w)
			return
		}
		post := r.Method == http.MethodPost
		if !post && r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET, POST")
			respond(w, http.StatusMethodNotAllowed, map[string]string{"error": "method"})
			return
		}
		origins := r.Header.Values("Origin")
		if len(origins) > 1 || len(origins) == 1 && origins[0] != origin || post && len(origins) != 1 {
			respond(w, http.StatusForbidden, map[string]string{"error": "origin"})
			return
		}
		if len(r.Header.Values("Authorization")) != 0 {
			invalidCredentials(w)
			return
		}
		space, ok := boardSnapshotInteger(r.PathValue("space"), 1)
		if !ok {
			invalid(w)
			return
		}
		account, ok := authorize(w, r)
		if !ok {
			return
		}
		if account.ID < 1 || account.ID > visualboard.MaxWireInteger {
			invalidCredentials(w)
			return
		}
		scope := visualboard.Scope{AccountID: account.ID, SpaceID: space}
		if post {
			if r.URL.RawQuery != "" || r.URL.ForceQuery {
				invalid(w)
				return
			}
			var wire wireComment
			if !readBoardTypedJSON(w, r, &wire, 16<<10, commentKeys) {
				return
			}
			q, err := wire.domain()
			if err != nil {
				invalid(w)
				return
			}
			ack, err := apply(r, scope, q)
			if err != nil {
				failure(w, err)
				return
			}
			if ack.Validate(q) != nil {
				internalError(w, visualboard.ErrInvalid)
				return
			}
			respond(w, http.StatusOK, struct {
				BoardID    visualboard.ID `json:"boardId"`
				Generation int64          `json:"generation"`
				OpID       visualboard.ID `json:"opId"`
				visualboard.CommentReceipt
			}{q.BoardID, q.Generation, q.OpID, ack})
			return
		}
		if r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			invalid(w)
			return
		}
		q, ok := parseCommentQuery(r.URL.RawQuery)
		if !ok {
			invalid(w)
			return
		}
		p, err := read(r, scope, q)
		if err != nil {
			failure(w, err)
			return
		}
		if p.Validate(q) != nil {
			internalError(w, visualboard.ErrInvalid)
			return
		}
		raw, err := json.Marshal(struct {
			BoardID    visualboard.ID               `json:"boardId"`
			Generation int64                        `json:"generation"`
			ThreadID   visualboard.ID               `json:"threadId,omitempty"`
			Seq        int64                        `json:"seq"`
			CanComment bool                         `json:"canComment"`
			Threads    []visualboard.CommentThread  `json:"threads"`
			Messages   []visualboard.CommentMessage `json:"messages"`
			More       bool                         `json:"more"`
		}{q.BoardID, q.Generation, q.ThreadID, p.Seq, p.CanComment, p.Threads, p.Messages, p.More})
		if err != nil || len(raw)+1 > 512<<10 {
			internalError(w, visualboard.ErrInvalid)
			return
		}
		respond(w, http.StatusOK, json.RawMessage(raw))
	}
}
