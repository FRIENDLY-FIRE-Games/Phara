package auth

import (
	"net/http"
	"strings"
	"unicode/utf8"
)

// Identity owner, not messenger, resolves active people. The service credential
// only identifies the caller service; the current signed account capability is
// also verified and introspected. No emails, account permissions, team/task
// records, password hashes or private profile data cross this boundary.
func (f *PlatformFacade) people(w http.ResponseWriter, r *http.Request) {
	if !f.serviceAuth(r) {
		platformDenied(w)
		return
	}
	var input struct {
		Ticket     string  `json:"ticket"`
		Query      string  `json:"query"`
		AccountIDs []int64 `json:"accountIds"`
	}
	if !readJSON(w, r, &input, 8192) {
		return
	}
	cap, err := f.verify.Verify(input.Ticket, f.reader.now())
	if err != nil {
		platformDenied(w)
		return
	}
	active, err := f.reader.current(r.Context(), cap)
	if err != nil {
		platformUnavailable(w)
		return
	}
	if !active {
		platformDenied(w)
		return
	}
	input.Query = strings.TrimSpace(input.Query)
	if !utf8.ValidString(input.Query) || utf8.RuneCountInString(input.Query) > 100 || len(input.AccountIDs) > 50 || (len(input.AccountIDs) > 0 && input.Query != "") {
		respond(w, http.StatusBadRequest, map[string]string{"error": "people-input"})
		return
	}
	seen := map[int64]bool{}
	for _, id := range input.AccountIDs {
		if id <= 0 || seen[id] {
			respond(w, http.StatusBadRequest, map[string]string{"error": "people-input"})
			return
		}
		seen[id] = true
	}
	const base = `SELECT a.id,COALESCE(p.display_name,''),COALESCE(p.handle,'') FROM phara_accounts a LEFT JOIN phara_account_profiles p ON p.account_id=a.id WHERE a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) `
	query := base + `AND a.id<>$1 AND ($2='' OR strpos(lower(COALESCE(p.display_name,'')),lower($2))>0 OR strpos(lower(COALESCE(p.handle,'')),lower(trim(leading '@' from $2)))>0) ORDER BY lower(COALESCE(p.display_name,'')),a.id LIMIT 50`
	args := []any{cap.Subject, input.Query}
	if len(input.AccountIDs) > 0 {
		query = base + `AND a.id=ANY($1::bigint[]) ORDER BY a.id LIMIT 50`
		args = []any{input.AccountIDs}
	}
	rows, err := f.reader.db.Query(r.Context(), query, args...)
	if err != nil {
		platformUnavailable(w)
		return
	}
	defer rows.Close()
	type person struct {
		AccountID   int64  `json:"accountId"`
		DisplayName string `json:"displayName"`
		Handle      string `json:"handle"`
	}
	out := make([]person, 0)
	for rows.Next() {
		var p person
		if rows.Scan(&p.AccountID, &p.DisplayName, &p.Handle) != nil {
			platformUnavailable(w)
			return
		}
		out = append(out, p)
	}
	if rows.Err() != nil {
		platformUnavailable(w)
		return
	}
	respond(w, http.StatusOK, map[string]any{"people": out})
}
