package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAccessRoutesRequireSessionAndOrigin(t *testing.T) {
	const origin = "https://phara.example.test"
	service := &Service{origin: origin}
	mux := http.NewServeMux()
	service.Register(mux)
	service.RegisterDocumentImages(mux, "")
	service.RegisterAccountMail(t.Context(), mux, SMTP{})
	for _, route := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/auth/teams"},
		{http.MethodPost, "/api/auth/teams"},
		{http.MethodGet, "/api/auth/teams/1/members"},
		{http.MethodPut, "/api/auth/teams/1/members"},
		{http.MethodDelete, "/api/auth/teams/1/members/2"},
		{http.MethodGet, "/api/spaces"},
		{http.MethodPost, "/api/spaces"},
		{http.MethodGet, "/api/spaces/1"},
		{http.MethodGet, "/api/audit"},
		{http.MethodGet, "/api/spaces/1/audit"},
		{http.MethodPut, "/api/spaces/1/domains"},
		{http.MethodPut, "/api/spaces/1/teams/2"},
		{http.MethodDelete, "/api/spaces/1/teams/2"},
		{http.MethodPut, "/api/spaces/1/owner"},
		{http.MethodPost, "/api/auth/admin/owner-totp"},
		{http.MethodGet, "/api/spaces/1/library"},
		{http.MethodPost, "/api/spaces/1/folders"},
		{http.MethodPost, "/api/spaces/1/documents"},
		{http.MethodGet, "/api/spaces/1/documents/2"},
		{http.MethodPut, "/api/spaces/1/documents/2/draft"},
		{http.MethodPost, "/api/spaces/1/documents/2/publish"},
		{http.MethodGet, "/api/spaces/1/documents/2/mentions"},
		{http.MethodGet, "/api/spaces/1/documents/2/sync"},
		{http.MethodPost, "/api/spaces/1/documents/2/sync"},
		{http.MethodDelete, "/api/spaces/1/documents/2/sync"},
		{http.MethodGet, "/api/spaces/1/documents/2/editors"},
		{http.MethodPost, "/api/spaces/1/documents/2/mode"},
		{http.MethodGet, "/api/spaces/1/documents/2/retained-drafts/1"},
		{http.MethodGet, "/api/spaces/1/documents/2/versions"},
		{http.MethodGet, "/api/spaces/1/documents/2/versions/1"},
		{http.MethodPost, "/api/spaces/1/documents/2/versions/1/restore"},
		{http.MethodGet, "/api/document-link-targets"},
		{http.MethodGet, "/api/documents/search"},
		{http.MethodPost, "/api/auth/cli/authorize"},
		{http.MethodGet, "/api/auth/cli/connections"},
		{http.MethodDelete, "/api/auth/cli/connections/1"},
		{http.MethodGet, "/api/auth/service-accounts"},
		{http.MethodPost, "/api/auth/service-accounts"},
		{http.MethodPost, "/api/auth/service-accounts/1/credentials"},
		{http.MethodDelete, "/api/auth/service-accounts/1/credentials/2"},
		{http.MethodGet, "/api/spaces/1/service-access"},
		{http.MethodPut, "/api/spaces/1/service-access/2"},
		{http.MethodDelete, "/api/spaces/1/service-access/2"},
		{http.MethodPost, "/api/spaces/1/documents/2/images"},
		{http.MethodGet, "/api/spaces/1/documents/2/images/example"},
	} {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			req := httptest.NewRequest(route.method, origin+route.path, nil)
			req.Header.Set("Origin", origin)
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, req)
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("without session got %d, want 401", response.Code)
			}
			if route.method == http.MethodGet {
				return
			}
			req = httptest.NewRequest(route.method, origin+route.path, nil)
			req.Header.Set("Origin", "https://other.example.test")
			response = httptest.NewRecorder()
			mux.ServeHTTP(response, req)
			if response.Code != http.StatusForbidden {
				t.Fatalf("from another origin got %d, want 403", response.Code)
			}
		})
	}
}
