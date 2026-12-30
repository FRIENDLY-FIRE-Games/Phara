package visualboard

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Draft HTTP polling transport, not WebSocket. The only caller selecting the
// real session adapter is an unregistered factory in internal/auth. These
// identities are trusted server-only values, NEVER accepted from JSON.
type LiveIdentity struct {
	AccountID  int64
	SessionKey [32]byte
}
type LiveHTTPAuth func(http.ResponseWriter, *http.Request) (LiveIdentity, bool)
type LiveHTTPRepository func(*http.Request, Scope) (*Repository, error)
type LiveHTTPPeerCheck func(context.Context, pgx.Tx, Scope, LiveIdentity) (Viewer, error)
type LiveHTTPConfig struct {
	Enabled         bool
	AllowRootCreate bool
	AllowRootLabel  bool
	AllowRootDelete bool
	AllowConnectorCreate bool
	AllowConnectorMutation bool
	AllowConnectorReanchor bool
	AllowChildCreate bool
	AllowLeafReparent bool
	AllowLeafGroup bool
	AllowLeafUngroup bool
	AllowLeafInverse bool
	ReportHead      bool // current durable scope/revision/access on presence only
	Origin          string
	Board           Board
	Hub             *Collaboration
	Now             func() time.Time
	Authorize       LiveHTTPAuth
	Repository      LiveHTTPRepository
	CheckPeer       LiveHTTPPeerCheck
	SessionExpired  func(error) bool
}

type livePeer struct {
	identity           LiveIdentity
	connection, client ID
	participant        uint64
	lastPresence       uint64
	expires, last      time.Time
	busy               bool
}
type liveHTTP struct {
	cfg    LiveHTTPConfig
	mu     sync.Mutex
	peers  map[ID]*livePeer
	slots  chan struct{}
	rateAt time.Time
	tokens float64
}
type liveCursor struct{ X, Y *float64 }
type livePresenterCamera struct{ X, Y, Scale *float64 }
type livePresenterUpdate struct {
	Session *uint64              `json:"session"`
	Camera  *livePresenterCamera `json:"camera"`
}

func (p *livePresenterCamera) domain() (PresenterCamera, bool) {
	if p == nil || p.X == nil || p.Y == nil || p.Scale == nil {
		return PresenterCamera{}, false
	}
	c := PresenterCamera{*p.X, *p.Y, *p.Scale}
	return c, c.valid()
}

type liveWireGeometry struct{ X, Y, Width, Height, Rotation *float64 }
type liveWireChange struct {
	Action   string            `json:"action"`
	ID       ID                `json:"id"`
	Expected *int64            `json:"expectedRevision"`
	Kind     Kind              `json:"kind"`
	ParentID *ID               `json:"parentId"`
	Geometry *liveWireGeometry `json:"geometry"`
}
type liveWireOperation struct {
	Protocol            *int `json:"protocol"`
	BoardID             ID   `json:"boardId"`
	Generation, BaseSeq *int64
	ClientID            ID               `json:"clientId"`
	OpID                ID               `json:"opId"`
	Operations          []liveWireChange `json:"operations"`
}

func (o *liveWireOperation) domain(rootCreate bool) (StructuralRequest, error) {
	if o == nil || o.Protocol == nil || o.Generation == nil || o.BaseSeq == nil {
		return StructuralRequest{}, ErrInvalid
	}
	r := StructuralRequest{Operation: OperationIdentity{Protocol: *o.Protocol, BoardID: o.BoardID, Generation: *o.Generation, BaseSeq: *o.BaseSeq, ClientID: o.ClientID, OpID: o.OpID}}
	for _, c := range o.Operations {
		g := c.Geometry
		action := Updated
		if rootCreate {
			action = Created
		}
		if (!rootCreate && c.Action != "update") || (rootCreate && c.Action != "create") || c.Expected == nil || g == nil || g.X == nil || g.Y == nil || g.Width == nil || g.Height == nil || g.Rotation == nil {
			return StructuralRequest{}, ErrInvalid
		}
		p := ID("")
		if c.ParentID != nil {
			p = *c.ParentID
			if !p.Valid() {
				return StructuralRequest{}, ErrInvalid
			}
		}
		r.Changes = append(r.Changes, StructuralChange{Action: action, ID: c.ID, Expected: *c.Expected, Kind: c.Kind, ParentID: p, Geometry: Geometry{*g.X, *g.Y, *g.Width, *g.Height, *g.Rotation}})
	}
	if rootCreate {
		return r, validateRootCreate(r)
	}
	return r, r.Validate()
}

type liveWireLabelOperation struct {
	Protocol            *int `json:"protocol"`
	BoardID             ID   `json:"boardId"`
	Generation, BaseSeq *int64
	ClientID            ID      `json:"clientId"`
	OpID                ID      `json:"opId"`
	ObjectID            ID      `json:"objectId"`
	ExpectedRevision    *int64  `json:"expectedRevision"`
	Label               *string `json:"label"`
}

func (o *liveWireLabelOperation) domain() (LiveRootLabelRequest, error) {
	if o == nil || o.Protocol == nil || o.Generation == nil || o.BaseSeq == nil || o.ExpectedRevision == nil || o.Label == nil {
		return LiveRootLabelRequest{}, ErrInvalid
	}
	q := LiveRootLabelRequest{Operation: OperationIdentity{Protocol: *o.Protocol, BoardID: o.BoardID, Generation: *o.Generation, BaseSeq: *o.BaseSeq, ClientID: o.ClientID, OpID: o.OpID}, ObjectID: o.ObjectID, ExpectedRevision: *o.ExpectedRevision, Label: *o.Label}
	return q, q.Validate()
}

type liveWireDeleteOperation struct {
	Protocol            *int `json:"protocol"`
	BoardID             ID   `json:"boardId"`
	Generation, BaseSeq *int64
	ClientID            ID     `json:"clientId"`
	OpID                ID     `json:"opId"`
	ObjectID            ID     `json:"objectId"`
	ExpectedRevision    *int64 `json:"expectedRevision"`
	Confirm             *bool  `json:"confirm"`
}

func (o *liveWireDeleteOperation) domain() (LiveRootDeleteRequest, error) {
	if o == nil || o.Protocol == nil || o.Generation == nil || o.BaseSeq == nil || o.ExpectedRevision == nil || o.Confirm == nil {
		return LiveRootDeleteRequest{}, ErrInvalid
	}
	q := LiveRootDeleteRequest{Operation: OperationIdentity{Protocol: *o.Protocol, BoardID: o.BoardID, Generation: *o.Generation, BaseSeq: *o.BaseSeq, ClientID: o.ClientID, OpID: o.OpID}, ObjectID: o.ObjectID, ExpectedRevision: *o.ExpectedRevision, Confirm: *o.Confirm}
	return q, q.Validate()
}

