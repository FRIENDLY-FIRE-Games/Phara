//go:build phara_presence_managed_fixture

package platform

import (
	"os"
	"strings"
)

// Separate tagged binary only, exact synthetic database and no default
// route. This does not bypass private TLS, current schema, session/ACL,
// signed readiness or regular Voice installed provider checks.
func PresenceManagedFixtureApproved(role string) bool {
	if os.Getenv("PHARA_LOCAL_SYNTHETIC") != "1" || os.Getenv("PHARA_PRESENCE_MANAGED_FIXTURE") != "1" ||
		os.Getenv("PHARA_BASE_URL") != "https://phara-fixture.invalid" || os.Getenv("DATABASE_URL") != "" || os.Getenv("PGSSLMODE") != "disable" || os.Getenv("PGPORT") != "5432" {
		return false
	}
	switch role {
	case "owner":
		if os.Getenv("PGHOST") != "owner-postgres" || os.Getenv("PGDATABASE") != "phara" || os.Getenv("PGUSER") != "phara" {
			return false
		}
	case "messenger":
		if os.Getenv("PGHOST") != "messenger-postgres" || os.Getenv("PGDATABASE") != "messenger" || os.Getenv("PGUSER") != "phara_messenger" {
			return false
		}
	default:
		return false
	}
	raw, e := os.ReadFile("/proc/net/route")
	if e != nil {
		return false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		f := strings.Fields(line)
		if len(f) > 1 && f[1] == "00000000" {
			return false
		}
	}
	if raw, e = os.ReadFile("/proc/net/ipv6_route"); e == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			f := strings.Fields(line)
			if len(f) >= 10 && f[0] == strings.Repeat("0", 32) && f[1] == "00" && f[9] != "lo" {
				return false
			}
		}
	}
	return true
}
