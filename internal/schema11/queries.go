// Package schema11 holds exact, separately versioned Messenger11 catalogue queries.
package schema11

import (
	"embed"
	"strings"
)

//go:embed sql/*.query
var queries embed.FS

func Query(name string) (string, error) {
	raw, e := queries.ReadFile("sql/" + name)
	if e != nil {
		return "", e
	}
	var lines []string
	for _, line := range strings.Split(string(raw), "\n") {
		switch strings.TrimSpace(line) {
		case "BEGIN READ ONLY;", "COMMIT;", "SET LOCAL search_path=pg_catalog;":
			continue
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), nil
}
