package testfixture

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"strings"
	"testing"
)

func TestFixedMessengerConfigRefusesOtherTargets(t *testing.T) {
	cfg, e := pgxpool.ParseConfig("postgres://phara_messenger_bootstrap:fixture-admin@127.0.0.1:55433/phara_messenger_fixture?sslmode=disable")
	if e != nil {
		t.Fatal(e)
	}
	nonce := strings.Repeat("a", 64)
	if !validMessengerConfig(cfg, nonce, "m008") {
		t.Fatal("exact synthetic identity refused")
	}
	for _, mutate := range []func(*pgxpool.Config){func(c *pgxpool.Config) { c.ConnConfig.Host = "example.invalid" }, func(c *pgxpool.Config) { c.ConnConfig.Port = 5432 }, func(c *pgxpool.Config) { c.ConnConfig.Database = "messenger" }, func(c *pgxpool.Config) { c.ConnConfig.User = "phara_messenger" }} {
		bad := cfg.Copy()
		mutate(bad)
		if validMessengerConfig(bad, nonce, "m008") {
			t.Fatal("foreign connection admitted")
		}
	}
	for _, bad := range []string{"", "a", "not-a-marker"} {
		if validMessengerConfig(cfg, bad, "m008") {
			t.Fatal("unverified marker admitted")
		}
	}
	if validMessengerConfig(cfg, nonce, "m008';drop") || validMessengerConfig(nil, nonce, "m008") {
		t.Fatal("invalid fixture context admitted")
	}
}
