package auth

// Review-only private permit paths. No public mux or runtime registration.
import (
    "bytes"
    "crypto/ed25519"
    "encoding/json"
    "io"
    "net/http"

    "phara/internal/platform"
    "phara/internal/quietdelivery"
)

func(s *Service) prospectiveRingPermitHandlerReview(c prospectiveRingReceiverOwnerConfig,key ed25519.PrivateKey)http.Handler{
    slots:=make(chan struct{},8)
    return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
        w.Header().Set("Cache-Control","no-store")
        deny:=func(){w.WriteHeader(http.StatusNotFound)}
        if r==nil||r.URL==nil||r.Host!=c.Host||r.Method!=http.MethodPost||r.URL.RawPath!=""||r.URL.RawQuery!=""||r.URL.ForceQuery||r.URL.Fragment!=""||r.Body==nil||r.ContentLength<=0||r.ContentLength>4096||len(r.TransferEncoding)!=0||len(r.Header.Values("Content-Type"))!=1||r.Header.Get("Content-Type")!="application/json"||c.PeerSPKI==([32]byte{})||!ordinaryDirectPeer(r,c.PeerSPKI){deny();return}
        for _,name:=range []string{"Cookie","Origin","Authorization","Content-Encoding","X-Phara-Account","X-Forwarded-Client-Cert","X-Client-Cert"}{if len(r.Header.Values(name))!=0{deny();return}}
        tickets:=r.Header.Values("X-Phara-Capability");if len(tickets)!=1||len(tickets[0])==0||len(tickets[0])>2048{deny();return}
        select{case slots<-struct{}{}:defer func(){<-slots}();default:w.WriteHeader(http.StatusServiceUnavailable);return}
        body,e:=io.ReadAll(io.LimitReader(r.Body,4097));var q quietdelivery.RingPermitWireRequest
        if e!=nil||len(body)!=int(r.ContentLength)||!platform.DecodeStrictJSON(body,&q){deny();return}
        canonical,e:=json.Marshal(q);if e!=nil||!bytes.Equal(body,canonical)||len(q.WitnessSignature)!=ed25519.SignatureSize{deny();return}
        var out quietdelivery.RingPermitWireResponse
        switch r.URL.Path{
        case quietdelivery.RingPermitIssuePath:
            if q.Nonce!=""||q.Permit!=(quietdelivery.ProspectiveRingPermit{})||q.PermitSignature!=nil||!platform.ValidID(q.DispatchID){deny();return}
            out.Permit,out.Signature,e=s.issueProspectiveRingPermitReview(r.Context(),c,key,tickets[0],q.DispatchID,q.Witness,q.WitnessSignature)
        case quietdelivery.RingPermitRevalidatePath:
            if q.DispatchID!=q.Permit.DispatchID||!platform.ValidID(q.Nonce)||len(q.PermitSignature)!=ed25519.SignatureSize{deny();return}
            out.Confirmation,out.Signature,e=s.revalidateProspectiveRingPermitReview(r.Context(),c,key,tickets[0],q.Nonce,q.Witness,q.WitnessSignature,q.Permit,q.PermitSignature)
        default:deny();return
        }
        if e!=nil||len(out.Signature)!=ed25519.SignatureSize{deny();return}
        raw,e:=json.Marshal(out);if e!=nil||len(raw)>4096{deny();return}
        w.Header().Set("Content-Type","application/json")
        _,_=w.Write(raw)
    })
}
