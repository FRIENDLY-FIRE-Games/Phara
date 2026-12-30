//go:build phara_voice_m069_review

package auth

import (
 "context"
 "net/http"
 "github.com/jackc/pgx/v5"
 "phara/internal/voicepermitreview"
)

// Exact independently measured tagged M069 owner/catalog plus original rank
// ACL/body/trigger admission. Ordinary release has no M069 admission. This
// is a read-only check, not a migration or route registration.
func(s *Service) CheckPrivateVoiceOwnerSchemaReview(ctx context.Context,expected string)error{
 if s==nil||s.db==nil||expected!=rankVoiceM069CatalogPin||!voicepermitreview.ReviewHash(expected){return errVoiceClaimReview}
 return pgx.BeginTxFunc(ctx,s.db,pgx.TxOptions{AccessMode:pgx.ReadOnly,IsoLevel:pgx.RepeatableRead},func(tx pgx.Tx)error{
  var exact bool;if e:=tx.QueryRow(ctx,"SELECT current_schema()='public' AND (SELECT array_agg(version ORDER BY version)=ARRAY(SELECT generate_series(1,69)) FROM public.phara_schema_migrations)").Scan(&exact);e!=nil||!exact{return errVoiceClaimReview}
  var hash string;if e:=tx.QueryRow(ctx,rankVoiceM069CatalogQuery).Scan(&hash);e!=nil||hash!=expected{return errVoiceClaimReview}
  guard,e:=rankGuardForCurrentSchema(ctx,tx);if e!=nil{return errVoiceClaimReview}
  if _,e=tx.Exec(ctx,"SET LOCAL search_path=pg_catalog");e!=nil{return errVoiceClaimReview};if _,e=tx.Exec(ctx,guard);e!=nil{return errVoiceClaimReview};return nil
 })
}

// Tagged source-only dedicated listener constructor with the actual exact
// owner schema verifier forced. No returned listener is started here.
func(s *Service) BuildPrivateVoiceAuthorityM069Review(ctx context.Context,in PrivateVoiceAuthorityReviewInputs)(*http.Server,error){
 if in.ExpectedSchemaSHA256!=rankVoiceM069CatalogPin{return nil,errVoiceClaimReview};in.CheckSchema=s.CheckPrivateVoiceOwnerSchemaReview;return s.BuildPrivateVoiceAuthorityReview(ctx,in)
}

// Tagged source-only plan issuance uses exact real schema guard in addition
// to the independently reviewed operational proof. No public/admin route.
func(s *Service) issuePrivateVoicePlanM069Review(ctx context.Context,in PrivateVoicePlanReviewInputs)(voicepermitreview.Signed,error){
 if in.ExpectedSchemaSHA256!=rankVoiceM069CatalogPin||in.VerifyOperational==nil{return voicepermitreview.Signed{},errVoiceClaimReview};proof:=in.VerifyOperational
 in.VerifyOperational=func(ctx context.Context,spec voicepermitreview.PrivateAuthoritySpec,intent voicepermitreview.Intent,schema,recovery,observerExpected string)error{if e:=s.CheckPrivateVoiceOwnerSchemaReview(ctx,schema);e!=nil{return e};return proof(ctx,spec,intent,schema,recovery,observerExpected)};return s.issuePrivateVoicePlanReview(ctx,in)
}
