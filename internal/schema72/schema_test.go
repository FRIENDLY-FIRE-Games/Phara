package schema72

import (
	"strings"
	"testing"
)

func TestExactMeasuredQuietCatalogContract(t *testing.T) {
	if OwnerVersion != 72 || MessengerVersion != 10 || OwnerPin != "31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02" || MessengerPin != "548dd9d324a8488550ebe447ea35180020fbc6faf33693fe03f89af3040cefec" {
		t.Fatal("wrong measured contract")
	}
	for _, name := range []string{"owner-catalog.query", "messenger-catalog.query", "owner-acl.query", "messenger-acl.query", "messenger-prior-shape10.query", "messenger-prior-acl10.query"} {
		q, e := body(name)
		if e != nil || strings.Contains(q, "72727272-7272-4272-8272-727272727272") || strings.Contains(q, "BEGIN READ ONLY") {
			t.Fatal("fixture scope or transaction leaked", name)
		}
	}
	owner, _ := body("owner-catalog.query")
	if !strings.Contains(owner, "phara_presence_review_app_socket_bindings") || !strings.Contains(owner, "generate_series(1,72)") || !strings.Contains(owner, "oid=10 AND rolcanlogin AND rolsuper") || !strings.Contains(owner, "(SELECT count(*) FROM rel)=31") {
		t.Fatal("owner strict inventory/source pin changed")
	}
	messenger, _ := body("messenger-catalog.query")
	if !strings.Contains(messenger, "generate_series(1,10)") || !strings.Contains(messenger, "(SELECT count(*) FROM rel)=10") || !strings.Contains(messenger, "phara_messenger_bootstrap") {
		t.Fatal("Messenger strict inventory/source pin changed")
	}
}
