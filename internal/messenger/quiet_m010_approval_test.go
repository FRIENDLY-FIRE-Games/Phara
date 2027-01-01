package messenger

import (
	"crypto/sha256"
	"encoding/hex"
	"phara/internal/schema72"
	"phara/internal/schema73"
	"phara/internal/schema13"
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

func TestM012ExactPairedApproval(t *testing.T) {
	for _, bad := range []string{"", "1", "true", schema73.OwnerPin, schema72.MessengerPin} {
		t.Setenv("PHARA_MESSENGER_M012_APPROVAL", bad)
		if requireM012Approval() == nil {
			t.Fatal("unapproved M012")
		}
	}
	t.Setenv("PHARA_MESSENGER_M012_APPROVAL", schema73.MessengerPin)
	if requireM012Approval() != nil {
		t.Fatal("exact M012 pin refused")
	}
}

func TestM013ExactSeparateApproval(t *testing.T) {
	for _, bad := range []string{"", "1", "true", schema73.MessengerPin, schema73.OwnerPin, schema72.MessengerPin} {
		t.Setenv("PHARA_MESSENGER_M013_APPROVAL", bad)
		if requireM013Approval() == nil {
			t.Fatal("unapproved M013")
		}
	}
	t.Setenv("PHARA_MESSENGER_M013_APPROVAL", schema13.CatalogPin)
	if requireM013Approval() != nil {
		t.Fatal("exact M013 pin refused")
	}
}
