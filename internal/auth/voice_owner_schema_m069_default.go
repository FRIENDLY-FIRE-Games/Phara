//go:build !phara_voice_m069_review

package auth

import (
 "context"
 "net/http"
 "phara/internal/voicepermitreview"
)

// No ordinary M069 schema admission, plan issuance or dedicated listener.
func(s *Service) CheckPrivateVoiceOwnerSchemaReview(context.Context,string)error{return errVoiceClaimReview}
func(s *Service) BuildPrivateVoiceAuthorityM069Review(context.Context,PrivateVoiceAuthorityReviewInputs)(*http.Server,error){return nil,errVoiceClaimReview}
func(s *Service) issuePrivateVoicePlanM069Review(context.Context,PrivateVoicePlanReviewInputs)(voicepermitreview.Signed,error){return voicepermitreview.Signed{},errVoiceClaimReview}
