//go:build phara_quiet_pair_fixture

package auth

import (
 "bytes"
 "context"
 "encoding/json"
 "fmt"
 "io"
 "net/http"
 "net/http/httptest"
 "os"
 "time"

 "phara/internal/platform"
 "phara/internal/quietdelivery"
)

type VirginOperatorFixture struct{
 owner QuietEpochAdmissionFixture
 server *httptest.Server
 peer int64
 peerToken string
 stop func()
}
func(f QuietEpochAdmissionFixture) NewVirginOperatorFixture(ctx context.Context,pin quietdelivery.VirginEpochPin,tls platform.PrivateMTLSConfigReview)(*VirginOperatorFixture,error){
 if os.Getenv("PHARA_QUIET_VIRGIN_OPERATOR_FIXTURE")!="1"||os.Getenv("PHARA_QUIET_VIRGIN_PAIR_FIXTURE")!="1"||os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"||f.s==nil{return nil,errProspectivePolicy}
 var peer int64
 if e:=f.s.db.QueryRow(ctx,"INSERT INTO phara_accounts(email,activated_at) VALUES('epoch-foreign@example.test',clock_timestamp()) RETURNING id").Scan(&peer);e!=nil{return nil,e}
 token,hash:=newToken()
 if _,e:=f.s.db.Exec(ctx,"INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,platform_session_id,platform_session_epoch) VALUES($1,$2,clock_timestamp()+interval '5 minutes',$3,1)",hash,peer,platform.RandomID());e!=nil{return nil,e}
 if _,e:=f.s.db.Exec(ctx,"INSERT INTO phara_presence_review_choices(account_id,mode) VALUES($1,'available')",peer);e!=nil{return nil,e}
 mux:=http.NewServeMux();server:=httptest.NewUnstartedServer(mux)
 f.s.origin="https://"+server.Listener.Addr().String();f.s.secure=true
 if e:=f.s.ConfigureOrdinaryPresence(ctx,"1");e!=nil{server.Close();return nil,e}
 off:=http.NewServeMux();f.s.Register(off)
 w:=httptest.NewRecorder();off.ServeHTTP(w,httptest.NewRequest("POST",f.s.origin+ordinaryVirginEpochRoute+"prepare",bytes.NewBufferString("{}")))
 if w.Code!=404{server.Close();return nil,errProspectivePolicy}
 stop,e:=f.s.ConfigureOrdinaryVirginEpochOperator(ctx,"1",OrdinaryVirginEpochOwnerConfig{Pin:pin,OwnerKey:f.config.OwnerKey,WitnessKey:f.config.Ring.SigningKey,PermitPublic:f.config.PermitKey,Tickets:f.config.Ring.Tickets,WriterTLS:tls})
 if e!=nil{server.Close();return nil,e}
 f.s.Register(mux);server.StartTLS()
 return &VirginOperatorFixture{owner:f,server:server,peer:peer,peerToken:token,stop:stop},nil
}
func(f *VirginOperatorFixture) Close(){f.server.Close();f.stop()}
func(f *VirginOperatorFixture) Request(ctx context.Context,action,challenge string,foreign,wrongOrigin bool)(int,string,string,error){
 if f==nil||f.server==nil{return 0,"","",errProspectivePolicy}
 body:=map[string]string{}
 if action!="prepare"{body["challenge"]=challenge}
 if action=="approve"{body["password"]=f.owner.password;body["code"]=totpCode(f.owner.secret,f.owner.s.now().Unix()/30)}
 raw,e:=json.Marshal(body);if e!=nil{return 0,"","",e}
 req,e:=http.NewRequestWithContext(ctx,"POST",f.server.URL+ordinaryVirginEpochRoute+action,bytes.NewReader(raw));if e!=nil{return 0,"","",e}
 origin:=f.server.URL;if wrongOrigin{origin="https://wrong.example.invalid"}
 actor,token:=f.owner.Actor,f.owner.sessionToken;if foreign{actor,token=f.peer,f.peerToken}
 req.Header.Set("Origin",origin);req.Header.Set("Content-Type","application/json");req.Header.Set("X-Phara-Account",fmt.Sprint(actor));req.Header.Set("X-Phara-Presence-Scope",f.owner.Scope);req.AddCookie(&http.Cookie{Name:"__Host-phara_session",Value:token})
 client:=f.server.Client();client.Timeout=15*time.Second
 res,e:=client.Do(req);if e!=nil{return 0,"","",e};defer res.Body.Close()
 payload,e:=io.ReadAll(io.LimitReader(res.Body,2<<20));if e!=nil{return 0,"","",e}
 var summary virginOperatorSummary
 if res.StatusCode==200||res.StatusCode==202{if !platform.DecodeStrictJSON(payload,&summary){return 0,"","",errProspectivePolicy}}
 return res.StatusCode,summary.Challenge,summary.SeedDigest,nil
}
func(f *VirginOperatorFixture) Capability(ctx context.Context,pin quietdelivery.VirginEpochPin,foreign bool)(bool,error){
 if f==nil||f.server==nil{return false,errProspectivePolicy}
 req,e:=http.NewRequestWithContext(ctx,"GET",f.server.URL+"/api/auth/session",nil);if e!=nil{return false,e}
 actor,token:=f.owner.Actor,f.owner.sessionToken;if foreign{actor,token=f.peer,f.peerToken}
 req.Header.Set("X-Phara-Account",fmt.Sprint(actor));req.AddCookie(&http.Cookie{Name:"__Host-phara_session",Value:token})
 res,e:=f.server.Client().Do(req);if e!=nil{return false,e};defer res.Body.Close()
 if res.StatusCode!=200{return false,errProspectivePolicy}
 var session struct{Virgin *virginEpochCapability `json:"virginEpochOperator"`}
 if e=json.NewDecoder(io.LimitReader(res.Body,65536)).Decode(&session);e!=nil{return false,e}
 if session.Virgin==nil{return false,nil}
 p:=session.Virgin;b:=pin.Binding;d,e:=pin.Digest()
 if e!=nil||p.Version!=1||p.Account!=actor||p.Scope!=b.Scope||p.Incarnation!=b.Incarnation||p.DeliveryEpoch!=b.DeliveryEpoch||p.WriterInstance!=b.WriterInstance||p.ReleaseDigest!=fmt.Sprintf("%x",pin.ReleaseDigest)||p.PinDigest!=fmt.Sprintf("%x",d){return false,errProspectivePolicy};return true,nil
}

func(f *VirginOperatorFixture) ReadProvisioningSeed(ctx context.Context,pin quietdelivery.VirginEpochPin,expected [32]byte)(quietdelivery.ProspectiveFenceSeed,error){return f.owner.s.ReadCommittedVirginOwnerSeed(ctx,pin,expected)}
