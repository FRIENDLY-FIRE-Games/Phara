package auth

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type spaceLink struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	Version int64  `json:"version"`
}

type spaceLinkInput struct {
	Name    string
	URL     string
	Version int64
}

type spaceLinksCatalog struct {
	Links   []spaceLink `json:"links"`
	CanEdit bool        `json:"canEdit"`
}

var errSpaceLinkConflict = errors.New("space link changed")

func validSpaceLinkURL(raw string) bool {
	if len(raw) == 0 || len(raw) > 2048 || !utf8.ValidString(raw) ||
		strings.Contains(raw, "\\") || strings.ContainsFunc(raw, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Opaque != "" || parsed.Hostname() == "" || parsed.User != nil ||
		(parsed.Scheme != "https" && parsed.Scheme != "http") || strings.HasSuffix(parsed.Host, ":") {
		return false
	}
	if port := parsed.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
	}
	return true
}

func (s *Service) registerSpaceLinks(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/spaces/{space}/links", s.libraryRoute(s.spaceLinks))
	for _, route := range []string{
		"POST /api/spaces/{space}/links", "PUT /api/spaces/{space}/links/{link}", "DELETE /api/spaces/{space}/links/{link}",
	} {
		mux.HandleFunc(route, s.sameOrigin(s.libraryRoute(s.spaceLinks)))
	}
}

func (s *Service) spaceLinks(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	var id int64
	var err error
	if value := r.PathValue("link"); value != "" {
		id, err = positiveID(value)
		if err != nil {
			libraryError(w, err)
			return
		}
	}
	write := r.Method != http.MethodGet && r.Method != http.MethodHead
	var input spaceLinkInput
	if write {
		if !readRequest(w, r, &input) {
			return
		}
		input.Name = strings.TrimSpace(input.Name)
		input.URL = strings.TrimSpace(input.URL)
		if (id > 0 && input.Version < 1) || (r.Method != http.MethodDelete &&
			(utf8.RuneCountInString(input.Name) < 1 || utf8.RuneCountInString(input.Name) > 150 ||
				strings.ContainsFunc(input.Name, unicode.IsControl) || !validSpaceLinkURL(input.URL))) {
			invalidLibraryInput(w, "space-link-invalid")
			return
		}
	}
	ctx := r.Context()
	result := spaceLinksCatalog{Links: []spaceLink{}}
	err = s.withLibraryRole(ctx, accountID, spaceID, write, func(tx pgx.Tx, role string) error {
		result.CanEdit = role == "editor"
		if write {
			if id == 0 {
				if _, err := tx.Exec(ctx, `INSERT INTO phara_space_links(space_id,name,url) VALUES ($1,$2,$3)`, spaceID, input.Name, input.URL); err != nil {
					return err
				}
			} else {
				// Check identity and version under the same row lock; never expose or change
				// a link in another space, even to someone with access to both spaces.
				var version int64
				if err := tx.QueryRow(ctx, `SELECT version FROM phara_space_links WHERE space_id=$1 AND id=$2 FOR UPDATE`, spaceID, id).Scan(&version); err != nil {
					return err
				}
				if version != input.Version {
					return errSpaceLinkConflict
				}
				if r.Method == http.MethodDelete {
					if _, err := tx.Exec(ctx, `DELETE FROM phara_space_links WHERE space_id=$1 AND id=$2`, spaceID, id); err != nil {
						return err
					}
				} else {
					if _, err := tx.Exec(ctx, `UPDATE phara_space_links SET name=$3,url=$4,version=version+1 WHERE space_id=$1 AND id=$2`, spaceID, id, input.Name, input.URL); err != nil {
						return err
					}
				}
			}
		}
		rows, err := tx.Query(ctx, `SELECT id,name,url,version FROM phara_space_links WHERE space_id=$1 ORDER BY id`, spaceID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var link spaceLink
			if err := rows.Scan(&link.ID, &link.Name, &link.URL, &link.Version); err != nil {
				return err
			}
			result.Links = append(result.Links, link)
		}
		return rows.Err()
	})
	switch {
	case errors.Is(err, errSpaceLinkConflict):
		respond(w, http.StatusConflict, map[string]string{"error": "space-link-conflict"})
	case err != nil:
		libraryError(w, err)
	default:
		status := http.StatusOK
		if r.Method == http.MethodPost {
			status = http.StatusCreated
		}
		respond(w, status, result)
	}
}
