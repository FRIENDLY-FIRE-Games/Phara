package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

var (
	errDocumentPersonMention = errors.New("mentioned person unavailable or belongs to another server")
	errDocumentPersonClient  = errors.New("update the document editor before modifying person mentions")
	documentMentionHandle    = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,31}$`)
	documentMentionScope     = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

type documentPersonMention struct {
	AccountID      int64
	HandleSnapshot string
	ServerScope    string
}

func validPersonMentionAttrs(attrs map[string]any) bool {
	_, ok := personMentionFromAttrs(attrs)
	return ok
}
func personMentionFromAttrs(attrs map[string]any) (documentPersonMention, bool) {
	var result documentPersonMention
	if len(attrs) != 3 || !validAttributeInteger(attrs["accountId"], 1, 9007199254740991) {
		return result, false
	}
	result.AccountID, _ = attrs["accountId"].(json.Number).Int64()
	result.HandleSnapshot, _ = attrs["handleSnapshot"].(string)
	result.ServerScope, _ = attrs["serverScope"].(string)
	return result, documentMentionHandle.MatchString(result.HandleSnapshot) && documentMentionScope.MatchString(result.ServerScope)
}

func priorDocumentPeople(ctx context.Context, tx pgx.Tx, id, version int64) (map[int64]bool, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT account_id FROM phara_document_person_mentions WHERE document_id=$1 AND version=$2`, id, version)
	if err != nil {
		return nil, err
	}
	values, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	result := make(map[int64]bool, len(values))
	for _, id := range values {
		result[id] = true
	}
	return result, nil
}

