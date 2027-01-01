//go:build linux

package quietdelivery

import (
 "os"
 "testing"
)
func TestVirginEpochProtectedRoleActualMount(t *testing.T){
 if os.Getenv("PHARA_QUIET_VIRGIN_PROTECTED_FIXTURE")!="1"||os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"{t.Skip("separate marked hosted role mount fixture")}
 if os.Geteuid()!=10001||os.Getegid()!=10001{t.Fatal("wrong fixture role")}
 if p,e:=ReadVirginEpochRuntimePin(os.Getenv("PHARA_TEST_PIN_SHA"));e!=nil||!p.Valid(){t.Fatal("protected pinned synthetic config",e)}
 if k,e:=ReadVirginEpochRuntimeKey("ring-permit-public");e!=nil||k!=([32]byte{4}){t.Fatal("protected synthetic public key",e)}
 if _,e:=ReadVirginEpochRuntimeFile("owner-signing-seed");e==nil{t.Fatal("insecure file mode accepted")}
 if _,e:=ReadVirginEpochRuntimeFile("ring-witness-public");e==nil{t.Fatal("wrong UID/GID accepted")}
 if _,e:=ReadVirginEpochRuntimeFile("unsupported");e==nil{t.Fatal("unknown role source accepted")}
 t.Log("PASS actual unprivileged protected role mounts, exact pin and public identity, wrong owner and mode denied")
}
