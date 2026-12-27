package auth

import "testing"

func TestAdminUsersFilters(t *testing.T) {
	f, err := parseAdminUsersFilter("status=active&role=admin&id=1&before=8")
	if err != nil || f.status != "active" || f.role != "admin" || f.id != 1 || f.before != 8 {
		t.Fatalf("valid %#v %v", f, err)
	}
	f, err = parseAdminUsersFilter("q=Name%20Here&status=invited")
	if err != nil || f.query != "Name Here" || f.status != "invited" {
		t.Fatalf("name %#v %v", f, err)
	}
	for _, query := range []string{"q=", "q=%0Aname", "q=%FF", "id=01", "id=0", "id=1&q=Name", "before=-1", "status=deactivated", "role=owner", "role=service", "role=admin&role=member", "limit=100000"} {
		if _, err := parseAdminUsersFilter(query); err == nil {
			t.Errorf("accepted %q", query)
		}
	}
}
