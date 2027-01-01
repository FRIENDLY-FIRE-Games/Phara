//go:build phara_quiet_pair_fixture

package auth

import (
 "context"
 "os"

 "phara/internal/presence"
 "phara/internal/quietdelivery"
)
func(f QuietEpochAdmissionFixture) runtimeFixtureOK()bool{return os.Getenv("PHARA_QUIET_FENCE_RUNTIME_FIXTURE")=="1"&&os.Getenv("PHARA_QUIET_VIRGIN_PAIR_FIXTURE")=="1"&&os.Getenv("GITHUB_ACTIONS")=="true"&&os.Getenv("RUNNER_ENVIRONMENT")=="github-hosted"&&f.s!=nil}
func(f QuietEpochAdmissionFixture) RuntimeFenceMutation(ctx context.Context,seed quietdelivery.ProspectiveFenceSeed,step int)error{
 if !f.runtimeFixtureOK(){return errProspectivePolicy}
 b:=seed.Binding;binding:=prospectiveMutationBinding{Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch}
 switch step{
 case 1:return f.s.selectProspectiveModeReview(ctx,binding,f.Actor,f.sessionHash,prospectiveRecipientExpectation{GlobalGeneration:1,RecipientGeneration:1,GlobalVersion:1,PersonalVersion:0,AvailabilityRevision:1},1,presence.DoNotDisturb)
 case 2:return f.s.saveProspectiveRecipientPolicyReview(ctx,binding,f.Actor,f.sessionHash,prospectiveRecipientExpectation{GlobalGeneration:1,RecipientGeneration:2,GlobalVersion:1,PersonalVersion:0,AvailabilityRevision:2},true,prospectiveSchedule{Enabled:true,Zone:"UTC",Start:60,End:120})
 default:return errProspectivePolicy
 }
}
func(f QuietEpochAdmissionFixture) RuntimeFenceEnvelope(ctx context.Context,seed quietdelivery.ProspectiveFenceSeed)(quietdelivery.ProspectiveFenceEnvelope,[]byte,error){
 if !f.runtimeFixtureOK(){return quietdelivery.ProspectiveFenceEnvelope{},nil,errProspectivePolicy}
 c:=prospectiveFenceOwnerConfig{Ring:f.config.Ring,PermitKey:f.config.PermitKey,Seed:seed,EventKey:f.config.OwnerKey}
 return f.s.signProspectiveFenceDeliveryReview(ctx,c,f.Actor,2)
}
func(f QuietEpochAdmissionFixture) RuntimeFenceDrain(ctx context.Context,seed quietdelivery.ProspectiveFenceSeed,client *quietdelivery.ProspectiveFenceRuntimeClient)(bool,error){
 if !f.runtimeFixtureOK()||client==nil{return false,errProspectivePolicy}
 c:=prospectiveFenceOwnerConfig{Ring:f.config.Ring,PermitKey:f.config.PermitKey,Seed:seed,EventKey:f.config.OwnerKey}
 return f.s.drainProspectiveFenceRuntimeOnce(ctx,c,client.Deliver)
}
