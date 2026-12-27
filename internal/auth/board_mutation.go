package auth

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"unicode/utf8"

	"phara/internal/visualboard"
)

const maxBoardMutationBytes = 512 << 10
const maxBoardOpenBytes = 1024

type boardMutationAction string

const (
	boardOpenAction  boardMutationAction = "open"
	boardApplyAction boardMutationAction = "ops"
)

type boardOpen func(*http.Request, visualboard.Scope) (visualboard.Board, error)
type boardApply func(*http.Request, visualboard.Scope, visualboard.StructuralRequest) (visualboard.StructuralAck, error)

// Factory only: not registered, no environment switch, no production routes.
// A future reviewed enable must satisfy existing migration/recovery gates and
// actual workspace auth/concurrency tests. Uses the identical live session,
// workspace membership and policy adapter as the read contract.
func (s *Service) boardMutationHandler(enabled bool, action boardMutationAction) http.HandlerFunc {
	return boardMutationHTTP(enabled, s.origin, action, s.requireAccount,
		func(r *http.Request, scope visualboard.Scope) (visualboard.Board, error) {
			repo, err := s.boardRepository(r, scope)
			if err != nil {
				return visualboard.Board{}, err
			}
			return repo.Open(r.Context(), scope)
		},
		func(r *http.Request, scope visualboard.Scope, req visualboard.StructuralRequest) (visualboard.StructuralAck, error) {
			repo, err := s.boardRepository(r, scope)
			if err != nil {
				return visualboard.StructuralAck{}, err
			}
			return repo.Apply(r.Context(), scope, req)
		})
}

type boardWireGeometry struct {
	X        *float64 `json:"x"`
	Y        *float64 `json:"y"`
	Width    *float64 `json:"width"`
	Height   *float64 `json:"height"`
	Rotation *float64 `json:"rotation"`
}
type boardWireChange struct {
	Action   string             `json:"action"`
	ID       visualboard.ID     `json:"id"`
	Expected *int64             `json:"expectedRevision"`
	Kind     visualboard.Kind   `json:"kind"`
	ParentID *visualboard.ID    `json:"parentId"`
	Geometry *boardWireGeometry `json:"geometry"`
}
type boardWireOperation struct {
	Protocol   *int              `json:"protocol"`
	BoardID    visualboard.ID    `json:"boardId"`
	Generation *int64            `json:"generation"`
	BaseSeq    *int64            `json:"baseSeq"`
	ClientID   visualboard.ID    `json:"clientId"`
	OpID       visualboard.ID    `json:"opId"`
	Operations []boardWireChange `json:"operations"`
}

func (wire boardWireOperation) domain() (visualboard.StructuralRequest, error) {
	if wire.Protocol == nil || wire.Generation == nil || wire.BaseSeq == nil || len(wire.Operations) < 1 || len(wire.Operations) > visualboard.MaxOperationTargets {
		return visualboard.StructuralRequest{}, visualboard.ErrInvalid
	}
	result := visualboard.StructuralRequest{Operation: visualboard.OperationIdentity{Protocol: *wire.Protocol, BoardID: wire.BoardID, Generation: *wire.Generation, BaseSeq: *wire.BaseSeq, ClientID: wire.ClientID, OpID: wire.OpID}, Changes: make([]visualboard.StructuralChange, 0, len(wire.Operations))}
	for _, change := range wire.Operations {
		g := change.Geometry
		if change.Expected == nil || g == nil || g.X == nil || g.Y == nil || g.Width == nil || g.Height == nil || g.Rotation == nil {
			return visualboard.StructuralRequest{}, visualboard.ErrInvalid
		}
		var action visualboard.ResultAction
		switch change.Action {
		case "create":
			action = visualboard.Created
		case "update":
			action = visualboard.Updated
		default:
			return visualboard.StructuralRequest{}, visualboard.ErrInvalid
		}
		var parent visualboard.ID
		if change.ParentID != nil {
			parent = *change.ParentID
			if !parent.Valid() || parent == change.ID {
				return visualboard.StructuralRequest{}, visualboard.ErrInvalid
			}
		}
		result.Changes = append(result.Changes, visualboard.StructuralChange{Action: action, ID: change.ID, Expected: *change.Expected, Kind: change.Kind, ParentID: parent, Geometry: visualboard.Geometry{X: *g.X, Y: *g.Y, Width: *g.Width, Height: *g.Height, Rotation: *g.Rotation}})
	}
	if err := result.Validate(); err != nil {
		return visualboard.StructuralRequest{}, err
	}
	return result, nil
}

// Decoder.DisallowUnknownFields alone accepts duplicate JSON object keys and
// case-insensitive matches. This bounded structural token pass rejects both,
// including escaped duplicate keys, before decoding into the exact typed DTO.
var boardWireKeys = map[string]bool{"protocol": true, "boardId": true, "generation": true, "baseSeq": true, "clientId": true, "opId": true, "operations": true, "action": true, "id": true, "expectedRevision": true, "kind": true, "parentId": true, "geometry": true, "x": true, "y": true, "width": true, "height": true, "rotation": true}

