package auth

import (
	"errors"
	"net/http"
	"phara/internal/visualboard"
)

type boardWorkflowApply func(*http.Request, visualboard.Scope, visualboard.WorkflowTemplateRequest) (visualboard.StructuralAck, error)
type boardWorkflowWire struct {
	Template   string         `json:"template"`
	Protocol   *int           `json:"protocol"`
	BoardID    visualboard.ID `json:"boardId"`
	Generation *int64         `json:"generation"`
	BaseSeq    *int64         `json:"baseSeq"`
	ClientID   visualboard.ID `json:"clientId"`
	OpID       visualboard.ID `json:"opId"`
	X          *float64       `json:"x"`
	Y          *float64       `json:"y"`
	FrameID    visualboard.ID `json:"frameId"`
	FirstID    visualboard.ID `json:"firstId"`
	SecondID   visualboard.ID `json:"secondId"`
	ArrowID    visualboard.ID `json:"arrowId"`
}

var boardWorkflowKeys = map[string]bool{"template": true, "protocol": true, "boardId": true, "generation": true, "baseSeq": true, "clientId": true, "opId": true, "x": true, "y": true, "frameId": true, "firstId": true, "secondId": true, "arrowId": true}

func (w boardWorkflowWire) domain() (visualboard.WorkflowTemplateRequest, error) {
	if w.Template != "workflow-v1" || w.Protocol == nil || w.Generation == nil || w.BaseSeq == nil || w.X == nil || w.Y == nil {
		return visualboard.WorkflowTemplateRequest{}, visualboard.ErrInvalid
	}
	q := visualboard.WorkflowTemplateRequest{Operation: visualboard.OperationIdentity{Protocol: *w.Protocol, BoardID: w.BoardID, Generation: *w.Generation, BaseSeq: *w.BaseSeq, ClientID: w.ClientID, OpID: w.OpID}, X: *w.X, Y: *w.Y, FrameID: w.FrameID, FirstID: w.FirstID, SecondID: w.SecondID, ArrowID: w.ArrowID}
	return q, q.Validate()
}
func validWorkflowAck(a visualboard.StructuralAck, q visualboard.WorkflowTemplateRequest) bool {
	op := q.Operation
	if a.OpID != op.OpID || a.Generation != op.Generation || a.Seq != op.BaseSeq+1 || a.Seq > visualboard.MaxWireInteger || len(a.Targets) != 4 {
		return false
	}
	for i, id := range []visualboard.ID{q.FrameID, q.FirstID, q.SecondID, q.ArrowID} {
		if a.Targets[i] != (visualboard.TargetResult{ID: id, Revision: 1, Action: visualboard.Created}) {
			return false
		}
	}
	return true
}

// Distinct unregistered template-only mutation. No generic mixed operations,
// source bindings, caller-defined content, or structural receipt relaxation.
func (s *Service) boardWorkflowHandler(enabled bool) http.HandlerFunc {
	return boardWorkflowHTTP(enabled, s.origin, s.requireAccount, func(r *http.Request, scope visualboard.Scope, q visualboard.WorkflowTemplateRequest) (visualboard.StructuralAck, error) {
		repo, e := s.boardRepository(r, scope)
		if e != nil {
			return visualboard.StructuralAck{}, e
		}
		return repo.ApplyWorkflowTemplate(r.Context(), scope, q)
	})
}
func boardWorkflowHTTP(enabled bool, origin string, authorize boardSnapshotAuth, apply boardWorkflowApply) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		unavailable := func() { respond(w, 404, map[string]string{"error": "board"}) }
		invalid := func() { respond(w, 400, map[string]string{"error": "board-request"}) }
		if !enabled || origin == "" || authorize == nil || apply == nil {
			unavailable()
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			respond(w, 405, map[string]string{"error": "method"})
			return
		}
		if origins := r.Header.Values("Origin"); len(origins) != 1 || origins[0] != origin {
			respond(w, 403, map[string]string{"error": "origin"})
			return
		}
		if len(r.Header.Values("Authorization")) != 0 {
			invalidCredentials(w)
			return
		}
		if r.URL.RawQuery != "" || r.URL.ForceQuery {
			invalid()
			return
		}
		space, ok := boardSnapshotInteger(r.PathValue("space"), 1)
		if !ok {
			invalid()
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
		var wire boardWorkflowWire
		if !readBoardTypedJSON(w, r, &wire, 2048, boardWorkflowKeys) {
			return
		}
		q, e := wire.domain()
		if e != nil {
			invalid()
			return
		}
		a, e := apply(r, visualboard.Scope{AccountID: account.ID, SpaceID: space}, q)
		switch {
		case errors.Is(e, errBoardSession):
			invalidCredentials(w)
			return
		case errors.Is(e, visualboard.ErrForbidden):
			unavailable()
			return
		case errors.Is(e, visualboard.ErrConflict):
			respond(w, 409, map[string]string{"error": "board-operation-conflict"})
			return
		case errors.Is(e, visualboard.ErrInvalid):
			invalid()
			return
		case e != nil:
			internalError(w, e)
			return
		}
		if !validWorkflowAck(a, q) {
			internalError(w, visualboard.ErrInvalid)
			return
		}
		respond(w, 200, a)
	}
}
