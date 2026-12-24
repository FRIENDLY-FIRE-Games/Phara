package auth

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const searchPageSize = 20

type searchHit struct {
	SpaceID    int64  `json:"spaceId"`
	DocumentID int64  `json:"documentId"`
	Title      string `json:"title"`
	Space      string `json:"space"`
	InTitle    bool   `json:"inTitle"`
	Before     string `json:"before"`
	Match      string `json:"match"`
	After      string `json:"after"`
}

type documentSearchPage struct {
	Results    []searchHit `json:"results"`
	NextOffset int         `json:"nextOffset,omitempty"`
}

func (s *Service) findDocuments(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	pattern, offset, ok := readSearchParameters(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	page, err := searchDocuments(ctx, s.db, account.ID, pattern, offset)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			respond(w, http.StatusGatewayTimeout, map[string]string{"error": "document-search-timeout"})
		} else {
			internalError(w, err)
		}
		return
	}
	respond(w, http.StatusOK, page)
}

func readSearchParameters(w http.ResponseWriter, r *http.Request) (string, int, bool) {
	params := r.URL.Query()
	query := strings.TrimSpace(params.Get("q"))
	exact := params.Get("exact")
	offset := uint64(0)
	var err error
	if value := params.Get("offset"); value != "" {
		offset, err = strconv.ParseUint(value, 10, 31)
	}
	if query == "" || !utf8.ValidString(query) || utf8.RuneCountInString(query) > 200 || strings.ContainsRune(query, 0) ||
		(exact != "" && exact != "1") || err != nil {
		invalidLibraryInput(w, "document-search")
		return "", 0, false
	}
	return searchPattern(query, exact == "1"), int(offset), true
}

func searchPattern(query string, exact bool) string {
	punctuation := strings.IndexFunc(query, func(ch rune) bool {
		return ch != '-' && !unicode.IsLetter(ch) && !unicode.IsNumber(ch) && !unicode.IsMark(ch) && !unicode.IsSpace(ch)
	})
	words := strings.Fields(query)
	for i, word := range words {
		if strings.HasPrefix(word, "-") || strings.HasSuffix(word, "-") || strings.Contains(word, "--") {
			exact = true
		}
		words[i] = regexp.QuoteMeta(word)
	}
	if exact || punctuation >= 0 {
		const boundary = `[^[:alnum:]_./@+-]`
		return `(?:^|` + boundary + `)(` + regexp.QuoteMeta(query) + `)(?:$|` + boundary + `)`
	}
	return `(?i)\m(` + strings.Join(words, `[[:space:]]+`) + `)\M`
}

func searchDocuments(ctx context.Context, db interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, accountID int64, pattern string, offset int) (documentSearchPage, error) {
	// Split title hits and body-only hits into ordered, bounded searches. A broad
	// match can use the document_id B-tree in reverse and stop at the page bound;
	// a selective match can use its own trigram index without materializing every
	// hit before access checks and sorting. Keep title priority and offset semantics.
	// Selectivity changes drastically between broad phrases and rare identifiers.
	// An unnamed extended-protocol query plans each pattern independently: a
	// generic cached plan otherwise scans the document-id index for rare hits.
	rows, err := db.Query(ctx, `
		WITH title_hits AS MATERIALIZED (
			SELECT d.space_id,d.id,space.name,true AS title_match
			FROM phara_document_search search
			JOIN phara_documents d ON d.id=search.document_id AND d.version>0
			JOIN phara_space_member_access access ON access.space_id=d.space_id AND access.account_id=$1
			JOIN phara_spaces space ON space.id=d.space_id
			WHERE search.title ~ $2
			ORDER BY search.document_id DESC LIMIT ($3::bigint+$4::bigint)
		), body_hits AS MATERIALIZED (
			SELECT d.space_id,d.id,space.name,false AS title_match
			FROM phara_document_search search
			JOIN phara_documents d ON d.id=search.document_id AND d.version>0
			JOIN phara_space_member_access access ON access.space_id=d.space_id AND access.account_id=$1
			JOIN phara_spaces space ON space.id=d.space_id
			WHERE search.body ~ $2 AND NOT (search.title ~ $2)
			ORDER BY search.document_id DESC
			LIMIT GREATEST($3::bigint+$4::bigint-(SELECT count(*) FROM title_hits),0)
		), allowed AS MATERIALIZED (
			SELECT * FROM title_hits UNION ALL SELECT * FROM body_hits
			ORDER BY title_match DESC,id DESC
			LIMIT $3 OFFSET $4
		), sources AS (
			SELECT allowed.*,search.title,search.body,
				allowed.title_match AND NOT (search.body ~ $2) AS in_title
			FROM allowed JOIN phara_document_search search ON search.document_id=allowed.id
		), positions AS MATERIALIZED (
			SELECT space_id,id,title,name,title_match,in_title,chosen.source,
				regexp_instr(chosen.source,$2,1,1,0,'',1) AS first,
				regexp_instr(chosen.source,$2,1,1,1,'',1) AS last
			FROM sources
			CROSS JOIN LATERAL (SELECT CASE WHEN in_title THEN title ELSE body END AS source) chosen
		)
		SELECT space_id,id,title,name,in_title,
			CASE WHEN in_title THEN left(source,first-1)
				ELSE CASE WHEN first>73 THEN '…' ELSE '' END ||
					substring(source FROM greatest(1,first-72) FOR least(72,first-1)) END,
			substring(source FROM first FOR least(200,last-first)) ||
				CASE WHEN last-first>200 THEN '…' ELSE '' END,
			CASE WHEN in_title THEN substring(source FROM last)
				ELSE substring(source FROM last FOR 72) ||
					CASE WHEN char_length(source)>=last+72 THEN '…' ELSE '' END END
		FROM positions ORDER BY title_match DESC,id DESC`, pgx.QueryExecModeExec, accountID, pattern, searchPageSize+1, offset)
	if err != nil {
		return documentSearchPage{}, err
	}
	hits, err := pgx.CollectRows(rows, pgx.RowToStructByPos[searchHit])
	if err != nil {
		return documentSearchPage{}, err
	}
	page := documentSearchPage{Results: hits}
	if len(hits) > searchPageSize {
		page.Results = hits[:searchPageSize]
		page.NextOffset = offset + searchPageSize
	}
	return page, nil
}