func boardJSONValue(dec *json.Decoder, depth int, keys map[string]bool) bool {
	if depth > 8 {
		return false
	}
	token, err := dec.Token()
	if err != nil {
		return false
	}
	if depth == 0 && token != json.Delim('{') {
		return false
	}
	switch token {
	case json.Delim('{'):
		seen := make(map[string]bool)
		for dec.More() {
			keyToken, err := dec.Token()
			if err != nil {
				return false
			}
			key, ok := keyToken.(string)
			if !ok || seen[key] || !keys[key] {
				return false
			}
			seen[key] = true
			if !boardJSONValue(dec, depth+1, keys) {
				return false
			}
		}
		end, err := dec.Token()
		return err == nil && end == json.Delim('}')
	case json.Delim('['):
		count := 0
		for dec.More() {
			count++
			if count > visualboard.MaxOperationTargets || !boardJSONValue(dec, depth+1, keys) {
				return false
			}
		}
		end, err := dec.Token()
		return err == nil && end == json.Delim(']')
	case json.Delim('}'), json.Delim(']'):
		return false
	default:
		return true
	}
}
func readBoardMutationJSON(w http.ResponseWriter, r *http.Request, target any, maxBytes int64) bool {
	return readBoardTypedJSON(w, r, target, maxBytes, boardWireKeys)
}
func readBoardTypedJSON(w http.ResponseWriter, r *http.Request, target any, maxBytes int64, keys map[string]bool) bool {
	contentTypes := r.Header.Values("Content-Type")
	if len(contentTypes) != 1 {
		respond(w, http.StatusUnsupportedMediaType, map[string]string{"error": "json"})
		return false
	}
	media, params, err := mime.ParseMediaType(contentTypes[0])
	if err != nil || media != "application/json" {
		respond(w, http.StatusUnsupportedMediaType, map[string]string{"error": "json"})
		return false
	}
	for key, value := range params {
		if key != "charset" || !strings.EqualFold(value, "utf-8") {
			respond(w, http.StatusUnsupportedMediaType, map[string]string{"error": "json"})
			return false
		}
	}
	if r.ContentLength > maxBytes {
		respond(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "board-request"})
		return false
	}
	if r.Body == nil {
		respond(w, http.StatusBadRequest, map[string]string{"error": "board-request"})
		return false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			respond(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "board-request"})
		} else {
			respond(w, http.StatusBadRequest, map[string]string{"error": "board-request"})
		}
		return false
	}
	invalid := func() bool {
		respond(w, http.StatusBadRequest, map[string]string{"error": "board-request"})
		return false
	}
	if !utf8.Valid(raw) {
		return invalid()
	}
	tokens := json.NewDecoder(bytes.NewReader(raw))
	tokens.UseNumber()
	if !boardJSONValue(tokens, 0, keys) {
		return invalid()
	}
	if _, err = tokens.Token(); err != io.EOF {
		return invalid()
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(target) != nil || decoder.Decode(new(any)) != io.EOF {
		return invalid()
	}
	return true
}

func validBoardOpenResult(b visualboard.Board, spaceID int64) bool {
	return b.Validate() == nil && b.SpaceID == spaceID && b.Generation <= visualboard.MaxWireInteger && b.Revision <= visualboard.MaxWireInteger
}
func validBoardAck(ack visualboard.StructuralAck, req visualboard.StructuralRequest) bool {
	op := req.Operation
	if ack.OpID != op.OpID || ack.Generation != op.Generation || ack.Seq <= op.BaseSeq || ack.Seq > visualboard.MaxWireInteger || len(ack.Targets) != len(req.Changes) {
		return false
	}
	for i, result := range ack.Targets {
		c := req.Changes[i]
		if result.ID != c.ID || result.Revision != c.Expected+1 || result.Action != c.Action {
			return false
		}
	}
	return true
}

func boardMutationHTTP(enabled bool, origin string, action boardMutationAction, authorize boardSnapshotAuth, open boardOpen, apply boardApply) http.HandlerFunc {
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
			respond(w, http.StatusConflict, map[string]string{"error": "board-operation-conflict"})
		case errors.Is(err, visualboard.ErrInvalid):
			invalid(w)
		default:
			internalError(w, err)
		}
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if !enabled || origin == "" || authorize == nil || (action != boardOpenAction && action != boardApplyAction) || (action == boardOpenAction && open == nil) || (action == boardApplyAction && apply == nil) {
			unavailable(w)
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			respond(w, http.StatusMethodNotAllowed, map[string]string{"error": "method"})
			return
		}
		// Same exact CSRF guard as Service.sameOrigin for all unsafe requests.
		if origins := r.Header.Values("Origin"); len(origins) != 1 || origins[0] != origin {
			respond(w, http.StatusForbidden, map[string]string{"error": "origin"})
			return
		}
		if len(r.Header.Values("Authorization")) != 0 {
			invalidCredentials(w)
			return
		}
		if r.URL.RawQuery != "" || r.URL.ForceQuery {
			invalid(w)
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
		if account.ID <= 0 {
			invalidCredentials(w)
			return
		}
		scope := visualboard.Scope{AccountID: account.ID, SpaceID: space}
		switch action {
		case boardOpenAction:
			var body struct{}
			if !readBoardMutationJSON(w, r, &body, maxBoardOpenBytes) {
				return
			}
			result, err := open(r, scope)
			if err != nil {
				failure(w, err)
				return
			}
			if !validBoardOpenResult(result, space) {
				internalError(w, visualboard.ErrInvalid)
				return
			}
			respond(w, http.StatusOK, result)
		case boardApplyAction:
			var wire boardWireOperation
			if !readBoardMutationJSON(w, r, &wire, maxBoardMutationBytes) {
				return
			}
			req, err := wire.domain()
			if err != nil {
				invalid(w)
				return
			}
			result, err := apply(r, scope, req)
			if err != nil {
				failure(w, err)
				return
			}
			if !validBoardAck(result, req) {
				internalError(w, visualboard.ErrInvalid)
				return
			}
			respond(w, http.StatusOK, result)
		}
	}
}
