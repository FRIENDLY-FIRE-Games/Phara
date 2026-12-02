package auth

import "testing"

func TestSearchPatternSeparatesPhrasesFromLiteralQueries(t *testing.T) {
	for _, test := range []struct {
		input string
		exact bool
		want  string
	}{
		{"Резервная   копия", false, `(?i)\m(Резервная[[:space:]]+копия)\M`},
		{"чек-лист", false, `(?i)\m(чек-лист)\M`},
		{"--dry-run", false, `(?:^|[^[:alnum:]_./@+-])(--dry-run)(?:$|[^[:alnum:]_./@+-])`},
		{"PORT", true, `(?:^|[^[:alnum:]_./@+-])(PORT)(?:$|[^[:alnum:]_./@+-])`},
		{"DB_PORT", false, `(?:^|[^[:alnum:]_./@+-])(DB_PORT)(?:$|[^[:alnum:]_./@+-])`},
		{"field.[?]*", false, `(?:^|[^[:alnum:]_./@+-])(field\.\[\?\]\*)(?:$|[^[:alnum:]_./@+-])`},
	} {
		if got := searchPattern(test.input, test.exact); got != test.want {
			t.Errorf("pattern for %q = %q, want %q", test.input, got, test.want)
		}
	}
}
