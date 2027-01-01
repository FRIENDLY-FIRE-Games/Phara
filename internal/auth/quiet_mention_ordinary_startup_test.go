package auth

import (
 "context"
 "testing"
)
func TestOrdinaryMentionOwnerStartupDefaultOff(t *testing.T){
 var s *Service
 if server,e:=s.PrepareOrdinaryMentionOwnerServer(context.Background(),"0",OrdinaryMentionOwnerConfig{});e!=nil||server!=nil{t.Fatal("disabled private owner startup not inert",e)}
 if _,e:=s.PrepareOrdinaryMentionOwnerServer(context.Background(),"1",OrdinaryMentionOwnerConfig{});e==nil{t.Fatal("enabled without actual owner receipt authority")}
 if _,e:=s.PrepareOrdinaryMentionOwnerServer(context.Background(),"true",OrdinaryMentionOwnerConfig{});e==nil{t.Fatal("invalid flag")}
}