type liveWireConnectorOperation struct {
	Protocol *int `json:"protocol"`
	BoardID ID `json:"boardId"`
	Generation, BaseSeq *int64
	ClientID ID `json:"clientId"`
	OpID ID `json:"opId"`
	LineID ID `json:"lineId"`
	FromObjectID ID `json:"fromObjectId"`
	FromSide Side `json:"fromSide"`
	FromExpectedRevision *int64 `json:"fromExpectedRevision"`
	ToObjectID ID `json:"toObjectId"`
	ToSide Side `json:"toSide"`
	ToExpectedRevision *int64 `json:"toExpectedRevision"`
	Color Color `json:"color"`
	Arrow *bool `json:"arrow"`
	ExpectedRevision *int64 `json:"expectedRevision"`
	Confirm *bool `json:"confirm"`
	End string `json:"end"`
	NewObjectID ID `json:"newObjectId"`
	NewSide Side `json:"newSide"`
	NewExpectedRevision *int64 `json:"newExpectedRevision"`
}

func (o *liveWireConnectorOperation) domain() (LiveConnectorRequest, error) {
	if o == nil || o.Protocol == nil || o.Generation == nil || o.BaseSeq == nil || o.FromExpectedRevision == nil || o.ToExpectedRevision == nil || o.Arrow == nil {
		return LiveConnectorRequest{}, ErrInvalid
	}
	q := LiveConnectorRequest{Operation: OperationIdentity{Protocol: *o.Protocol, BoardID: o.BoardID, Generation: *o.Generation, BaseSeq: *o.BaseSeq, ClientID: o.ClientID, OpID: o.OpID}, LineID: o.LineID, From: Anchor{ObjectID: o.FromObjectID, Side: o.FromSide}, To: Anchor{ObjectID: o.ToObjectID, Side: o.ToSide}, FromExpected: *o.FromExpectedRevision, ToExpected: *o.ToExpectedRevision, Color: o.Color, Arrow: *o.Arrow}
	return q, q.Validate()
}
type liveWireChildOperation struct {
    Protocol *int `json:"protocol"`
    BoardID ID `json:"boardId"`
    Generation,BaseSeq *int64
    ClientID ID `json:"clientId"`
    OpID ID `json:"opId"`
    ChildID ID `json:"childId"`
    ParentID ID `json:"parentId"`
    ParentExpectedRevision *int64 `json:"parentExpectedRevision"`
    Kind Kind `json:"kind"`
    Geometry *liveWireGeometry `json:"geometry"`
}

func (o *liveWireChildOperation) domain()(LiveChildCreateRequest,error){
    if o==nil||o.Protocol==nil||o.Generation==nil||o.BaseSeq==nil||o.ParentExpectedRevision==nil||o.Geometry==nil{return LiveChildCreateRequest{},ErrInvalid}
    g:=o.Geometry;if g.X==nil||g.Y==nil||g.Width==nil||g.Height==nil||g.Rotation==nil{return LiveChildCreateRequest{},ErrInvalid}
    q:=LiveChildCreateRequest{Operation:OperationIdentity{Protocol:*o.Protocol,BoardID:o.BoardID,Generation:*o.Generation,BaseSeq:*o.BaseSeq,ClientID:o.ClientID,OpID:o.OpID},ChildID:o.ChildID,ParentID:o.ParentID,ParentExpected:*o.ParentExpectedRevision,Kind:o.Kind,Geometry:Geometry{*g.X,*g.Y,*g.Width,*g.Height,*g.Rotation}}
    return q,q.Validate()
}
type liveWireUngroupOperation struct {
    Protocol *int `json:"protocol"`
    BoardID ID `json:"boardId"`
    Generation, BaseSeq *int64
    ClientID ID `json:"clientId"`
    OpID ID `json:"opId"`
    GroupID ID `json:"groupId"`
    ParentID ID `json:"parentId"`
    ParentExpectedRevision *int64 `json:"parentExpectedRevision"`
    GroupExpectedRevision *int64 `json:"groupExpectedRevision"`
    Confirm *bool `json:"confirm"`
    Leaves []struct { ID ID `json:"id"`; ExpectedRevision *int64 `json:"expectedRevision"` } `json:"leaves"`
}
func (o *liveWireUngroupOperation) domain()(LiveUngroupRequest,error){
    if o==nil||o.Protocol==nil||o.Generation==nil||o.BaseSeq==nil||o.ParentExpectedRevision==nil||o.GroupExpectedRevision==nil||o.Confirm==nil||len(o.Leaves)<1||len(o.Leaves)>=MaxOperationTargets{return LiveUngroupRequest{},ErrInvalid}
    q:=LiveUngroupRequest{Operation:OperationIdentity{Protocol:*o.Protocol,BoardID:o.BoardID,Generation:*o.Generation,BaseSeq:*o.BaseSeq,ClientID:o.ClientID,OpID:o.OpID},GroupID:o.GroupID,ParentID:o.ParentID,ParentExpected:*o.ParentExpectedRevision,GroupExpected:*o.GroupExpectedRevision,Confirm:*o.Confirm}
    for _,v:=range o.Leaves{if v.ExpectedRevision==nil{return LiveUngroupRequest{},ErrInvalid};q.Leaves=append(q.Leaves,TargetVersion{ID:v.ID,Expected:*v.ExpectedRevision})};return q,q.Validate()
}

type liveWireGroupOperation struct {
    Protocol *int `json:"protocol"`
    BoardID ID `json:"boardId"`
    Generation, BaseSeq *int64
    ClientID ID `json:"clientId"`
    OpID ID `json:"opId"`
    GroupID ID `json:"groupId"`
    ParentID ID `json:"parentId"`
    ParentExpectedRevision *int64 `json:"parentExpectedRevision"`
    Leaves []struct { ID ID `json:"id"`; ExpectedRevision *int64 `json:"expectedRevision"` } `json:"leaves"`
}
func (o *liveWireGroupOperation) domain()(LiveGroupRequest,error){
    if o==nil||o.Protocol==nil||o.Generation==nil||o.BaseSeq==nil||o.ParentExpectedRevision==nil||len(o.Leaves)<2||len(o.Leaves)>=MaxOperationTargets{return LiveGroupRequest{},ErrInvalid}
    q:=LiveGroupRequest{Operation:OperationIdentity{Protocol:*o.Protocol,BoardID:o.BoardID,Generation:*o.Generation,BaseSeq:*o.BaseSeq,ClientID:o.ClientID,OpID:o.OpID},GroupID:o.GroupID,ParentID:o.ParentID,ParentExpected:*o.ParentExpectedRevision}
    for _,v:=range o.Leaves{if v.ExpectedRevision==nil{return LiveGroupRequest{},ErrInvalid};q.Leaves=append(q.Leaves,TargetVersion{ID:v.ID,Expected:*v.ExpectedRevision})};return q,q.Validate()
}

