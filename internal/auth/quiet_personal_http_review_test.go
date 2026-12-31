package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestM072QuietSettingsOffAndStrictShape(t *testing.T) {
	good := `{"expectedPolicy":1,"expectedPersonal":0,"overridden":true,"schedule":{"enabled":true,"zone":"Asia/Vladivostok","startMinute":1320,"endMinute":420}}`
	if _, e := parsePersonalQuietReviewChange([]byte(good)); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{`{"expectedPolicy":1,"expectedPersonal":0,"overridden":null,"schedule":{"enabled":true,"zone":"UTC","startMinute":1320,"endMinute":420}}`, `{"expectedPolicy":1,"expectedPersonal":0,"overridden":false,"schedule":{"enabled":true,"zone":"UTC","startMinute":1320,"endMinute":420}}`, `{"expectedPolicy":1,"expectedPersonal":0,"overridden":true,"accountId":7,"schedule":{"enabled":true,"zone":"UTC","startMinute":1320,"endMinute":420}}`, `{"expectedPolicy":1,"expectedPersonal":0,"overridden":true,"schedule":{"enabled":true,"zone":"UTC","startMinute":10,"endMinute":10}}`} {
		if _, e := parsePersonalQuietReviewChange([]byte(bad)); e == nil {
			t.Fatal("bad shape accepted")
		}
	}
	s := &Service{}
	w := httptest.NewRecorder()
	s.ownQuietReviewHTTP(w, httptest.NewRequest(http.MethodGet, ownQuietReviewRoute, nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatal("ordinary quiet endpoint enabled")
	}
}
