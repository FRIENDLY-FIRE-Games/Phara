//go:build phara_quiet_pair_fixture

package auth

import (
 "context"
 "crypto/ed25519"
 "net/http"
 "os"

 "phara/internal/quietdelivery"
)
type WorkspaceQuietControlHTTPFixture struct{Handler http.Handler; Cookie,Origin string; Account int64; Stop func()}
func(f QuietEpochAdmissionFixture) PrepareWorkspaceQuietControlHTTPFixture(ctx context.Context,seed quietdelivery.ProspectiveFenceSeed,client *quietdelivery.ProspectiveFenceRuntimeClient)(WorkspaceQuietControlHTTPFixture,error){
 var out WorkspaceQuietControlHTTPFixture
 if !f.runtimeFixtureOK()||os.Getenv("PHARA_WORKSPACE_QUIET_CONTROL_FIXTURE")!="1"||client==nil{return out,errProspectivePolicy}
 d,e:=seed.Digest();if e!=nil{return out,e}
 _,alert,e:=ed25519.GenerateKey(nil);if e!=nil{return out,e}
 s:=f.s
 if e=s.ConfigureOrdinaryPresence(ctx,"1");e!=nil{return out,e}
 config:=OrdinaryWorkspaceAlertConfig{Seed:seed,ExpectedSeed:d,AlertKey:alert,ExpectedAlertPublic:alert.Public().(ed25519.PublicKey),OwnerEventKey:f.config.OwnerKey,RingWitnessKey:f.config.Ring.SigningKey,PermitPublic:f.config.PermitKey,Tickets:f.config.Ring.Tickets}
 stopAlert,e:=s.ConfigureOrdinaryWorkspaceAlerts(ctx,"1",config);if e!=nil{return out,e}
 stopRuntime,e:=s.startOrdinaryQuietFenceRuntimeClient(ctx,s.workspaceAlertReviewConfig.Fence,client);if e!=nil{stopAlert();return out,e}
 if e=s.ConfigureOrdinaryWorkspaceQuietControl("1");e!=nil{stopRuntime();stopAlert();return out,e}
 mux:=http.NewServeMux();s.Register(mux)
 return WorkspaceQuietControlHTTPFixture{Handler:mux,Cookie:f.sessionToken,Origin:s.origin,Account:f.Actor,Stop:func(){stopRuntime();stopAlert()}},nil
}
// No direct DB delivery or fake ACK in this fixture. Actual configured runtime
// ticks run through the same pinned client used in ordinary startup.
