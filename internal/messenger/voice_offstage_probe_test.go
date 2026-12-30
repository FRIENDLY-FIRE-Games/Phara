package messenger

import (
 "context"
 "encoding/base64"
 "encoding/json"
 "strings"
 "testing"
 "time"
)
func TestVoiceOffStageProbeReadOnlyNoAdmission(t *testing.T){
 if r,e:=ProbeVoiceOffStage(context.Background(),VoiceOffStageProbeInputs{});e==nil||r.AdmissionReady{t.Fatal("missing trusted stage files returned readiness")}
 for _,raw:=range []string{"{}","{\"rooms\":[]}"}{if !offStageEmptyRooms([]byte(raw)){t.Fatal("empty rooms rejected")}}
 for _,raw:=range []string{"{\"rooms\":[{}]}","{\"rooms\":null}","{\"rooms\":[],\"rooms\":[]}","{\"other\":[]}","{}{}"}{if offStageEmptyRooms([]byte(raw)){t.Fatal("nonempty/ambiguous room response admitted",raw)}}
 now:=time.Now();token,e:=offStageRoomListToken("synthetic-key",[]byte(strings.Repeat("x",32)),now);if e!=nil{t.Fatal(e)};parts:=strings.Split(token,".");if len(parts)!=3{t.Fatal("token format")};raw,e:=base64.RawURLEncoding.DecodeString(parts[1]);if e!=nil{t.Fatal(e)};var c struct{Video map[string]bool `json:"video"`;Exp int64 `json:"exp"`};if json.Unmarshal(raw,&c)!=nil||len(c.Video)!=1||!c.Video["roomList"]||c.Exp!=now.Add(15*time.Second).Unix(){t.Fatal("OFF probe grant not only roomList")}
}
