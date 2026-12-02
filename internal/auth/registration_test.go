package auth

import (
	"slices"
	"testing"
)

func TestRegistrationDomainNormalization(t *testing.T) {
	got, ok := normalizeDomains([]string{" Example.org ", "dept.example.org", "example.org"})
	if !ok || !slices.Equal(got, []string{"dept.example.org", "example.org"}) {
		t.Fatalf("unexpected domain list: %v (%v)", got, ok)
	}
	for _, domain := range []string{"*.example.org", "example.org.", "@example.org", "x..y", "-x.test", "https://example.org"} {
		if _, ok := normalizeDomains([]string{domain}); ok {
			t.Fatalf("accepted invalid domain %q", domain)
		}
	}
	if got := registrationDomain("employee@Dept.Example.org"); got != "dept.example.org" {
		t.Fatalf("domain of a subdomain address is %q", got)
	}
}
