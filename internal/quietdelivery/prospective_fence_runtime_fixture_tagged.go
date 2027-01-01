//go:build phara_quiet_pair_fixture

package quietdelivery

import (
 "context"
 "net"
 "net/http"
 "os"
)

// Only exact marked hosted test binary; ordinary builds cannot replace the
// fixed messenger endpoint. TLS hostname and both SPKI pins remain in force.
func(c *ProspectiveFenceRuntimeClient) BindLoopbackFixture(address string)error{
 if os.Getenv("PHARA_QUIET_FENCE_RUNTIME_FIXTURE")!="1"||os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"||c==nil||c.http==nil{return errProspectiveFenceRuntime}
 host,_,e:=net.SplitHostPort(address);if e!=nil||host!="127.0.0.1"{return errProspectiveFenceRuntime}
 tr,ok:=c.http.Transport.(*http.Transport);if !ok{return errProspectiveFenceRuntime}
 tr.DialContext=func(ctx context.Context,network,target string)(net.Conn,error){if target!=prospectiveFenceRuntimeHost{return nil,errProspectiveFenceRuntime};return (&net.Dialer{}).DialContext(ctx,network,address)}
 return nil
}
