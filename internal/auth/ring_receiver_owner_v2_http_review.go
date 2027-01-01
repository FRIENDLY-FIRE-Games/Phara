package auth

// Review-only private HTTP adapter. No listener or production mux registration.
// The caller will need separately reviewed catalogue admission and epoch config.
import (
    "encoding/base64"
    "encoding/json"
    "net/http"
    "time"

    "phara/internal/quietdelivery"
)

func (s *Service) prospectiveRingReceiverOwnerHandlerReview(c prospectiveRingReceiverOwnerConfig) http.Handler {
    slots := make(chan struct{},8)
    return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request) {
        w.Header().Set("Cache-Control","no-store")
        select {
        case slots <- struct{}{}:
            defer func(){ <-slots }()
        default:
            w.WriteHeader(http.StatusServiceUnavailable)
            return
        }
        p,sig,err := s.prospectiveRingReceiverOwnerReview(r.Context(),c,r)
        if err != nil || len(sig) != 64 || p.ExpiresAt <= time.Now().UnixMilli() {
            w.WriteHeader(http.StatusNotFound)
            return
        }
        raw,err := json.Marshal(p)
        if err != nil || len(raw)>2048 {
            w.WriteHeader(http.StatusServiceUnavailable)
            return
        }
        w.Header().Set("Content-Type","application/json")
        w.Header().Set(quietdelivery.RingReceiverV2SignatureHeader,base64.RawStdEncoding.EncodeToString(sig))
        _,_ = w.Write(raw)
    })
}
