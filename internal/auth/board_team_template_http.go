package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"phara/internal/visualboard"
	"strconv"
)

type boardTeamAction string

const (
	teamCatalog  boardTeamAction = "catalog"
	teamRead     boardTeamAction = "read"
	teamWithdraw boardTeamAction = "withdraw"
	teamTransfer boardTeamAction = "transfer"
	teamPreview  boardTeamAction = "preview-capture"
	teamSave     boardTeamAction = "save-capture"
)

type boardTeamQuery struct {
	board, id        visualboard.ID
	generation, team int64
}

func parseBoardTeamQuery(raw string, read bool) (boardTeamQuery, bool) {
	var q boardTeamQuery
	if len(raw) > 512 {
		return q, false
	}
	v, e := url.ParseQuery(raw)
	if e != nil {
		return q, false
	}
	for k, values := range v {
		if len(values) != 1 || values[0] == "" {
			return q, false
		}
		switch k {
		case "boardId":
			q.board = visualboard.ID(values[0])
		case "templateId":
			q.id = visualboard.ID(values[0])
		case "generation":
			n, ok := boardSnapshotInteger(values[0], 1)
			if !ok {
				return q, false
			}
			q.generation = n
		case "teamId":
			n, ok := boardSnapshotInteger(values[0], 1)
			if !ok {
				return q, false
			}
			q.team = n
		default:
			return q, false
		}
	}
	return q, q.board.Valid() && q.generation > 0 && q.team > 0 && (read && q.id.Valid() || !read && q.id == "")
}

type boardTeamWithdrawWire struct {
	BoardID      visualboard.ID `json:"boardId"`
	TemplateID   visualboard.ID `json:"templateId"`
	Generation   int64          `json:"generation"`
	TeamID       int64          `json:"teamId"`
	LayoutSHA256 string         `json:"layoutSha256"`
	Confirm      bool           `json:"confirm"`
}

var teamWithdrawKeys = map[string]bool{"boardId": true, "templateId": true, "generation": true, "teamId": true, "layoutSha256": true, "confirm": true}

type boardTeamTransferWire struct {
	SourceBoardID        visualboard.ID   `json:"sourceBoardId"`
	TemplateID           visualboard.ID   `json:"templateId"`
	SourceGeneration     int64            `json:"sourceGeneration"`
	SourceRevision       int64            `json:"sourceRevision"`
	TeamID               int64            `json:"teamId"`
	LayoutSHA256         string           `json:"layoutSha256"`
	DestinationSpaceID   int64            `json:"destinationSpaceId"`
	BoardID              visualboard.ID   `json:"boardId"`
	Protocol             int              `json:"protocol"`
	Generation           int64            `json:"generation"`
	BaseSeq              *int64           `json:"baseSeq"`
	ClientID             visualboard.ID   `json:"clientId"`
	OpID                 visualboard.ID   `json:"opId"`
	X                    *float64         `json:"x"`
	Y                    *float64         `json:"y"`
	FreshIDs             []visualboard.ID `json:"freshIds"`
	ShareIntoDestination bool             `json:"shareIntoDestination"`
}

var teamTransferKeys = map[string]bool{"sourceBoardId": true, "templateId": true, "sourceGeneration": true, "sourceRevision": true, "teamId": true, "layoutSha256": true, "destinationSpaceId": true, "boardId": true, "protocol": true, "generation": true, "baseSeq": true, "clientId": true, "opId": true, "x": true, "y": true, "freshIds": true, "shareIntoDestination": true}

func (w boardTeamTransferWire) domain() (visualboard.TeamTemplateTransfer, error) {
	if w.BaseSeq == nil || w.X == nil || w.Y == nil || w.DestinationSpaceID < 1 || w.DestinationSpaceID > visualboard.MaxWireInteger {
		return visualboard.TeamTemplateTransfer{}, visualboard.ErrInvalid
	}
	q := visualboard.TeamTemplateTransfer{SourceBoardID: w.SourceBoardID, TemplateID: w.TemplateID, SourceGeneration: w.SourceGeneration, SourceRevision: w.SourceRevision, TeamID: w.TeamID, LayoutSHA256: w.LayoutSHA256, Operation: visualboard.OperationIdentity{Protocol: w.Protocol, BoardID: w.BoardID, Generation: w.Generation, BaseSeq: *w.BaseSeq, ClientID: w.ClientID, OpID: w.OpID}, X: *w.X, Y: *w.Y, FreshIDs: w.FreshIDs, ShareIntoDestination: w.ShareIntoDestination}
	return q, q.Validate()
}
func validTeamTransferAck(a visualboard.StructuralAck, q visualboard.TeamTemplateTransfer) bool {
	if a.OpID != q.Operation.OpID || a.Generation != q.Operation.Generation || a.Seq != q.Operation.BaseSeq+1 || a.Seq > visualboard.MaxWireInteger || len(a.Targets) != len(q.FreshIDs) {
		return false
	}
	for i, id := range q.FreshIDs {
		if a.Targets[i] != (visualboard.TargetResult{ID: id, Revision: 1, Action: visualboard.Created}) {
			return false
		}
	}
	return true
}

