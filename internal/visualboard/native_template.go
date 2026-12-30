package visualboard

import (
	"context"
	"crypto/sha256"
	"encoding/json"
)

// WorkflowTemplateRequest is an isolated, code-defined draft. IDs are chosen
// once for the exact retry. No caller-supplied label, style, source or endpoint.
// A new template revision needs its own immutable ID and digest domain.
type WorkflowTemplateRequest struct {
	Operation                           OperationIdentity
	X, Y                                float64
	FrameID, FirstID, SecondID, ArrowID ID
}

func (q WorkflowTemplateRequest) Validate() error {
	_, _, err := workflowTemplate(q)
	return err
}

type nativeTemplatePlan struct {
	presentation Presentation
}

func workflowTemplate(req WorkflowTemplateRequest) (StructuralRequest, *nativeTemplatePlan, error) {
	ids := []ID{req.FrameID, req.FirstID, req.SecondID, req.ArrowID}
	seen := map[ID]bool{}
	for _, id := range ids {
		if !id.Valid() || seen[id] {
			return StructuralRequest{}, nil, ErrInvalid
		}
		seen[id] = true
	}
	structural := StructuralRequest{Operation: req.Operation, Changes: []StructuralChange{
		{Action: Created, ID: req.FrameID, Kind: Frame, Geometry: Geometry{X: req.X, Y: req.Y, Width: 600, Height: 240}},
		{Action: Created, ID: req.FirstID, ParentID: req.FrameID, Kind: Shape, Geometry: Geometry{X: 40, Y: 80, Width: 200, Height: 100}},
		{Action: Created, ID: req.SecondID, ParentID: req.FrameID, Kind: Shape, Geometry: Geometry{X: 360, Y: 80, Width: 200, Height: 100}},
	}}
	if err := structural.Validate(); err != nil {
		return StructuralRequest{}, nil, err
	}
	plan := &nativeTemplatePlan{presentation: Presentation{
		Labels: []LabelStyle{{req.FrameID, "Simple workflow", Slate}, {req.FirstID, "Start", Sky}, {req.SecondID, "Finish", Mint}},
		Lines:  []Line{{ID: req.ArrowID, From: Endpoint{Anchor: &Anchor{req.FirstID, Right}}, To: Endpoint{Anchor: &Anchor{req.SecondID, Left}}, Color: Slate, Arrow: true}},
	}}
	return structural, plan, nil
}

func nativeTemplateDigest(req StructuralRequest, p Presentation) (RequestHash, error) {
	raw, err := json.Marshal(struct {
		Structural   StructuralRequest
		Presentation Presentation
	}{req, p})
	if err != nil {
		return RequestHash{}, ErrInvalid
	}
	return RequestHash(sha256.Sum256(append([]byte("workflow-template-v1\x00"), raw...))), nil
}

// ApplyWorkflowTemplate uses the same board row, scope, receipt and transaction
// as structural writes. Initial labels are part of revision 1, not subsequent
// updates. The arrow has its own receipt target. No active HTTP handler or
// collaboration-bound writer: the live authority must explicitly support this
// before any runtime route can be enabled.
func (r *Repository) ApplyWorkflowTemplate(ctx context.Context, scope Scope, req WorkflowTemplateRequest) (StructuralAck, error) {
	if r.collaboration != nil {
		return StructuralAck{}, ErrForbidden
	}
	structural, plan, err := workflowTemplate(req)
	if err != nil {
		return StructuralAck{}, err
	}
	return r.apply(ctx, scope, structural, nil, plan)
}
