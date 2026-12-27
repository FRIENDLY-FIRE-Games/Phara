package auth

import "testing"

func TestAdminAuditFilters(t *testing.T) {
	f, err := parseAdminAuditFilter("days=7&module=tasks&action=task.create&actorId=42&before=99")
	if err != nil || f.days != 7 || f.module != "tasks" || f.actorID != 42 || f.action != "task.create" || f.before != 99 {
		t.Fatalf("valid %+v %v", f, err)
	}
	f, err = parseAdminAuditFilter("days=30&actorName=Name%20Here&export=1")
	if err != nil || !f.export || f.actorName != "Name Here" {
		t.Fatalf("name export %+v %v", f, err)
	}
	for _, raw := range []string{"days=91", "days=0", "days=7&days=30", "actorId=01", "actorId=0", "actorId=9007199254740992", "actorId=7&actorName=Other", "actorName=%0Aname", "actorName=%FF", "actorName=+", "action=task.create%27", "module=messenger", "module=", "export=0", "export=1&before=10", "before=-1", "limit=100000", "bad=%XX"} {
		if _, err := parseAdminAuditFilter(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}