func validateDocumentPeople(ctx context.Context, tx pgx.Tx, space, id, version int64, mentions []documentPersonMention, draft *documentDraft, publishing bool) error {
	if len(mentions) == 0 {
		return nil
	}
	var scope string
	if err := tx.QueryRow(ctx, `SELECT scope::text FROM phara_document_person_scope`).Scan(&scope); err != nil {
		return err
	}
	type identity struct {
		account int64
		handle  string
	}
	accepted := map[identity]bool{}
	rows, err := tx.Query(ctx, `SELECT DISTINCT account_id,handle_snapshot FROM phara_document_person_mentions WHERE document_id=$1 AND version=$2`, id, version)
	if err != nil {
		return err
	}
	for rows.Next() {
		var ref identity
		if err := rows.Scan(&ref.account, &ref.handle); err != nil {
			rows.Close()
			return err
		}
		accepted[ref] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	savedDraft := map[identity]bool{}
	if draft != nil {
		refs, err := referencesInDocument(draft.Body)
		if err != nil {
			return err
		}
		for _, ref := range refs.PersonMentions {
			if ref.ServerScope == scope {
				savedDraft[identity{ref.AccountID, ref.HandleSnapshot}] = true
			}
		}
	}
	var ids []int64
	seen := map[int64]bool{}
	for _, mention := range mentions {
		if mention.ServerScope != scope {
			return errDocumentPersonMention
		}
		ref := identity{mention.AccountID, mention.HandleSnapshot}
		if accepted[ref] || (!publishing && savedDraft[ref]) {
			continue
		}
		if !seen[ref.account] {
			seen[ref.account] = true
			ids = append(ids, ref.account)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	people, err := loadSpacePeople(ctx, tx, space, ids)
	if err != nil {
		return err
	}
	for _, mention := range mentions {
		ref := identity{mention.AccountID, mention.HandleSnapshot}
		if accepted[ref] || (!publishing && savedDraft[ref]) {
			continue
		}
		person, ok := people[ref.account]
		if !ok || (!savedDraft[ref] && person.Handle != ref.handle) {
			return errDocumentPersonMention
		}
	}
	return nil
}

// A version can be overwritten by a collaborative coalesced checkpoint. Compare the
// previous accepted index before replacing it; notify no one on history restoration.
func indexDocumentPeople(ctx context.Context, tx pgx.Tx, id, version, previous, actor int64, mentions []documentPersonMention, notify bool) error {
	past, err := priorDocumentPeople(ctx, tx, id, previous)
	if err != nil {
		return err
	}
	if version == previous {
		if _, err := tx.Exec(ctx, `DELETE FROM phara_document_person_mentions WHERE document_id=$1 AND version=$2`, id, version); err != nil {
			return err
		}
	}
	if len(mentions) == 0 {
		return nil
	}
	entries := make([][]any, 0, len(mentions))
	var recipients []int64
	positions := map[int64]int{}
	for i, mention := range mentions {
		entries = append(entries, []any{id, version, i, mention.AccountID, mention.HandleSnapshot})
		if notify && mention.AccountID != actor && !past[mention.AccountID] {
			past[mention.AccountID] = true
			recipients = append(recipients, mention.AccountID)
			positions[mention.AccountID] = i
		}
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"phara_document_person_mentions"}, []string{"document_id", "version", "position", "account_id", "handle_snapshot"}, pgx.CopyFromRows(entries)); err != nil {
		return err
	}
	if len(recipients) == 0 {
		return nil
	}
	var space int64
	if err := tx.QueryRow(ctx, `SELECT space_id FROM phara_documents WHERE id=$1`, id).Scan(&space); err != nil {
		return err
	}
	people, err := loadSpacePeople(ctx, tx, space, recipients)
	if err != nil {
		return err
	}
	for _, recipient := range recipients {
		if _, ok := people[recipient]; ok {
			if err := captureWorkspaceAlertInsertReview(ctx,tx,"document",workspaceAlertDocumentKindReview,`INSERT INTO phara_document_person_notifications(document_id,account_id,publication_version,position) VALUES($1,$2,$3,$4) ON CONFLICT(document_id,account_id) DO NOTHING`, id, recipient, version, positions[recipient]); err != nil {
				return err
			}
		}
	}
	return nil
}

func requireDocumentPeopleClient(ctx context.Context, tx pgx.Tx, r *http.Request, id, version, actor int64) error {
	if err := requireDocumentTaskClient(ctx, tx, r, id, version, actor); err != nil {
		return err
	}
	if err := requireRichEditorClient(ctx, tx, r, id, version, actor); err != nil {
		return err
	}
	if r.Header.Get("X-Phara-Document-People") == "1" {
		return nil
	}
	var found bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM phara_document_person_mentions WHERE document_id=$1 AND version=$2) OR EXISTS(SELECT 1 FROM phara_document_drafts WHERE document_id=$1 AND author_id=$3 AND jsonb_path_exists(body,'$.** ? (@.type == "userMention")'))`, id, version, actor).Scan(&found)
	if err != nil {
		return err
	}
	if found {
		return errDocumentPersonClient
	}
	return nil
}

func (s *Service) documentPeople(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, err := positiveID(r.PathValue("document"))
	if err != nil {
		libraryError(w, err)
		return
	}
	var ids []int64
	if value := r.URL.Query().Get("ids"); value != "" {
		for _, part := range strings.Split(value, ",") {
			target, err := positiveID(part)
			if err != nil || len(ids) >= 100 {
				invalidLibraryInput(w, "document-person-query")
				return
			}
			ids = append(ids, target)
		}
	}
	result := struct {
		Scope  string              `json:"scope"`
		People map[int64]PersonRef `json:"people"`
	}{People: map[int64]PersonRef{}}
	ctx := r.Context()
	err = s.withLibraryRole(ctx, accountID, spaceID, false, func(tx pgx.Tx, role string) error {
		d, err := documentState(ctx, tx, id, spaceID, accountID, role)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT scope::text FROM phara_document_person_scope`).Scan(&result.Scope); err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		// A reader may see people from the accessible published history; only an editor
		// may see person IDs in their own draft (including retained recovery copies).
		rows, err := tx.Query(ctx, `SELECT DISTINCT account_id FROM phara_document_person_mentions WHERE document_id=$1 AND account_id=ANY($2)`, id, ids)
		if err != nil {
			return err
		}
		allowed, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		if d.Draft != nil {
			refs, err := referencesInDocument(d.Draft.Body)
			if err != nil {
				return err
			}
			for _, m := range refs.PersonMentions {
				allowed = append(allowed, m.AccountID)
			}
		}
		if role == "editor" && len(d.Retained) > 0 {
			rows, err := tx.Query(ctx, `SELECT body FROM phara_retained_document_drafts WHERE document_id=$1 AND author_id=$2`, id, accountID)
			if err != nil {
				return err
			}
			bodies, err := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
			if err != nil {
				return err
			}
			for _, body := range bodies {
				refs, err := referencesInDocument(body)
				if err != nil {
					return err
				}
				for _, m := range refs.PersonMentions {
					allowed = append(allowed, m.AccountID)
				}
			}
		}
		all := map[int64]bool{}
		for _, id := range allowed {
			all[id] = true
		}
		requested := make([]int64, 0, len(ids))
		for _, id := range ids {
			if all[id] {
				requested = append(requested, id)
			}
		}
		if len(requested) == 0 {
			return nil
		}
		result.People, err = loadSpacePeople(ctx, tx, spaceID, requested)
		return err
	})
	if err != nil {
		libraryError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}
