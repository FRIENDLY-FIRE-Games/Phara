package messenger

import (
	"testing"
	"time"
)

func TestVoiceRingWriteDeadline(t *testing.T) {
	local := time.Unix(100, 0)
	db := time.Unix(200, 0) // independently sampled DB clock
	for _, c := range []struct {
		name                           string
		remaining, contextBudget, want time.Duration
		valid                          bool
	}{
		{"near expiry", 20 * time.Millisecond, 750 * time.Millisecond, 20 * time.Millisecond, true},
		{"normal bounded write", 5 * time.Second, 750 * time.Millisecond, 500 * time.Millisecond, true},
		{"context earlier", time.Second, 10 * time.Millisecond, 10 * time.Millisecond, true},
		{"exact expiry", 0, time.Second, 0, false},
		{"expired", -time.Millisecond, time.Second, 0, false},
		{"context expired", time.Second, -time.Millisecond, 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, ok := voiceRingWriteDeadline(local, db, db.Add(c.remaining), local.Add(c.contextBudget))
			if ok != c.valid {
				t.Fatalf("valid=%v", ok)
			}
			if ok && got.Sub(local) != c.want {
				t.Fatalf("deadline duration %v want %v", got.Sub(local), c.want)
			}
		})
	}
}