type liveWireInverseIdentity struct {
    Protocol *int `json:"protocol"`
    BoardID ID `json:"boardId"`
    Generation, BaseSeq *int64
    ClientID ID `json:"clientId"`
    OpID ID `json:"opId"`
}
func (o *liveWireInverseIdentity)domain()(OperationIdentity,error){if o==nil||o.Protocol==nil||o.Generation==nil||o.BaseSeq==nil{return OperationIdentity{},ErrInvalid};return OperationIdentity{Protocol:*o.Protocol,BoardID:o.BoardID,Generation:*o.Generation,BaseSeq:*o.BaseSeq,ClientID:o.ClientID,OpID:o.OpID},nil}
type liveWireInverseOperation struct {
    Protocol *int `json:"protocol"`
    BoardID ID `json:"boardId"`
    Generation, BaseSeq *int64
    ClientID ID `json:"clientId"`
    OpID ID `json:"opId"`
    Direction ReparentInverseDirection `json:"direction"`
    Original *liveWireReparentOperation `json:"original"`
    Undo *liveWireInverseIdentity `json:"undo"`
    Confirm *bool `json:"confirm"`
}
func (o *liveWireInverseOperation)domain()(LiveReparentInverseRequest,error){
    if o==nil||o.Protocol==nil||o.Generation==nil||o.BaseSeq==nil||o.Confirm==nil{return LiveReparentInverseRequest{},ErrInvalid};original,e:=o.Original.domain();if e!=nil{return LiveReparentInverseRequest{},e};var undo OperationIdentity
    if o.Undo!=nil{undo,e=o.Undo.domain();if e!=nil{return LiveReparentInverseRequest{},e}}
    q:=LiveReparentInverseRequest{Operation:OperationIdentity{Protocol:*o.Protocol,BoardID:o.BoardID,Generation:*o.Generation,BaseSeq:*o.BaseSeq,ClientID:o.ClientID,OpID:o.OpID},Direction:o.Direction,Original:original,Undo:undo,Confirm:*o.Confirm};return q,q.Validate()
}

type liveWireReparentOperation struct {
    Protocol *int `json:"protocol"`
    BoardID ID `json:"boardId"`
    Generation,BaseSeq *int64
    ClientID ID `json:"clientId"`
    OpID ID `json:"opId"`
    ObjectID ID `json:"objectId"`
    ObjectExpectedRevision *int64 `json:"objectExpectedRevision"`
    FromParentID ID `json:"fromParentId"`
    FromExpectedRevision *int64 `json:"fromExpectedRevision"`
    ToParentID ID `json:"toParentId"`
    ToExpectedRevision *int64 `json:"toExpectedRevision"`
}
func (o *liveWireReparentOperation) domain()(LiveReparentRequest,error){
    if o==nil||o.Protocol==nil||o.Generation==nil||o.BaseSeq==nil||o.ObjectExpectedRevision==nil||o.FromExpectedRevision==nil||o.ToExpectedRevision==nil{return LiveReparentRequest{},ErrInvalid}
    q:=LiveReparentRequest{Operation:OperationIdentity{Protocol:*o.Protocol,BoardID:o.BoardID,Generation:*o.Generation,BaseSeq:*o.BaseSeq,ClientID:o.ClientID,OpID:o.OpID},ObjectID:o.ObjectID,ObjectExpected:*o.ObjectExpectedRevision,FromParentID:o.FromParentID,FromExpected:*o.FromExpectedRevision,ToParentID:o.ToParentID,ToExpected:*o.ToExpectedRevision};return q,q.Validate()
}
type liveWire struct {
	UngroupOperation *liveWireUngroupOperation `json:"ungroupOperation"`
	GroupOperation *liveWireGroupOperation `json:"groupOperation"`
	InverseOperation *liveWireInverseOperation `json:"inverseOperation"`
	ReparentOperation *liveWireReparentOperation `json:"reparentOperation"`
	ChildOperation *liveWireChildOperation `json:"childOperation"`
	ConnectorOperation *liveWireConnectorOperation `json:"connectorOperation"`
	DeleteOperation         *liveWireDeleteOperation `json:"deleteOperation"`
	LabelOperation          *liveWireLabelOperation  `json:"labelOperation"`
	PresenterCamera         *livePresenterCamera     `json:"camera"`
	Presenter               *livePresenterUpdate     `json:"presenter"`
	PresenterSession        uint64                   `json:"session"`
	Action                  string                   `json:"action"`
	BoardID                 ID                       `json:"boardId"`
	Generation              int64                    `json:"generation"`
	ClientID                ID                       `json:"clientId"`
	Connection              ID                       `json:"connection"`
	Participant, Seq, Fence uint64
	VotingRound             uint64      `json:"round"`
	VotingChoice            ID          `json:"choice"`
	VotingChoices           []ID        `json:"choices"`
	DurationSeconds         int         `json:"durationSeconds"`
	Cursor                  *liveCursor `json:"cursor"`
	Selected, Targets       []ID
	Operation               *liveWireOperation `json:"operation"`
}
type liveHead struct {
	BoardID    ID    `json:"boardId"`
	Generation int64 `json:"generation"`
	Revision   int64 `json:"revision"`
	CanEdit    bool  `json:"canEdit"`
	CanComment bool  `json:"canComment"`
}
type liveResult struct {
	Head        *liveHead             `json:"head,omitempty"`
	Connection  ID                    `json:"connection,omitempty"`
	Participant uint64                `json:"participant,omitempty"`
	Presence    *[]PresenceView       `json:"presence,omitempty"`
	Grant       *TransformGrant       `json:"grant,omitempty"`
	Ack         *StructuralAck        `json:"ack,omitempty"`
	OK          bool                  `json:"ok"`
	Voting      *VotingView           `json:"voting,omitempty"`
	Timer       *FacilitatorTimerView `json:"timer,omitempty"`
	Presenter   *PresenterView        `json:"presenter,omitempty"`
}

