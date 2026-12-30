package auth

import (
 "context"
 "net/http"
 "github.com/jackc/pgx/v5"
 "phara/internal/voicepermitreview"
)

// Exact ordinary M069 guard, direct policy only. The strict independent-WAN
// constructor's default-deny tagged separation stays unchanged.
func(s *Service) CheckVoiceDirectOwnerSchema(ctx context.Context,expected string)error{
 if s==nil||s.db==nil||expected!=rankVoiceM069CatalogPin||!voicepermitreview.ReviewHash(expected){return errVoiceClaimReview}
 return pgx.BeginTxFunc(ctx,s.db,pgx.TxOptions{AccessMode:pgx.ReadOnly,IsoLevel:pgx.RepeatableRead},func(tx pgx.Tx)error{
  var exact bool;if e:=tx.QueryRow(ctx,"SELECT current_schema()='public' AND (SELECT array_agg(version ORDER BY version)=ARRAY(SELECT generate_series(1,69)) FROM public.phara_schema_migrations)").Scan(&exact);e!=nil||!exact{return errVoiceClaimReview}
  var hash string;if e:=tx.QueryRow(ctx,rankVoiceM069CatalogQuery).Scan(&hash);e!=nil||hash!=expected{return errVoiceClaimReview}
  guard,e:=rankGuardForCurrentSchema(ctx,tx);if e!=nil{return errVoiceClaimReview};if _,e=tx.Exec(ctx,"SET LOCAL search_path=pg_catalog");e!=nil{return errVoiceClaimReview};if _,e=tx.Exec(ctx,guard);e!=nil{return errVoiceClaimReview};return nil
 })
}

func(s *Service) BuildVoiceDirectAuthorityM069(ctx context.Context,in VoiceDirectAuthorityReviewInputs)(*http.Server,error){if in.ExpectedSchemaSHA256!=rankVoiceM069CatalogPin{return nil,errVoiceClaimReview};in.CheckSchema=s.CheckVoiceDirectOwnerSchema;return s.BuildVoiceDirectAuthorityReview(ctx,in)}
func(s *Service) IssueVoiceDirectPlanM069(ctx context.Context,in VoiceDirectPlanReviewInputs)(voicepermitreview.Signed,error){if in.Maintenance.SchemaSHA256!=rankVoiceM069CatalogPin||in.VerifyOperational==nil{return voicepermitreview.Signed{},errVoiceClaimReview};p:=in.VerifyOperational;in.VerifyOperational=func(ctx context.Context,spec voicepermitreview.PrivateAuthoritySpec,intent voicepermitreview.Intent,schema,recovery,observer string)error{if e:=s.CheckVoiceDirectOwnerSchema(ctx,schema);e!=nil{return e};return p(ctx,spec,intent,schema,recovery,observer)};return s.issuePrivateVoiceDirectPlanReview(ctx,in)}
