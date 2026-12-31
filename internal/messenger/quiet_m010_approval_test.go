package messenger

import (
	"crypto/sha256"
	"encoding/hex"
	"phara/internal/schema72"
	"testing"
)

func TestM010ExactPairedApproval(t *testing.T) {
	sum := sha256.Sum256([]byte(migration010Quiet))
	if hex.EncodeToString(sum[:]) != "00bc2465a8ab6037e00926c2097e19c2077f4690686885361d4529ba3cc690eb" {
		t.Fatal("measured DDL bytes changed")
	}
	for _, bad := range []string{"", "1", "true", schema72.OwnerPin} {
		t.Setenv("PHARA_MESSENGER_M010_APPROVAL", bad)
		if requireM010Approval() == nil {
			t.Fatal("unapproved migration")
		}
	}
	t.Setenv("PHARA_MESSENGER_M010_APPROVAL", schema72.MessengerPin)
	if requireM010Approval() != nil {
		t.Fatal("exact pin refused")
	}
}
