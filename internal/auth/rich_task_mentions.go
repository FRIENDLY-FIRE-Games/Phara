package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

var errDocumentTaskMention = errors.New("mentioned task unavailable or belongs to another server")
var errDocumentTaskClient = errors.New("update the document editor before modifying task mentions")

type documentTaskMention struct {
	TaskID      int64
	SpaceID     int64
	KeySnapshot string
	ServerScope string
}

func taskMentionFromAttrs(attrs map[string]any) (documentTaskMention, bool) {
	var result documentTaskMention
	if len(attrs) != 4 || !validAttributeInteger(attrs["taskId"], 1, 9007199254740991) || !validAttributeInteger(attrs["spaceId"], 1, 9007199254740991) {
		return result, false
	}
	result.TaskID, _ = attrs["taskId"].(json.Number).Int64()
	result.SpaceID, _ = attrs["spaceId"].(json.Number).Int64()
	result.KeySnapshot, _ = attrs["keySnapshot"].(string)
	result.ServerScope, _ = attrs["serverScope"].(string)
	return result, len(result.KeySnapshot) <= 36 && taskSearchNumber.MatchString(result.KeySnapshot) && documentMentionScope.MatchString(result.ServerScope)
}

type richTaskTarget struct {
	ID      int64  `json:"id"`
	SpaceID int64  `json:"spaceId"`
	Number  string `json:"number"`
	Title   string `json:"title"`
}

const richTaskTargetSelect = `SELECT t.id,t.space_id,p.code || '-' || t.number,t.title
 FROM phara_tasks t JOIN phara_task_spaces p ON p.space_id=t.space_id
 JOIN phara_space_member_access a ON a.space_id=t.space_id AND a.account_id=$1`

func loadRichTaskTargets(ctx context.Context, tx pgx.Tx, actorID int64, ids []int64) ([]richTaskTarget, error) {
	if len(ids) == 0 {
		return []richTaskTarget{}, nil
	}
	rows, err := tx.Query(ctx, richTaskTargetSelect+` WHERE t.id=ANY($2) ORDER BY t.id`, actorID, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[richTaskTarget])
}

// Search requires a source editor; resolving already stored IDs only requires
// source reader. Both are independently restricted to targets readable by actor.
func (s *Service) richTaskTargets(w http.ResponseWriter, r *http.Request, actorID, spaceID int64) {
	values := r.URL.Query()
	query := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(values.Get("q")), "#"))
	_, search := values["q"]
	_, resolve := values["ids"]
	if search == resolve || len(values) != 1 || search && len(values["q"]) != 1 || resolve && len(values["ids"]) != 1 || !utf8.ValidString(query) || utf8.RuneCountInString(query) > 200 || strings.ContainsRune(query, 0) {
		invalidLibraryInput(w, "rich-task-query")
		return
	}
	ids := []int64{}
	if raw := values.Get("ids"); raw != "" {
		for _, value := range strings.Split(raw, ",") {
			id, err := positiveID(value)
			if err != nil || id > 9007199254740991 || len(ids) >= 100 {
				invalidLibraryInput(w, "rich-task-query")
				return
			}
			ids = append(ids, id)
		}
	}
	result := struct {
		Scope string           `json:"scope"`
		Tasks []richTaskTarget `json:"tasks"`
	}{Tasks: []richTaskTarget{}}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	err := s.withLibraryRole(ctx, actorID, spaceID, false, func(tx pgx.Tx, role string) error {
		if search && role != "editor" {
			return errLibraryReadOnly
		}
		if err := tx.QueryRow(ctx, `SELECT scope::text FROM phara_document_person_scope`).Scan(&result.Scope); err != nil {
			return err
		}
		if !search {
			var err error
			result.Tasks, err = loadRichTaskTargets(ctx, tx, actorID, ids)
			return err
		}
		if err := s.permitMentionSearch(actorID); err != nil {
			return err
		}
		// Exact keys bypass a title scan and use the unique task-space code/index.
		if parts := taskSearchNumber.FindStringSubmatch(strings.ToUpper(query)); parts != nil {
			number, parseErr := strconv.ParseInt(parts[2], 10, 64)
			if parseErr != nil {
				return nil
			}
			rows, err := tx.Query(ctx, richTaskTargetSelect+` WHERE p.code=$2 AND t.number=$3 LIMIT 1`, actorID, parts[1], number)
			if err != nil {
				return err
			}
			result.Tasks, err = pgx.CollectRows(rows, pgx.RowToStructByPos[richTaskTarget])
			return err
		}
		if query == "" {
			return nil
		}
		rows, err := tx.Query(ctx, richTaskTargetSelect+` WHERE strpos(lower(t.title),lower($2))>0 OR strpos(lower(p.code || '-' || t.number),lower($2))>0
            ORDER BY (lower(t.title)=lower($2)) DESC,t.id DESC LIMIT 20`, actorID, query)
		if err != nil {
			return err
		}
		result.Tasks, err = pgx.CollectRows(rows, pgx.RowToStructByPos[richTaskTarget])
		return err
	})
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			respond(w, http.StatusGatewayTimeout, map[string]string{"error": "task-search-timeout"})
			return
		}
		if errors.Is(err, errMentionRate) {
			respond(w, http.StatusTooManyRequests, map[string]string{"error": "mention-rate"})
			return
		}
		libraryError(w, err)
		return
	}
	if result.Tasks == nil {
		result.Tasks = []richTaskTarget{}
	}
	w.Header().Set("Cache-Control", "no-store")
	respond(w, http.StatusOK, result)
}

