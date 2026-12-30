package main

import (
 "bytes"
 "crypto/ed25519"
 "crypto/tls"
 "crypto/x509"
 "encoding/json"
 "encoding/pem"
 "io"
 "os"
 "syscall"
 "golang.org/x/sys/unix"
 "phara/internal/messenger"
 "phara/internal/platform"
 "phara/internal/voicepermitreview"
)

const installedVoiceDirectPath="/run/phara-voice-supervised-direct/runtime"

func readInstalledVoiceDirectProvider(scope,compiledSchema string)messenger.VoiceDirectStartupProvider{
 if !platform.ValidID(scope)||!voicepermitreview.ReviewHash(compiledSchema){return nil}
 // Fixed root-owned immutable read-only mount. No configurable path, extra
 // file search, inherited system trust, executable hook or secret in env.
 dir,e:=os.Lstat(installedVoiceDirectPath);if e!=nil||!dir.IsDir()||dir.Mode().Perm()!=0555{return nil}
 info,ok:=dir.Sys().(*syscall.Stat_t);if !ok||info.Uid!=0{return nil}
 var stat unix.Statfs_t;if unix.Statfs(installedVoiceDirectPath,&stat)!=nil||stat.Flags&unix.ST_RDONLY==0{return nil}
 root,e:=os.OpenRoot(installedVoiceDirectPath);if e!=nil{return nil};defer root.Close()
 read:=func(name string,uid uint32,mode os.FileMode,limit int64)([]byte,bool){
  info,e:=root.Lstat(name);if e!=nil||!info.Mode().IsRegular()||info.Mode().Perm()!=mode{return nil,false};st,ok:=info.Sys().(*syscall.Stat_t);if !ok||st.Uid!=uid||st.Nlink!=1||info.Size()<=0||info.Size()>limit{return nil,false}
  f,e:=root.Open(name);if e!=nil{return nil,false};defer f.Close();actual,e:=f.Stat();if e!=nil||!os.SameFile(info,actual)||actual.Mode()!=info.Mode()||actual.Size()!=info.Size(){return nil,false};b,e:=io.ReadAll(io.LimitReader(f,limit+1));return b,e==nil&&int64(len(b))==info.Size()
 }
 signed:=func(name string)(voicepermitreview.Signed,bool){raw,ok:=read(name,0,0444,8192);var s voicepermitreview.Signed;if !ok||json.Unmarshal(raw,&s)!=nil{return s,false};canonical,e:=json.Marshal(s);return s,e==nil&&bytes.Equal(raw,canonical)}
 plan,ok:=signed("plan.json");if !ok{return nil};ready,ok:=signed("readiness.json");if !ok{return nil}
 authority,ok:=read("authority.pub",0,0444,ed25519.PublicKeySize);if !ok||len(authority)!=ed25519.PublicKeySize{return nil};observer,ok:=read("observer.pub",0,0444,ed25519.PublicKeySize);if !ok||len(observer)!=ed25519.PublicKeySize{return nil}
 ca,ok:=read("ca.pem",0,0444,8192);if !ok{return nil};block,rest:=pem.Decode(ca);if block==nil||block.Type!="CERTIFICATE"||len(bytes.TrimSpace(rest))!=0{return nil};cert,e:=x509.ParseCertificate(block.Bytes);if e!=nil||!cert.IsCA{return nil};roots:=x509.NewCertPool();roots.AddCert(cert)
 leaf,ok:=read("runtime.crt",0,0444,8192);if !ok{return nil};key,ok:=read("runtime.key",10001,0400,8192);if !ok{return nil};defer clear(key);pair,e:=tls.X509KeyPair(leaf,key);if e!=nil{return nil}
 sfuKey,ok:=read("sfu.key",10001,0400,128);if !ok{return nil};defer clear(sfuKey);secret,ok:=read("sfu.secret",10001,0400,256);if !ok{return nil};defer clear(secret)
 for _,b:=range append(append([]byte(nil),sfuKey...),secret...){if b<0x21||b>0x7e{return nil}}
 provider,e:=messenger.NewVoicePrivateDirectProviderReview(messenger.VoicePrivateInstalledReviewInputs{Plan:plan,Readiness:ready,ExpectedScope:scope,ExpectedSchemaSHA256:compiledSchema,Authority:authority,Observer:observer,Roots:roots,Certificate:pair,SFUKey:string(sfuKey),SFUSecret:secret});if e!=nil{return nil};return provider
}
