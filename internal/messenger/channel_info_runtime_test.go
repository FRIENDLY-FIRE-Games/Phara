package messenger

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOrdinaryChannelInfoStartupOffAndRefusal(t *testing.T) {
	for _, setting := range []string{"", "false", "true", "TRUE", "1", " true "} {
		s := Server{}
		err := s.ConfigureOrdinaryChannelInfo(context.Background(), make([]byte, 32), setting)
		if (err == nil) != (setting == "" || setting == "false") {
			t.Fatalf("unexpected startup decision %q: %v", setting, err)
		}
		if s.ordinaryChannelInfoReady(context.Background()) {
			t.Fatal("not ready without exact store")
		}
		for _, suffix := range []string{"personal-preferences", "info-metadata"} {
			for _, method := range []string{http.MethodGet, http.MethodPut} {
				w := httptest.NewRecorder()
				s.Handler().ServeHTTP(w, httptest.NewRequest(method, "/api/messenger/v1/channels/00000000-0000-0000-0000-000000000001/"+suffix, nil))
				if w.Code != http.StatusNotFound {
					t.Fatalf("disabled route exposed %s %s: %d", method, suffix, w.Code)
				}
			}
		}
	}
}