var liveJSONKeys = map[string]bool{"inverseOperation":true,"direction":true,"original":true,"undo":true,"ungroupOperation":true,"groupExpectedRevision":true,"groupOperation":true,"groupId":true,"leaves":true,"reparentOperation":true,"objectExpectedRevision":true,"fromParentId":true,"toParentId":true,"childOperation":true,"childId":true,"parentExpectedRevision":true,"connectorOperation":true,"end":true,"newObjectId":true,"newSide":true,"newExpectedRevision":true,"lineId":true,"fromObjectId":true,"fromSide":true,"fromExpectedRevision":true,"toObjectId":true,"toSide":true,"toExpectedRevision":true,"color":true,"arrow":true,"deleteOperation": true, "confirm": true, "labelOperation": true, "objectId": true, "label": true, "round": true, "choice": true, "choices": true, "action": true, "durationSeconds": true, "camera": true, "presenter": true, "session": true, "scale": true, "boardId": true, "generation": true, "clientId": true, "connection": true, "participant": true, "seq": true, "fence": true, "cursor": true, "selected": true, "targets": true, "operation": true, "protocol": true, "baseSeq": true, "opId": true, "operations": true, "id": true, "expectedRevision": true, "kind": true, "parentId": true, "geometry": true, "x": true, "y": true, "width": true, "height": true, "rotation": true}

