package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func verifySpaceLinks(t *testing.T, ctx context.Context, mux *http.ServeMux, tokens []string) {
	t.Helper()
	type link struct {
		ID        int64
		Name, URL string
		Version   int64
	}
	type catalog struct {
		Links   []link
		CanEdit bool
	}
	request := func(actor int, method, path, body string, status int) catalog {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, method, "http://127.0.0.1:8080"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://127.0.0.1:8080")
		if actor >= 0 {
			r.AddCookie(&http.Cookie{Name: "phara_session", Value: tokens[actor]})
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s actor %d: got %d want %d %s", method, path, actor, w.Code, status, w.Body.String())
		}
		var result catalog
		if status < 300 {
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	const route = "/api/spaces/1/links"
	const other = "/api/spaces/2/links"
	const data = `{"name":"<img src=x onerror=alert(1)>","url":"https://example.test/docs?a=1&b=2"}`
	request(-1, "GET", route, "", 401)
	request(3, "GET", route, "", 404)
	request(0, "GET", route, "", 404) // manage-only owner has no content grant.
	if got := request(2, "GET", route, "", 200); got.CanEdit || got.Links == nil || len(got.Links) != 0 {
		t.Fatalf("reader empty catalog: %+v", got)
	}
	crossOrigin := httptest.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:8080"+route, strings.NewReader(data))
	crossOrigin.Header.Set("Origin", "https://unrelated.example.test")
	crossOrigin.Header.Set("Content-Type", "application/json")
	crossOrigin.AddCookie(&http.Cookie{Name: "phara_session", Value: tokens[1]})
	denied := httptest.NewRecorder()
	mux.ServeHTTP(denied, crossOrigin)
	if denied.Code != http.StatusForbidden {
		t.Fatalf("cross-origin write: %d", denied.Code)
	}
	request(2, "POST", route, data, 403)
	request(3, "POST", route, data, 404)
	request(1, "POST", route, `{"name":"unsafe","url":"javascript:alert(1)"}`, 400)
	request(1, "POST", route, `{"name":" ","url":"https://example.test"}`, 400)
	got := request(1, "POST", route, data, 201)
	if !got.CanEdit || len(got.Links) != 1 || got.Links[0].Name != "<img src=x onerror=alert(1)>" || got.Links[0].Version != 1 {
		t.Fatalf("created: %+v", got)
	}
	original := got.Links[0]
	entry := fmt.Sprintf("%s/%d", route, original.ID)
	cross := fmt.Sprintf("%s/%d", other, original.ID)
	if read := request(2, "GET", route, "", 200); read.CanEdit || len(read.Links) != 1 || read.Links[0] != original {
		t.Fatalf("reader: %+v", read)
	}
	if read := request(1, "GET", other, "", 200); len(read.Links) != 0 {
		t.Fatalf("space leak: %+v", read)
	}
	request(2, "PUT", entry, `{"name":"Denied","url":"https://example.test","version":1}`, 403)
	request(1, "PUT", cross, `{"name":"Denied","url":"https://example.test","version":1}`, 404)
	got = request(1, "PUT", entry, `{"name":"Updated","url":"http://example.test/page#anchor","version":1}`, 200)
	if len(got.Links) != 1 || got.Links[0].Version != 2 || got.Links[0].Name != "Updated" {
		t.Fatalf("updated: %+v", got)
	}
	request(1, "DELETE", entry, `{"version":1}`, 409)
	request(2, "DELETE", entry, `{"version":2}`, 403)
	request(1, "DELETE", cross, `{"version":2}`, 404)
	if got = request(1, "DELETE", entry, `{"version":2}`, 200); len(got.Links) != 0 || got.Links == nil {
		t.Fatalf("deleted: %+v", got)
	}
}
