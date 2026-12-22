package auth

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

var taskSearchNumber = regexp.MustCompile("^([A-Z][A-Z0-9]{0,15})-([1-9][0-9]*)$")

type taskSearchTerms struct {
	code    *string
	number  int64
	pattern *string
}

func parseTaskSearch(query string, exact bool) (taskSearchTerms, bool) {
	query = strings.TrimSpace(query)
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) > 200 || strings.ContainsRune(query, 0) {
		return taskSearchTerms{}, false
	}
	if query == "" {
		return taskSearchTerms{}, true
	}
	if parts := taskSearchNumber.FindStringSubmatch(strings.ToUpper(query)); parts != nil {
		number, err := strconv.ParseInt(parts[2], 10, 64)
		if err != nil {
			number = 0
		}
		return taskSearchTerms{code: &parts[1], number: number}, true
	}
	pattern := searchPattern(query, exact)
	return taskSearchTerms{pattern: &pattern}, true
}

func taskSearchCondition(code, number, pattern string) string {
	return `(CASE WHEN ` + code + `::text IS NOT NULL THEN p.code=` + code + ` AND t.number=` + number + `::bigint
		WHEN ` + pattern + `::text IS NOT NULL THEN t.title COLLATE pg_catalog.pg_c_utf8 ~ ` + pattern + ` OR t.description ~ ` + pattern + `
			OR t.id IN (SELECT task_id FROM phara_searchable_task_text_fields WHERE value ~ ` + pattern + `)
		ELSE true END)`
}

type taskSearchHit struct {
	SpaceID   int64  `json:"spaceId"`
	TaskID    int64  `json:"taskId"`
	Space     string `json:"space"`
	Number    string `json:"number"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Archived  bool   `json:"archived"`
	InTitle   bool   `json:"inTitle"`
	Before    string `json:"before"`
	Match     string `json:"match"`
	After     string `json:"after"`
	FieldName string `json:"fieldName,omitempty"`
}

type taskSearchPage struct {
	Results    []taskSearchHit `json:"results"`
	NextOffset int             `json:"nextOffset,omitempty"`
}

type taskSearchFilters struct {
	term     taskSearchTerms
	offset   int
	archived bool
	editable bool
	complete *bool
}

func readTaskSearchFilters(w http.ResponseWriter, r *http.Request) (taskSearchFilters, bool) {
	query := r.URL.Query()
	exact := query.Get("exact")
	archive := query.Get("archive")
	term, valid := parseTaskSearch(query.Get("q"), exact == "1")
	var offset uint64
	var err error
	if value := query.Get("offset"); value != "" {
		offset, err = strconv.ParseUint(value, 10, 31)
	}
	includeArchived := query.Get("includeArchived")
	completion := query.Get("completion")
	if !valid || (term.code == nil && term.pattern == nil) || err != nil ||
		(exact != "" && exact != "1") || (archive != "" && archive != "all") ||
		(includeArchived != "" && includeArchived != "1") ||
		(completion != "" && completion != "open" && completion != "completed") {
		invalidLibraryInput(w, "task-search")
		return taskSearchFilters{}, false
	}
	filters := taskSearchFilters{term: term, offset: int(offset), archived: archive == "all" || includeArchived == "1"}
	filters.editable = query.Get("editable") == "1"
	if completion != "" {
		complete := completion == "completed"
		filters.complete = &complete
	}
	return filters, true
}

func (s *Service) findTasks(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	filters, ok := readTaskSearchFilters(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	page, err := searchTasks(ctx, s.db, account.ID, nil, filters)
	if ctx.Err() == context.DeadlineExceeded {
		respond(w, http.StatusGatewayTimeout, map[string]string{"error": "task-search-timeout"})
	} else if err != nil {
		internalError(w, err)
	} else {
		respond(w, http.StatusOK, page)
	}
}

func searchTasks(ctx context.Context, db interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, accountID int64, spaceID *int64, filters taskSearchFilters) (taskSearchPage, error) {
	term := filters.term
	rows, err := db.Query(ctx, `WITH hits AS MATERIALIZED (
		SELECT t.space_id,t.id,s.name,p.code || '-' || t.number AS number,t.title,st.name AS status,t.archived,
			COALESCE(t.title COLLATE pg_catalog.pg_c_utf8 ~ $4,false) AS in_title,t.description
		FROM phara_tasks t
		JOIN phara_task_spaces p ON p.space_id=t.space_id
		JOIN phara_spaces s ON s.id=t.space_id
		JOIN phara_task_statuses st ON st.space_id=t.space_id AND st.id=t.status_id
		JOIN phara_space_member_access a ON a.space_id=t.space_id AND a.account_id=$1
		WHERE ($5 OR NOT t.archived) AND ($8::bigint IS NULL OR $8=t.space_id) AND (NOT $10 OR a.role='editor')
		AND ($9::boolean IS NULL OR $9=st.is_completed) AND `+taskSearchCondition("$2", "$3", "$4")+`
		ORDER BY in_title DESC,t.id DESC LIMIT $6 OFFSET $7
	), positions AS (
		SELECT hits.*, selected.source, COALESCE(custom.name,'') AS field_name,
			regexp_instr(selected.source,$4,1,1,0,'',1) AS first,
			regexp_instr(selected.source,$4,1,1,1,'',1) AS last
		FROM hits
		LEFT JOIN LATERAL (
			SELECT f.name,f.value FROM phara_searchable_task_text_fields f
			WHERE f.task_id=hits.id AND NOT hits.in_title AND NOT (hits.description ~ $4) AND f.value ~ $4
			ORDER BY f.position,f.field_id LIMIT 1
		) custom ON true
		CROSS JOIN LATERAL (
			SELECT CASE WHEN in_title THEN title ELSE COALESCE(custom.value,description) END COLLATE pg_catalog.pg_c_utf8 AS source
		) selected
	)
	SELECT space_id,id,name,number,title,status,archived,in_title,
		CASE WHEN first IS NULL THEN '' WHEN in_title THEN left(source,first-1)
			ELSE CASE WHEN first>73 THEN '…' ELSE '' END ||
				substring(source FROM greatest(1,first-72) FOR least(72,first-1)) END,
		COALESCE(substring(source FROM first FOR least(200,last-first)) ||
			CASE WHEN last-first>200 THEN '…' ELSE '' END,''),
		CASE WHEN last IS NULL THEN '' WHEN in_title THEN substring(source FROM last)
			ELSE substring(source FROM last FOR 72) ||
				CASE WHEN char_length(source)>=last+72 THEN '…' ELSE '' END END, field_name
	FROM positions ORDER BY in_title DESC,id DESC`,
		accountID, term.code, term.number, term.pattern, filters.archived, searchPageSize+1, filters.offset, spaceID, filters.complete, filters.editable)
	if err != nil {
		return taskSearchPage{}, err
	}
	results, err := pgx.CollectRows(rows, pgx.RowToStructByPos[taskSearchHit])
	page := taskSearchPage{Results: results}
	if len(results) > searchPageSize {
		page.Results = results[:searchPageSize]
		page.NextOffset = filters.offset + searchPageSize
	}
	return page, err
}