func liveJSONValue(d *json.Decoder, depth int) bool {
	if depth > 9 {
		return false
	}
	t, e := d.Token()
	if e != nil || (depth == 0 && t != json.Delim('{')) {
		return false
	}
	switch t {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			k, e := d.Token()
			key, ok := k.(string)
			if e != nil || !ok || seen[key] || !liveJSONKeys[key] {
				return false
			}
			seen[key] = true
			if !liveJSONValue(d, depth+1) {
				return false
			}
		}
		end, e := d.Token()
		return e == nil && end == json.Delim('}')
	case json.Delim('['):
		n := 0
		for d.More() {
			n++
			if n > MaxOperationTargets || !liveJSONValue(d, depth+1) {
				return false
			}
		}
		end, e := d.Token()
		return e == nil && end == json.Delim(']')
	default:
		return true
	}
}
func decodeLive(w http.ResponseWriter, r *http.Request) (liveWire, int) {
	var out liveWire
	ct := r.Header.Values("Content-Type")
	if len(ct) != 1 {
		return out, 415
	}
	media, params, e := mime.ParseMediaType(ct[0])
	if e != nil || media != "application/json" {
		return out, 415
	}
	for k, v := range params {
		if k != "charset" || !strings.EqualFold(v, "utf-8") {
			return out, 415
		}
	}
	if r.Body == nil {
		return out, 400
	}
	if r.ContentLength > liveHTTPMaxBody {
		return out, 413
	}
	raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, liveHTTPMaxBody))
	if e != nil {
		var large *http.MaxBytesError
		if errors.As(e, &large) {
			return out, 413
		}
		return out, 400
	}
	if !utf8.Valid(raw) {
		return out, 400
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if !liveJSONValue(d, 0) {
		return out, 400
	}
	if _, e = d.Token(); e != io.EOF {
		return out, 400
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&out) != nil {
		return out, 400
	}
	var keys map[string]json.RawMessage
	if json.Unmarshal(raw, &keys) != nil {
		return out, 400
	}
	required := []string{"action", "boardId", "generation", "clientId"}
	optional := []string{}
	if out.Action != "join" {
		required = append(required, "connection", "participant")
	}
	switch out.Action {
	case "join", "leave":
	case "presence":
		required = append(required, "seq")
		optional = append(optional, "cursor", "selected", "presenter")
	case "acquire":
		required = append(required, "seq", "targets")
	case "renew", "release":
		required = append(required, "seq", "fence")
	case "presenter-start":
		required = append(required, "seq", "camera")
	case "presenter-stop":
		required = append(required, "seq", "session")
	case "voting-start":
		required = append(required, "seq", "choices")
	case "voting-cast":
		required = append(required, "seq", "round", "choice")
	case "voting-stop":
		required = append(required, "seq", "round")
	case "timer-start":
		required = append(required, "seq", "durationSeconds")
	case "timer-stop":
		required = append(required, "seq")
	case "apply":
		required = append(required, "fence", "operation")
	case "create":
		required = append(required, "operation")
	case "child-create":
		required = append(required,"fence","childOperation")
	case "leaf-ungroup":
		required=append(required,"fence","ungroupOperation")
	case "leaf-group":
		required=append(required,"fence","groupOperation")
	case "leaf-reparent-inverse":
		required=append(required,"fence","inverseOperation")
	case "leaf-reparent":
		required=append(required,"fence","reparentOperation")
	case "label":
		required = append(required, "fence", "labelOperation")
	case "connector-create", "connector-update", "connector-delete", "connector-reanchor":
		required = append(required, "fence", "connectorOperation")
	case "delete-root":
		required = append(required, "fence", "deleteOperation")
	default:
		return out, 400
	}
	allowed := map[string]bool{}
	for _, k := range required {
		allowed[k] = true
		if value, ok := keys[k]; !ok || bytes.Equal(value, []byte("null")) {
			return out, 400
		}
	}
	for _, k := range optional {
		allowed[k] = true
	}
	for k := range keys {
		if !allowed[k] {
			return out, 400
		}
	}
	if !out.BoardID.Valid() || out.Generation <= 0 || out.Generation > MaxWireInteger || !out.ClientID.Valid() || out.Action != "join" && (!out.Connection.Valid() || !validSequence(out.Participant)) {
		return out, 400
	}
	switch out.Action {
	case "presence":
		if out.Presenter != nil {
			if _, ok := out.Presenter.Camera.domain(); !ok || out.Presenter.Session == nil || !validSequence(*out.Presenter.Session) {
				return out, 400
			}
		}
		if !validSequence(out.Seq) || len(out.Selected) > MaxPresenceSelection || out.Cursor != nil && (out.Cursor.X == nil || out.Cursor.Y == nil) {
			return out, 400
		}
	case "acquire":
		if !validSequence(out.Seq) || len(out.Targets) == 0 || len(out.Targets) > MaxOperationTargets {
			return out, 400
		}
	case "renew", "release":
		if !validSequence(out.Seq) || !validSequence(out.Fence) {
			return out, 400
		}
	case "voting-start":
		if !validSequence(out.Seq) || len(out.VotingChoices) < 2 || len(out.VotingChoices) > MaxVotingChoices {
			return out, 400
		}
		seen := map[ID]bool{}
		for _, id := range out.VotingChoices {
			if !id.Valid() || seen[id] {
				return out, 400
			}
			seen[id] = true
		}
	case "voting-cast":
		if !validSequence(out.Seq) || !validSequence(out.VotingRound) || !out.VotingChoice.Valid() {
			return out, 400
		}
	case "voting-stop":
		if !validSequence(out.Seq) || !validSequence(out.VotingRound) {
			return out, 400
		}
	case "presenter-start":
		if _, ok := out.PresenterCamera.domain(); !ok || !validSequence(out.Seq) {
			return out, 400
		}
	case "presenter-stop":
		if !validSequence(out.Seq) || !validSequence(out.PresenterSession) {
			return out, 400
		}
	case "timer-start":
		if !validSequence(out.Seq) || out.DurationSeconds < MinFacilitatorSeconds || out.DurationSeconds > MaxFacilitatorSeconds {
			return out, 400
		}
	case "timer-stop":
		if !validSequence(out.Seq) {
			return out, 400
		}
	case "delete-root":
		if out.Fence > maxTransientSequence || out.DeleteOperation == nil {
			return out, 400
		}
	case "label":
		if out.Fence > maxTransientSequence || out.LabelOperation == nil {
			return out, 400
		}
	case "leaf-ungroup":
        if out.Fence>maxTransientSequence||out.UngroupOperation==nil{return out,400}
        var nested map[string]json.RawMessage
        if json.Unmarshal(keys["ungroupOperation"],&nested)!=nil||len(nested)!=12{return out,400}
        for _,name:=range []string{"protocol","boardId","generation","baseSeq","clientId","opId","groupId","parentId","parentExpectedRevision","groupExpectedRevision","confirm","leaves"}{if value,ok:=nested[name];!ok||bytes.Equal(value,[]byte("null")){return out,400}}
        var leaves []map[string]json.RawMessage
        if json.Unmarshal(nested["leaves"],&leaves)!=nil||len(leaves)<1||len(leaves)>=MaxOperationTargets{return out,400}
        for _,leaf:=range leaves{if len(leaf)!=2{return out,400};for _,name:=range []string{"id","expectedRevision"}{if value,ok:=leaf[name];!ok||bytes.Equal(value,[]byte("null")){return out,400}}}
    case "leaf-group":
        if out.Fence>maxTransientSequence||out.GroupOperation==nil{return out,400}
        var nested map[string]json.RawMessage
        if json.Unmarshal(keys["groupOperation"],&nested)!=nil||len(nested)!=10{return out,400}
        for _,name:=range []string{"protocol","boardId","generation","baseSeq","clientId","opId","groupId","parentId","parentExpectedRevision","leaves"}{if value,ok:=nested[name];!ok||bytes.Equal(value,[]byte("null")){return out,400}}
        var leaves []map[string]json.RawMessage
        if json.Unmarshal(nested["leaves"],&leaves)!=nil||len(leaves)<2||len(leaves)>=MaxOperationTargets{return out,400}
        for _,leaf:=range leaves{if len(leaf)!=2{return out,400};for _,name:=range []string{"id","expectedRevision"}{if value,ok:=leaf[name];!ok||bytes.Equal(value,[]byte("null")){return out,400}}}
    case "leaf-reparent-inverse":
        if out.Fence>maxTransientSequence||out.InverseOperation==nil{return out,400}
        var nested,original,undo map[string]json.RawMessage
        identity:=[]string{"protocol","boardId","generation","baseSeq","clientId","opId"}
        if json.Unmarshal(keys["inverseOperation"],&nested)!=nil{return out,400}
        expected:=append(append([]string{},identity...),"direction","original","confirm")
        if out.InverseOperation.Direction==InverseRedo{expected=append(expected,"undo")}else if out.InverseOperation.Direction!=InverseUndo{return out,400}
        if len(nested)!=len(expected){return out,400};for _,name:=range expected{if value,ok:=nested[name];!ok||bytes.Equal(value,[]byte("null")){return out,400}}
        if json.Unmarshal(nested["original"],&original)!=nil||len(original)!=12{return out,400};for _,name:=range append(append([]string{},identity...),"objectId","objectExpectedRevision","fromParentId","fromExpectedRevision","toParentId","toExpectedRevision"){if value,ok:=original[name];!ok||bytes.Equal(value,[]byte("null")){return out,400}}
        if out.InverseOperation.Direction==InverseRedo{if json.Unmarshal(nested["undo"],&undo)!=nil||len(undo)!=len(identity){return out,400};for _,name:=range identity{if value,ok:=undo[name];!ok||bytes.Equal(value,[]byte("null")){return out,400}}}
    case "leaf-reparent":
        if out.Fence>maxTransientSequence||out.ReparentOperation==nil{return out,400}
        var nested map[string]json.RawMessage
        if json.Unmarshal(keys["reparentOperation"],&nested)!=nil||len(nested)!=12{return out,400}
        for _,name:=range []string{"protocol","boardId","generation","baseSeq","clientId","opId","objectId","objectExpectedRevision","fromParentId","fromExpectedRevision","toParentId","toExpectedRevision"}{if value,ok:=nested[name];!ok||bytes.Equal(value,[]byte("null")){return out,400}}
    case "child-create":
        if out.Fence>maxTransientSequence||out.ChildOperation==nil{return out,400}
        var nested,geometry map[string]json.RawMessage
        if json.Unmarshal(keys["childOperation"],&nested)!=nil||len(nested)!=11{return out,400}
        for _,name:=range []string{"protocol","boardId","generation","baseSeq","clientId","opId","childId","parentId","parentExpectedRevision","kind","geometry"}{if value,ok:=nested[name];!ok||bytes.Equal(value,[]byte("null")){return out,400}}
        if json.Unmarshal(nested["geometry"],&geometry)!=nil||len(geometry)!=5{return out,400}
        for _,name:=range []string{"x","y","width","height","rotation"}{if value,ok:=geometry[name];!ok||bytes.Equal(value,[]byte("null")){return out,400}}
    case "connector-create", "connector-update", "connector-delete", "connector-reanchor":
        if out.Fence > maxTransientSequence || out.ConnectorOperation == nil { return out, 400 }
        var nested map[string]json.RawMessage
        if json.Unmarshal(keys["connectorOperation"], &nested) != nil { return out,400 }
        required := []string{"protocol","boardId","generation","baseSeq","clientId","opId","lineId","fromObjectId","fromSide","fromExpectedRevision","toObjectId","toSide","toExpectedRevision","color","arrow"}
        if out.Action != "connector-create" { required = append(required,"expectedRevision") }
        if out.Action == "connector-delete" { required = append(required,"confirm") }
        if out.Action == "connector-reanchor" { required=append(required,"end","newObjectId","newSide","newExpectedRevision") }
        if len(nested) != len(required) { return out,400 }
        for _, name := range required { if value, ok := nested[name]; !ok || bytes.Equal(value, []byte("null")) { return out,400 } }
	case "apply", "create":
		if out.Fence > maxTransientSequence || out.Operation == nil {
			return out, 400
		}
	}
	return out, 0
}
func liveReply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	raw, e := json.Marshal(value)
	if e != nil || len(raw) > liveHTTPMaxResult {
		status = 500
		raw = []byte(`{"error":"board-live"}`)
	}
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}
func liveError(w http.ResponseWriter, status int) {
	liveReply(w, status, map[string]string{"error": "board-live"})
}
func NewDraftLiveHTTP(cfg LiveHTTPConfig) http.Handler {
	u, e := url.Parse(cfg.Origin)
	if !cfg.Enabled || e != nil || u == nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.String() != cfg.Origin || cfg.Board.Validate() != nil || cfg.Hub == nil || cfg.Hub.board.ID != cfg.Board.ID || cfg.Hub.board.SpaceID != cfg.Board.SpaceID || cfg.Hub.board.Generation != cfg.Board.Generation || cfg.Now == nil || cfg.Authorize == nil || cfg.Repository == nil || cfg.CheckPeer == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { liveError(w, 404) })
	}
	return &liveHTTP{cfg: cfg, peers: map[ID]*livePeer{}, slots: make(chan struct{}, liveHTTPMaxInFlight)}
}
func sessionIdentity(key [32]byte) ID {
	h := sha256.Sum256(append([]byte("board-live-session-v1\x00"), key[:]...))
	h[6] = h[6]&15 | 64
	h[8] = h[8]&63 | 128
	return ID(fmt.Sprintf("%x-%x-%x-%x-%x", h[:4], h[4:6], h[6:8], h[8:10], h[10:16]))
}

