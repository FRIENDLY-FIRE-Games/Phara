package auth

import "testing"

func TestDocumentRestorationRequiresPrivilegedSession(t *testing.T) {
	for _, test := range []struct {
		name    string
		account browserSession
		allowed bool
	}{
		{"owner with TOTP", browserSession{ID: 2, MFA: true}, true},
		{"owner before TOTP", browserSession{ID: 2}, false},
		{"administrator with TOTP", browserSession{ID: 3, Admin: true, MFA: true}, true},
		{"administrator before TOTP", browserSession{ID: 3, Admin: true}, false},
		{"other owner or editor", browserSession{ID: 4, MFA: true}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if allowed := canRestoreDocument(test.account, 2); allowed != test.allowed {
				t.Fatalf("canRestoreDocument = %t, want %t", allowed, test.allowed)
			}
		})
	}
}
