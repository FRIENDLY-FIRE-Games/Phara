package auth

import "testing"

func TestSpaceLinkURL(t *testing.T) {
	for _, value := range []string{"https://example.test", "http://localhost:3000/path#anchor", "https://example.test/a%20b?q=1", "https://[::1]:8080/health", "HTTPS://example.test"} {
		if !validSpaceLinkURL(value) {
			t.Errorf("rejected safe URL %q", value)
		}
	}
	for _, value := range []string{"javascript:alert(1)", "data:text/html,test", "file:///C:/test", "mailto:a@example.test", "//example.test", "https:example.test", "https:///path", "https://", "https://user:secret@example.test", "https://example.test:0", "https://example.test:65536", "https://example.test:", "https://a\\b.test", "https://example.test/a b", "https://example.test/\n", "https://example.test/\t"} {
		if validSpaceLinkURL(value) {
			t.Errorf("accepted unsafe URL %q", value)
		}
	}
}