// A bounded aggregate token bucket also limits authenticated join/leave churn
// across fresh logical connections; no per-account map grows without bound.
func (h *liveHTTP) allowRate() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.cfg.Now()
	if h.rateAt.IsZero() {
		h.rateAt = now
		h.tokens = 60
	}
	if now.After(h.rateAt) {
		h.tokens += now.Sub(h.rateAt).Seconds() * 600
		if h.tokens > 60 {
			h.tokens = 60
		}
		h.rateAt = now
	}
	if h.tokens < 1 {
		return false
	}
	h.tokens--
	return true
}
func (h *liveHTTP) purge() {
	now := h.cfg.Now()
	var gone []ID
	h.mu.Lock()
	for id, p := range h.peers {
		if !p.busy && !now.Before(p.expires) {
			delete(h.peers, id)
			gone = append(gone, id)
		}
	}
	h.mu.Unlock()
	for _, id := range gone {
		h.cfg.Hub.Disconnect(id)
	}
}
func (h *liveHTTP) remove(id ID) {
	h.mu.Lock()
	delete(h.peers, id)
	h.mu.Unlock()
	h.cfg.Hub.Disconnect(id)
}
func (h *liveHTTP) reserve(a LiveIdentity, w liveWire) (*livePeer, int) {
	now := h.cfg.Now()
	h.mu.Lock()
	defer h.mu.Unlock()
	var p *livePeer
	if w.Action == "join" {
		n := 0
		for _, peer := range h.peers {
			if peer.identity.AccountID == a.AccountID {
				n++
			}
			if peer.identity == a && peer.client == w.ClientID {
				p = peer
			}
		}
		if p == nil {
			if n >= liveHTTPMaxPerAccount || len(h.peers) >= MaxParticipants {
				return nil, 429
			}
			id, e := randomID()
			if e != nil {
				return nil, 500
			}
			if h.peers[id] != nil {
				return nil, 500
			}
			p = &livePeer{identity: a, connection: id, client: w.ClientID, expires: now.Add(PresenceTTL)}
			h.peers[id] = p
		}
	} else {
		p = h.peers[w.Connection]
		if p == nil || p.identity != a || p.client != w.ClientID || p.participant != w.Participant {
			return nil, 404
		}
	}
	if p.busy || !p.last.IsZero() && now.Before(p.last.Add(liveHTTPMinInterval)) {
		return nil, 429
	}
	p.busy = true
	p.last = now
	return p, 0
}
func (h *liveHTTP) done(p *livePeer, heartbeat bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.peers[p.connection] != p {
		return
	}
	p.busy = false
	if heartbeat {
		p.expires = h.cfg.Now().Add(PresenceTTL)
	}
}
func (h *liveHTTP) peersCopy() []livePeer {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]livePeer, 0, len(h.peers))
	for _, p := range h.peers {
		out = append(out, *p)
	}
	return out
}
func (h *liveHTTP) recheck(ctx context.Context, tx pgx.Tx, b Board, p Policy) error {
	for _, peer := range h.peersCopy() {
		scope := Scope{AccountID: peer.identity.AccountID, SpaceID: b.SpaceID}
		v, e := h.cfg.CheckPeer(ctx, tx, scope, peer.identity)
		if e != nil && !errors.Is(e, ErrForbidden) {
			return e
		}
		rights := Permission(0)
		if e == nil && v.AccountID == scope.AccountID && v.SpaceID == scope.SpaceID && v.Human {
			rights = Permissions(b, v, p)
		}
		if rights&View == 0 {
			h.remove(peer.connection)
		} else {
			h.cfg.Hub.recheckConnection(peer.connection, true, rights&Edit != 0)
		}
	}
	return nil
}
func (h *liveHTTP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		liveError(w, 405)
		return
	}
	origins := r.Header.Values("Origin")
	if len(origins) != 1 || origins[0] != h.cfg.Origin {
		liveError(w, 403)
		return
	}
	if len(r.Header.Values("Authorization")) != 0 {
		liveError(w, 401)
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		liveError(w, 400)
		return
	}
	space, e := strconv.ParseInt(r.PathValue("space"), 10, 64)
	if e != nil || strconv.FormatInt(space, 10) != r.PathValue("space") || space != h.cfg.Board.SpaceID {
		liveError(w, 404)
		return
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		liveError(w, 429)
		return
	}
	if !h.allowRate() {
		liveError(w, 429)
		return
	}
	h.purge()
	identity, ok := h.cfg.Authorize(w, r)
	if !ok {
		return
	}
	if identity.AccountID <= 0 || identity.SessionKey == ([32]byte{}) {
		liveError(w, 401)
		return
	}
	wire, status := decodeLive(w, r)
	if status != 0 {
		liveError(w, status)
		return
	}
	if wire.BoardID != h.cfg.Board.ID || wire.Generation != h.cfg.Board.Generation {
		liveError(w, 404)
		return
	}
	peer, status := h.reserve(identity, wire)
	if status != 0 {
		liveError(w, status)
		return
	}
	heartbeat := false
	defer func() { h.done(peer, heartbeat) }()
	scope := Scope{AccountID: identity.AccountID, SpaceID: space}
	repo, e := h.cfg.Repository(r, scope)
	if e != nil || repo == nil || repo.collaboration != h.cfg.Hub {
		h.remove(peer.connection)
		liveError(w, 500)
		return
	}
	admission := TransformAdmission{Session: sessionIdentity(identity.SessionKey), Connection: peer.connection, ClientID: peer.client, Participant: peer.participant, Fence: wire.Fence}
	result := liveResult{OK: true}
	if wire.Action == "delete-root" {
		if !h.cfg.AllowRootDelete {
			liveError(w, 404)
			return
		}
		q, err := wire.DeleteOperation.domain()
		if err != nil || q.Operation.BoardID != wire.BoardID || q.Operation.Generation != wire.Generation || q.Operation.ClientID != wire.ClientID {
			liveError(w, 400)
			return
		}
		ack, err := repo.ApplyLiveRootDelete(r.Context(), scope, q, admission)
		e = err
		if err == nil {
			result.Ack = &ack
		}
	} else if wire.Action == "label" {
		if !h.cfg.AllowRootLabel {
			liveError(w, 404)
			return
		}
		q, err := wire.LabelOperation.domain()
		if err != nil || q.Operation.BoardID != wire.BoardID || q.Operation.Generation != wire.Generation || q.Operation.ClientID != wire.ClientID {
			liveError(w, 400)
			return
		}
		ack, err := repo.ApplyLiveRootLabel(r.Context(), scope, q, admission)
		e = err
		if err == nil {
			result.Ack = &ack
		}
	} else if wire.Action == "leaf-ungroup" {
        if !h.cfg.AllowLeafUngroup{liveError(w,404);return}
        q,err:=wire.UngroupOperation.domain()
        if err!=nil||q.Operation.BoardID!=wire.BoardID||q.Operation.Generation!=wire.Generation||q.Operation.ClientID!=wire.ClientID{liveError(w,400);return}
        ack,err:=repo.ApplyLiveUngroup(r.Context(),scope,q,admission);e=err;if err==nil{result.Ack=&ack}
    } else if wire.Action == "leaf-group" {
        if !h.cfg.AllowLeafGroup{liveError(w,404);return}
        q,err:=wire.GroupOperation.domain()
        if err!=nil||q.Operation.BoardID!=wire.BoardID||q.Operation.Generation!=wire.Generation||q.Operation.ClientID!=wire.ClientID{liveError(w,400);return}
        ack,err:=repo.ApplyLiveGroup(r.Context(),scope,q,admission);e=err;if err==nil{result.Ack=&ack}
    } else if wire.Action == "leaf-reparent-inverse" {
        if !h.cfg.AllowLeafInverse{liveError(w,404);return}
        q,err:=wire.InverseOperation.domain()
        if err!=nil||q.Operation.BoardID!=wire.BoardID||q.Operation.Generation!=wire.Generation||q.Operation.ClientID!=wire.ClientID{liveError(w,400);return}
        ack,err:=repo.ApplyLiveReparentInverse(r.Context(),scope,q,admission);e=err;if err==nil{result.Ack=&ack}
    } else if wire.Action == "leaf-reparent" {
        if !h.cfg.AllowLeafReparent{liveError(w,404);return}
        q,err:=wire.ReparentOperation.domain()
        if err!=nil||q.Operation.BoardID!=wire.BoardID||q.Operation.Generation!=wire.Generation||q.Operation.ClientID!=wire.ClientID{liveError(w,400);return}
        ack,err:=repo.ApplyLiveReparent(r.Context(),scope,q,admission);e=err;if err==nil{result.Ack=&ack}
    } else if wire.Action == "child-create" {
        if !h.cfg.AllowChildCreate{liveError(w,404);return}
        q,err:=wire.ChildOperation.domain()
        if err!=nil||q.Operation.BoardID!=wire.BoardID||q.Operation.Generation!=wire.Generation||q.Operation.ClientID!=wire.ClientID{liveError(w,400);return}
        ack,err:=repo.ApplyLiveChildCreate(r.Context(),scope,q,admission);e=err;if err==nil{result.Ack=&ack}
    } else if wire.Action == "connector-create" || wire.Action == "connector-update" || wire.Action == "connector-delete" || wire.Action == "connector-reanchor" {
		if wire.Action == "connector-create" && !h.cfg.AllowConnectorCreate || (wire.Action == "connector-update" || wire.Action == "connector-delete") && !h.cfg.AllowConnectorMutation || wire.Action == "connector-reanchor" && !h.cfg.AllowConnectorReanchor {
			liveError(w, 404)
			return
		}
		q, err := wire.ConnectorOperation.domain()
		if err != nil || q.Operation.BoardID != wire.BoardID || q.Operation.Generation != wire.Generation || q.Operation.ClientID != wire.ClientID {
			liveError(w, 400)
			return
		}
		        var ack StructuralAck
        if wire.Action == "connector-create" {
            if wire.ConnectorOperation.ExpectedRevision != nil || wire.ConnectorOperation.Confirm != nil { liveError(w,400); return }
            ack, err = repo.ApplyLiveConnector(r.Context(), scope, q, admission)
        } else if wire.Action == "connector-reanchor" {
            if wire.ConnectorOperation.ExpectedRevision == nil || wire.ConnectorOperation.NewExpectedRevision == nil { liveError(w,400);return }
            ack,err=repo.ApplyLiveConnectorReanchor(r.Context(),scope,LiveConnectorReanchorRequest{Connector:q,Expected:*wire.ConnectorOperation.ExpectedRevision,End:wire.ConnectorOperation.End,New:Anchor{ObjectID:wire.ConnectorOperation.NewObjectID,Side:wire.ConnectorOperation.NewSide},NewExpected:*wire.ConnectorOperation.NewExpectedRevision},admission)
        } else {
            if wire.ConnectorOperation.ExpectedRevision == nil || wire.Action == "connector-delete" && (wire.ConnectorOperation.Confirm == nil || !*wire.ConnectorOperation.Confirm) || wire.Action == "connector-update" && wire.ConnectorOperation.Confirm != nil { liveError(w,400); return }
            action := Updated
            if wire.Action == "connector-delete" { action = Deleted }
            ack, err = repo.ApplyLiveConnectorMutation(r.Context(), scope, LiveConnectorMutationRequest{Connector:q, Action:action, Expected:*wire.ConnectorOperation.ExpectedRevision, Confirm:action==Deleted}, admission)
        }
		e = err
		if err == nil { result.Ack = &ack }
	} else if wire.Action == "apply" || wire.Action == "create" {
		rootCreate := wire.Action == "create"
		if rootCreate && !h.cfg.AllowRootCreate {
			liveError(w, 404)
			return
		}
		req, err := wire.Operation.domain(rootCreate)
		if err != nil || req.Operation.BoardID != wire.BoardID || req.Operation.Generation != wire.Generation || req.Operation.ClientID != wire.ClientID {
			liveError(w, 400)
			return
		}
		var ack StructuralAck
		if rootCreate {
			ack, err = repo.ApplyRootCreate(r.Context(), scope, req, admission)
		} else {
			ack, err = repo.ApplyTransform(r.Context(), scope, req, admission)
		}
		e = err
		if err == nil {
			result.Ack = &ack
		}
	} else {
		e = repo.liveDecision(r.Context(), scope, func(ctx context.Context, tx pgx.Tx, b Board, v Viewer, p Policy, objects []Object) error {
			if err := h.recheck(ctx, tx, b, p); err != nil {
				return err
			}
			h.mu.Lock()
			current := h.peers[peer.connection] == peer
			h.mu.Unlock()
			if !current {
				return ErrForbidden
			}
			a := CollaborationAdmission{Board: b, Viewer: v, Policy: p, Session: admission.Session, Connection: peer.connection, ClientID: peer.client}
			switch wire.Action {
			case "join":
				n, err := h.cfg.Hub.Join(a)
				if err != nil {
					return err
				}
				h.mu.Lock()
				heartbeat = peer.participant == 0
				peer.participant = n
				h.mu.Unlock()
				result.Connection = peer.connection
				result.Participant = n
			case "presence":
				u := PresenceUpdate{Seq: wire.Seq, Selected: wire.Selected}
				if wire.Presenter != nil {
					camera, _ := wire.Presenter.Camera.domain()
					u.Presenter = &PresenterUpdate{Session: *wire.Presenter.Session, Camera: camera}
				}
				if wire.Cursor != nil {
					u.Cursor = &Point{*wire.Cursor.X, *wire.Cursor.Y}
				}
				if err := h.cfg.Hub.UpdatePresence(a, peer.participant, u, objects); err != nil {
					return err
				}
				peers, err := h.cfg.Hub.Snapshot(a, peer.participant, objects)
				if err != nil {
					return err
				}
				result.Presence = &peers
				if h.cfg.ReportHead {
					perm := Permissions(b, v, p)
					result.Head = &liveHead{BoardID: b.ID, Generation: b.Generation, Revision: b.Revision, CanEdit: perm&Edit != 0, CanComment: perm&Comment != 0}
				}
				result.Presenter, err = h.cfg.Hub.PresenterSnapshot(a, peer.participant)
				if err != nil {
					return err
				}
				result.Voting, err = h.cfg.Hub.VotingSnapshot(a, peer.participant, objects)
				if err != nil {
					return err
				}
				result.Timer, err = h.cfg.Hub.TimerSnapshot(a, peer.participant)
				if err != nil {
					return err
				}
				h.mu.Lock()
				heartbeat = wire.Seq > peer.lastPresence
				if heartbeat {
					peer.lastPresence = wire.Seq
				}
				h.mu.Unlock()
			case "presenter-start":
				camera, _ := wire.PresenterCamera.domain()
				var err error
				result.Presenter, err = h.cfg.Hub.StartPresenter(a, peer.participant, wire.Seq, camera)
				return err
			case "presenter-stop":
				return h.cfg.Hub.StopPresenter(a, peer.participant, wire.Seq, wire.PresenterSession)
			case "voting-start":
				var err error
				result.Voting, err = h.cfg.Hub.StartVoting(a, peer.participant, wire.Seq, wire.VotingChoices, objects)
				return err
			case "voting-cast":
				var err error
				result.Voting, err = h.cfg.Hub.CastVote(a, peer.participant, wire.Seq, wire.VotingRound, wire.VotingChoice, objects)
				return err
			case "voting-stop":
				var err error
				result.Voting, err = h.cfg.Hub.StopVoting(a, peer.participant, wire.Seq, wire.VotingRound, objects)
				return err
			case "timer-start":
				var err error
				result.Timer, err = h.cfg.Hub.StartTimer(a, peer.participant, wire.Seq, wire.DurationSeconds)
				return err
			case "timer-stop":
				return h.cfg.Hub.StopTimer(a, peer.participant, wire.Seq)
			case "acquire":
				g, err := h.cfg.Hub.Acquire(a, peer.participant, wire.Seq, wire.Targets, objects)
				if err != nil {
					return err
				}
				result.Grant = &g
			case "renew":
				g, err := h.cfg.Hub.Renew(a, peer.participant, wire.Seq, wire.Fence, objects)
				if err != nil {
					return err
				}
				result.Grant = &g
			case "release":
				return h.cfg.Hub.Release(a, peer.participant, wire.Seq, wire.Fence)
			case "leave":
				if err := h.cfg.Hub.Leave(a, peer.participant); err != nil {
					return err
				}
				h.remove(peer.connection)
			default:
				return ErrInvalid
			}
			return nil
		})
	}
	if e != nil {
		if wire.Action == "join" || errors.Is(e, ErrForbidden) || h.cfg.SessionExpired != nil && h.cfg.SessionExpired(e) {
			h.remove(peer.connection)
		}
		switch {
		case h.cfg.SessionExpired != nil && h.cfg.SessionExpired(e):
			liveError(w, 401)
		case errors.Is(e, ErrForbidden):
			liveError(w, 404)
		case errors.Is(e, ErrConflict):
			liveError(w, 409)
		case errors.Is(e, ErrInvalid):
			liveError(w, 400)
		default:
			h.remove(peer.connection)
			liveError(w, 500)
		}
		return
	}
	liveReply(w, 200, result)
}
