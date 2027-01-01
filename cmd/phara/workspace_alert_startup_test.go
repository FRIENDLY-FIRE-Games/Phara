package main

import (
 "bytes"
 "context"
 "encoding/base64"
 "testing"
)
func TestOrdinaryWorkspaceAlertStartupDefault(t *testing.T){
 t.Setenv("PHARA_WORKSPACE_ALERTS_ENABLED","0")
 stop,e:=configureOrdinaryWorkspaceAlerts(context.Background(),nil)
 if e!=nil||stop==nil{t.Fatal("disabled must not require service/secrets",e)};stop()
 t.Setenv("PHARA_WORKSPACE_ALERTS_ENABLED","yes")
 if _,e:=configureOrdinaryWorkspaceAlerts(context.Background(),nil);e==nil{t.Fatal("invalid flag accepted")}
}
func TestExactWorkspaceAlertKey(t *testing.T){
 raw:=bytes.Repeat([]byte{7},32);good:=base64.StdEncoding.EncodeToString(raw)
 if got,e:=exactWorkspaceAlertKey([]byte(good+"\n"));e!=nil||!bytes.Equal(got,raw){t.Fatal("canonical key",e)}
 for _,bad:=range []string{"",good[:43],good[:42]+"B=",base64.StdEncoding.EncodeToString(make([]byte,32)),base64.StdEncoding.EncodeToString(raw[:31]),"-"+good[1:]}{
 if bad==good{continue};if got,e:=exactWorkspaceAlertKey([]byte(bad));e==nil{t.Fatalf("invalid key accepted length %d",len(got))}
 }
}
