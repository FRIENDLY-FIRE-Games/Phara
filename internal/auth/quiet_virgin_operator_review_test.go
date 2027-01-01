package auth
import("context";"testing")
func TestVirginEpochOperatorDefaultOffAndStrictRequest(t *testing.T){
 var s *Service
 stop,e:=s.ConfigureOrdinaryVirginEpochOperator(context.Background(),"0",OrdinaryVirginEpochOwnerConfig{});if e!=nil||stop==nil{t.Fatal(e)};stop()
 if _,e=s.ConfigureOrdinaryVirginEpochOperator(context.Background(),"1",OrdinaryVirginEpochOwnerConfig{});e==nil{t.Fatal("missing owner config accepted")}
 var request struct{Challenge string `json:"challenge"`;Password string `json:"password"`;Code string `json:"code"`}
 if !strictVirginOperatorRequest([]byte(`{"challenge":"a","password":"b","code":"123456"}`),&request,"challenge","password","code"){t.Fatal("valid shape denied")}
 for _,raw:=range []string{`{"Challenge":"a","password":"b","code":"123456"}`,`{"challenge":"a","password":"b","Password":"other","code":"123456"}`,`{"challenge":"a","password":null,"code":"123456"}`,`{"challenge":"a","password":"b","code":"123456","extra":0}`}{if strictVirginOperatorRequest([]byte(raw),&request,"challenge","password","code"){t.Fatal("bad shape accepted")}}
}