// Four explicit test-only actions, never registered on Service.Register.
// No discovery, export, arbitrary source locator, save or generic mutation.
func (s *Service) boardTeamTemplateHandler(enabled bool, action boardTeamAction) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		deny := func() { respond(w, 404, map[string]string{"error": "board"}) }
		invalid := func() { respond(w, 400, map[string]string{"error": "board-request"}) }
		fail := func(e error) {
			switch {
			case errors.Is(e, errBoardSession):
				invalidCredentials(w)
			case errors.Is(e, visualboard.ErrForbidden):
				deny()
			case errors.Is(e, visualboard.ErrConflict):
				respond(w, 409, map[string]string{"error": "board-operation-conflict"})
			case errors.Is(e, visualboard.ErrInvalid):
				invalid()
			default:
				internalError(w, e)
			}
		}
		if !enabled || s.origin == "" || (action != teamCatalog && action != teamRead && action != teamWithdraw && action != teamTransfer && action != teamPreview && action != teamSave) {
			deny()
			return
		}
		method := http.MethodGet
		if action == teamWithdraw || action == teamTransfer || action == teamSave {
			method = http.MethodPost
		}
		if r.Method != method {
			w.Header().Set("Allow", method)
			respond(w, 405, map[string]string{"error": "method"})
			return
		}
		origins := r.Header.Values("Origin")
		if len(origins) > 1 || len(origins) == 1 && origins[0] != s.origin || method == http.MethodPost && len(origins) != 1 {
			respond(w, 403, map[string]string{"error": "origin"})
			return
		}
		if len(r.Header.Values("Authorization")) != 0 {
			invalidCredentials(w)
			return
		}
		if method == http.MethodGet && (r.ContentLength != 0 || len(r.TransferEncoding) != 0) || method == http.MethodPost && (r.URL.RawQuery != "" || r.URL.ForceQuery) {
			invalid()
			return
		}
		space, ok := boardSnapshotInteger(r.PathValue("space"), 1)
		if !ok {
			invalid()
			return
		}
		account, ok := s.requireAccount(w, r)
		if !ok {
			return
		}
		actors := r.Header.Values("X-Phara-Account")
		if account.ID < 1 || account.ID > visualboard.MaxWireInteger || len(actors) != 1 || actors[0] != strconv.FormatInt(account.ID, 10) {
			invalidCredentials(w)
			return
		}
		scope := visualboard.Scope{AccountID: account.ID, SpaceID: space}
		var result any
		switch action {
		case teamCatalog, teamRead:
			q, ok := parseBoardTeamQuery(r.URL.RawQuery, action == teamRead)
			if !ok {
				invalid()
				return
			}
			repo, e := s.boardRepository(r, scope)
			if e != nil {
				fail(e)
				return
			}
			if action == teamRead {
				item, e := repo.ReadTeamTemplate(r.Context(), scope, q.board, q.generation, q.team, q.id)
				if e != nil {
					fail(e)
					return
				}
				result = item
			} else {
				items, e := repo.ListTeamTemplates(r.Context(), scope, q.board, q.generation, q.team)
				if e != nil {
					fail(e)
					return
				}
				result = struct {
					Items []visualboard.TeamTemplateCatalogEntry `json:"items"`
				}{items}
			}
		case teamPreview:
			q, ok := parseTeamCapturePreview(r.URL.RawQuery)
			if !ok {
				invalid()
				return
			}
			repo, e := s.boardRepository(r, scope)
			if e != nil {
				fail(e)
				return
			}
			preview, e := repo.PreviewTeamTemplate(r.Context(), scope, q)
			if e != nil {
				fail(e)
				return
			}
			result = preview
		case teamSave:
			var wire boardTeamSaveWire
			if !readBoardTypedJSON(w, r, &wire, 4096, teamSaveKeys) {
				return
			}
			q := visualboard.TeamTemplateRequest{BoardID: wire.BoardID, FrameID: wire.FrameID, TemplateID: wire.TemplateID, Generation: wire.Generation, Revision: wire.Revision, TeamID: wire.TeamID, Name: wire.Name, IncludeText: wire.IncludeText, ShareNativeContent: wire.Confirm, ExpectedLayoutSHA256: wire.LayoutSHA256}
			if q.ExpectedLayoutSHA256 == "" || q.Validate() != nil {
				invalid()
				return
			}
			repo, e := s.boardRepository(r, scope)
			if e != nil {
				fail(e)
				return
			}
			meta, e := repo.SaveTeamTemplate(r.Context(), scope, q)
			if e != nil {
				fail(e)
				return
			}
			result = meta
		case teamWithdraw:
			var wire boardTeamWithdrawWire
			if !readBoardTypedJSON(w, r, &wire, 2048, teamWithdrawKeys) {
				return
			}
			q := visualboard.TeamTemplateWithdrawRequest{BoardID: wire.BoardID, TemplateID: wire.TemplateID, Generation: wire.Generation, TeamID: wire.TeamID, LayoutSHA256: wire.LayoutSHA256, Confirm: wire.Confirm}
			if q.Validate() != nil {
				invalid()
				return
			}
			repo, e := s.boardRepository(r, scope)
			if e != nil {
				fail(e)
				return
			}
			if e = repo.WithdrawTeamTemplate(r.Context(), scope, q); e != nil {
				fail(e)
				return
			}
			w.WriteHeader(204)
			return
		case teamTransfer:
			var wire boardTeamTransferWire
			if !readBoardTypedJSON(w, r, &wire, 16<<10, teamTransferKeys) {
				return
			}
			q, e := wire.domain()
			if e != nil || wire.DestinationSpaceID == space {
				invalid()
				return
			}
			a, e := s.applyBoardTeamTransfer(r, scope, visualboard.Scope{AccountID: account.ID, SpaceID: wire.DestinationSpaceID}, q)
			if e != nil {
				fail(e)
				return
			}
			if !validTeamTransferAck(a, q) {
				internalError(w, visualboard.ErrInvalid)
				return
			}
			result = a
		}
		raw, e := json.Marshal(result)
		if e != nil || len(raw)+1 > visualboard.MaxTeamTemplateBytes+4096 {
			internalError(w, visualboard.ErrInvalid)
			return
		}
		respond(w, 200, json.RawMessage(raw))
	}
}
