package testfixture

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"strings"
	"testing"
)

func TestFixedWorkspaceConfigRefusesOtherTargets(t *testing.T) {
	cfg, e := pgxpool.ParseConfig("postgres://phara_cluster_admin:fixture-admin@127.0.0.1:55432/phara_tasks_fixture?sslmode=disable")
	if e != nil {
		t.Fatal(e)
	}
	nonce := strings.Repeat("a", 64)
	if !validConfig(cfg, nonce, "task_cards") {
		t.Fatal("exact synthetic identity refused")
	}
	for _, mutate := range []func(*pgxpool.Config){func(c *pgxpool.Config) { c.ConnConfig.Host = "example.invalid" }, func(c *pgxpool.Config) { c.ConnConfig.Port = 5432 }, func(c *pgxpool.Config) { c.ConnConfig.Database = "phara" }, func(c *pgxpool.Config) { c.ConnConfig.User = "phara" }} {
		bad := cfg.Copy()
		mutate(bad)
		if validConfig(bad, nonce, "task_cards") {
			t.Fatal("foreign connection admitted")
		}
	}
	for _, bad := range []string{"", "a", "not-a-marker"} {
		if validConfig(cfg, bad, "task_cards") {
			t.Fatal("unverified marker admitted")
		}
	}
	if validConfig(cfg, nonce, "task';drop") || validConfig(nil, nonce, "task_cards") {
		t.Fatal("invalid fixture context admitted")
	}
}
