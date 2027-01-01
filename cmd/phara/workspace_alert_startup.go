package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"phara/internal/auth"
	"phara/internal/platform"
	"phara/internal/quietdelivery"
)

var errWorkspaceAlertInputs=errors.New("protected Workspace optional alert startup inputs unavailable")

// Fixed protected files only, no arbitrary environment path and no new
// Compose mount in this review. Read only on explicit flag, never log data.
func readOrdinaryWorkspaceAlertFile(name string)([]byte,error){
	limit:=int64(128)
	switch name{
	case "seed.json":limit=1<<20
	case "alert-signing-seed","fence-owner-seed","ring-witness-seed","ring-permit-public":
	default:return nil,errWorkspaceAlertInputs
	}
	path:=filepath.Join("/run/secrets","phara_workspace_alert_"+name)
	info,e:=os.Lstat(path)
	if e!=nil||!info.Mode().IsRegular()||info.Mode().Perm()!=0400&&info.Mode().Perm()!=0440||info.Size()<1||info.Size()>limit{return nil,errWorkspaceAlertInputs}
	f,e:=os.Open(path);if e!=nil{return nil,errWorkspaceAlertInputs};defer f.Close()
	actual,e:=f.Stat();if e!=nil||!os.SameFile(info,actual)||!actual.Mode().IsRegular()||actual.Mode().Perm()!=info.Mode().Perm(){return nil,errWorkspaceAlertInputs}
	raw,e:=io.ReadAll(io.LimitReader(f,limit+1))
	if e!=nil||int64(len(raw))!=actual.Size()||int64(len(raw))>limit{return nil,errWorkspaceAlertInputs}
	return raw,nil
}
func exactWorkspaceAlertKey(raw []byte)([]byte,error){
	value:=string(bytes.TrimSpace(raw));k,e:=base64.StdEncoding.Strict().DecodeString(value)
	if e!=nil||len(k)!=32||base64.StdEncoding.EncodeToString(k)!=value||bytes.Equal(k,make([]byte,32)){return nil,errWorkspaceAlertInputs}
	return k,nil
}
func ordinaryWorkspaceAlertInputs(read func(string)([]byte,error),seedPin,alertPin string,tickets platform.Verifier)(auth.OrdinaryWorkspaceAlertConfig,error){
	var out auth.OrdinaryWorkspaceAlertConfig
	if read==nil{return out,errWorkspaceAlertInputs}
	d,e:=hex.DecodeString(seedPin);if e!=nil||len(d)!=32||hex.EncodeToString(d)!=seedPin{return out,errWorkspaceAlertInputs};copy(out.ExpectedSeed[:],d)
	p,e:=exactWorkspaceAlertKey([]byte(alertPin));if e!=nil||base64.StdEncoding.EncodeToString(p)!=alertPin{return out,errWorkspaceAlertInputs};out.ExpectedAlertPublic=p
	raw,e:=read("seed.json");if e!=nil||len(raw)>1<<20||!platform.DecodeStrictJSON(bytes.TrimSpace(raw),&out.Seed){return out,errWorkspaceAlertInputs}
	// The committed digest domain is itself canonical. Exact parser rejects
	// unknown/duplicate fields, short arrays and alternate JSON encodings.
	actual,e:=out.Seed.Digest();if e!=nil||actual!=out.ExpectedSeed{return out,errWorkspaceAlertInputs}
	canonical,e:=json.Marshal(out.Seed);if e!=nil||!bytes.Equal(bytes.TrimSpace(raw),canonical){return out,errWorkspaceAlertInputs}
	if out.Seed.Binding.Scope!=tickets.Scope{return out,errWorkspaceAlertInputs}
	out.Tickets=tickets
	readKey:=func(name string)([]byte,error){raw,e:=read(name);if e!=nil{return nil,errWorkspaceAlertInputs};defer clear(raw);return exactWorkspaceAlertKey(raw)}
	k,e:=readKey("alert-signing-seed");if e!=nil{return out,e};out.AlertKey=ed25519.NewKeyFromSeed(k);clear(k)
	k,e=readKey("fence-owner-seed");if e!=nil{return out,e};out.OwnerEventKey=ed25519.NewKeyFromSeed(k);clear(k)
	k,e=readKey("ring-witness-seed");if e!=nil{return out,e};out.RingWitnessKey=ed25519.NewKeyFromSeed(k);clear(k)
	out.PermitPublic,e=readKey("ring-permit-public");if e!=nil{return out,e}
	if !bytes.Equal(out.ExpectedAlertPublic,out.AlertKey.Public().(ed25519.PublicKey))||!bytes.Equal(out.Seed.OwnerKey[:],out.OwnerEventKey.Public().(ed25519.PublicKey)){return out,errWorkspaceAlertInputs}
	return out,nil
}
func configureOrdinaryWorkspaceAlerts(ctx context.Context,s *auth.Service)(func(),error){
	flag:=envOr("PHARA_WORKSPACE_ALERTS_ENABLED","0")
	if flag=="0"{return s.ConfigureOrdinaryWorkspaceAlerts(ctx,flag,auth.OrdinaryWorkspaceAlertConfig{})}
	if flag!="1"{return nil,errWorkspaceAlertInputs}
	scope,e:=platform.ScopeEnv();if e!=nil{return nil,errWorkspaceAlertInputs}
	key,e:=platform.SecretEnv("PHARA_PLATFORM_PUBLIC_KEY");if e!=nil{return nil,errWorkspaceAlertInputs}
	id:=os.Getenv("PHARA_PLATFORM_SIGNING_KEY_ID");if !platform.ValidKeyID(id){return nil,errWorkspaceAlertInputs}
	tickets:=platform.Verifier{Scope:scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{id:key},KeyNotAfter:map[string]time.Time{}}
	previous,prior,until,e:=platform.PreviousKey("PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY",id,time.Now());if e!=nil{return nil,errWorkspaceAlertInputs}
	if previous!=""{tickets.Keys[previous]=prior;tickets.KeyNotAfter[previous]=until}
	config,e:=ordinaryWorkspaceAlertInputs(readOrdinaryWorkspaceAlertFile,os.Getenv("PHARA_WORKSPACE_ALERT_SEED_SHA256"),os.Getenv("PHARA_WORKSPACE_ALERT_PUBLIC_KEY"),tickets)
	if e!=nil{return nil,e}
	defer clear(config.AlertKey);defer clear(config.OwnerEventKey);defer clear(config.RingWitnessKey)
	return s.ConfigureOrdinaryWorkspaceAlerts(ctx,flag,config)
}
