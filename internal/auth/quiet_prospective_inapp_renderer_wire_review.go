package auth

import (
	"context"
	"encoding/base64"

	"phara/internal/quietdelivery"
)

// Review-only wire for the actual owner reservation. The receiver identity and
// signing key must be pinned independently by the authenticated connection
// admission, never obtained from this envelope. No route or poller registered.
type workspaceAlertReviewEnvelope struct {
	Permit    string `json:"permit"`
	Signature string `json:"signature"`
}

func (s *Service) reserveWorkspaceAlertEnvelopeReview(ctx context.Context, c prospectiveWorkspaceAlertConfig, account int64, sessionHash, connectionHash []byte, source string, id int64) (workspaceAlertReviewEnvelope, quietdelivery.ProspectiveInAppReceiver, error) {
	p, receiver, sig, err := s.reserveProspectiveWorkspaceAlertReview(ctx, c, account, sessionHash, connectionHash, source, id)
	if err != nil {
		return workspaceAlertReviewEnvelope{}, quietdelivery.ProspectiveInAppReceiver{}, err
	}
	raw, err := quietdelivery.ProspectiveInAppPermitBytes(p)
	if err != nil {
		return workspaceAlertReviewEnvelope{}, quietdelivery.ProspectiveInAppReceiver{}, err
	}
	return workspaceAlertEnvelopeReview(raw,sig), receiver, nil
}

func workspaceAlertEnvelopeReview(raw,sig []byte)workspaceAlertReviewEnvelope{
	return workspaceAlertReviewEnvelope{Permit:base64.StdEncoding.EncodeToString(raw),Signature:base64.StdEncoding.EncodeToString(sig)}
}