// Existing committed bindings survive target ACL loss or key changes on their
// original body only. A draft can keep an already checked snapshot while being
// edited, but publication rechecks target access for every newly added binding.
// Copying must pass prior=nil, so links cannot carry authorization into new content.
func validateRichTaskMentions(ctx context.Context, tx pgx.Tx, actorID int64, next, prior, draft []documentTaskMention, publishing bool) error {
	if len(next) == 0 {
		return nil
	}
	var scope string
	if err := tx.QueryRow(ctx, `SELECT scope::text FROM phara_document_person_scope`).Scan(&scope); err != nil {
		return err
	}
	accepted := map[documentTaskMention]bool{}
	saved := map[documentTaskMention]bool{}
	for _, m := range prior {
		accepted[m] = true
	}
	for _, m := range draft {
		saved[m] = true
	}
	ids := []int64{}
	pending := []documentTaskMention{}
	seen := map[int64]bool{}
	for _, m := range next {
		if m.ServerScope != scope {
			return errDocumentTaskMention
		}
		if accepted[m] || (!publishing && saved[m]) {
			continue
		}
		pending = append(pending, m)
		if !seen[m.TaskID] {
			ids = append(ids, m.TaskID)
			seen[m.TaskID] = true
		}
	}
	targets, err := loadRichTaskTargets(ctx, tx, actorID, ids)
	if err != nil {
		return err
	}
	allowed := map[int64]richTaskTarget{}
	for _, target := range targets {
		allowed[target.ID] = target
	}
	for _, m := range pending {
		target, ok := allowed[m.TaskID]
		if !ok || target.SpaceID != m.SpaceID || (!saved[m] && target.Number != m.KeySnapshot) {
			return errDocumentTaskMention
		}
	}
	return nil
}

func validateDocumentTasks(ctx context.Context, tx pgx.Tx, actorID, id, version int64, next []documentTaskMention, draft *documentDraft, publishing bool) error {
	if len(next) == 0 {
		return nil
	}
	var prior, saved documentReferences
	var err error
	if version > 0 {
		var previous json.RawMessage
		if err = tx.QueryRow(ctx, `SELECT body FROM phara_document_versions WHERE document_id=$1 AND version=$2`, id, version).Scan(&previous); err != nil {
			return err
		}
		prior, err = referencesInDocument(previous)
		if err != nil {
			return err
		}
	}
	if draft != nil {
		saved, err = referencesInDocument(draft.Body)
		if err != nil {
			return err
		}
	}
	return validateRichTaskMentions(ctx, tx, actorID, next, prior.TaskMentions, saved.TaskMentions, publishing)
}

func requireDocumentTaskClient(ctx context.Context, tx pgx.Tx, r *http.Request, id, version, actor int64) error {
	if r.Header.Get("X-Phara-Document-Tasks") == "1" {
		return nil
	}
	var found bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM phara_document_versions WHERE document_id=$1 AND version=$2 AND jsonb_path_exists(body,'$.** ? (@.type == "taskMention")')) OR EXISTS(SELECT 1 FROM phara_document_drafts WHERE document_id=$1 AND author_id=$3 AND jsonb_path_exists(body,'$.** ? (@.type == "taskMention")'))`, id, version, actor).Scan(&found)
	if err != nil {
		return err
	}
	if found {
		return errDocumentTaskClient
	}
	return nil
}
