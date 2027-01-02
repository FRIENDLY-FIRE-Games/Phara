package schema75

import (
	"crypto/sha256"
	"fmt"
	"os"
	"regexp"
	"testing"
)

func TestMigrationPin(t *testing.T) {
	raw, err := queries.ReadFile("sql/075_calendar.sql")
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(raw)); got != MigrationPin {
		t.Fatalf("migration bytes %s", got)
	}
}

// Inherited admission queries may differ from schema74 only in the ledger version.
func TestInheritedQueries(t *testing.T) {
	ledger := regexp.MustCompile(`\b75\b`)
	for next, prior := range map[string]string{
		"auth-settings75.query":            "auth-settings74.query",
		"board-target75-acl.query":         "board-target74-acl.query",
		"historical-target75-acl.query":    "historical-target74-acl.query",
		"owner-catalog75.query":            "owner-catalog74.query",
		"prior-board-target-catalog.query": "prior-board-target-catalog.query",
		"prior-voice-m069-catalog.query":   "prior-voice-m069-catalog.query",
		"voice-target75-acl.query":         "voice-target74-acl.query",
	} {
		got, err := queries.ReadFile("sql/" + next)
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile("../schema74/sql/" + prior)
		if err != nil {
			t.Fatal(err)
		}
		if ledger.ReplaceAllString(string(got), "74") != string(want) {
			t.Errorf("%s differs beyond the ledger version", next)
		}
	}
}
