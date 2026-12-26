package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

var (
	documentLinkPattern = regexp.MustCompile(`^/\?space=([1-9][0-9]*)&document=([1-9][0-9]*)$`)
	imagePathPattern    = regexp.MustCompile(`^/api/spaces/([1-9][0-9]*)/documents/([1-9][0-9]*)/images/([A-Za-z0-9_-]{43})$`)
	imageIDPattern      = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	errDocumentLink     = errors.New("linked document is unavailable")
	errDocumentImage    = errors.New("document image is unavailable")
	errDocumentRefs     = errors.New("too many document references")
)

type documentPointer struct {
	SpaceID    int64 `json:"spaceId"`
	DocumentID int64 `json:"documentId"`
}

type imagePointer struct {
	documentPointer
	ID string
}

func parseDocumentLink(href string) (documentPointer, bool) {
	parts := documentLinkPattern.FindStringSubmatch(href)
	if parts == nil {
		return documentPointer{}, false
	}
	return parseDocumentPointer(parts[1], parts[2])
}

func parseImagePath(src string) (imagePointer, bool) {
	parts := imagePathPattern.FindStringSubmatch(src)
	if parts == nil {
		return imagePointer{}, false
	}
	pointer, valid := parseDocumentPointer(parts[1], parts[2])
	return imagePointer{documentPointer: pointer, ID: parts[3]}, valid
}

func parseDocumentPointer(space, document string) (documentPointer, bool) {
	spaceID, spaceErr := positiveID(space)
	docID, docErr := positiveID(document)
	return documentPointer{spaceID, docID}, spaceErr == nil && docErr == nil
}

type documentMention struct {
	Target documentPointer
	Quote  string
}

type documentReferences struct {
	Mentions       []documentMention
	Images         []imagePointer
	PersonMentions []documentPersonMention
	TaskMentions   []documentTaskMention
}

func referencesInDocument(body json.RawMessage) (documentReferences, error) {
	var document documentNode
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.UseNumber()
	if err := decoder.Decode(&document); err != nil {
		return documentReferences{}, err
	}
	var refs documentReferences
	refs.collect(document)
	if len(refs.Mentions)+len(refs.Images)+len(refs.PersonMentions)+len(refs.TaskMentions) > 1000 {
		return documentReferences{}, errDocumentRefs
	}
	return refs, nil
}

func (refs *documentReferences) collect(node documentNode) {
	switch node.Type {
	case "image":
		src, _ := node.Attrs["src"].(string)
		if pointer, valid := parseImagePath(src); valid {
			refs.Images = append(refs.Images, pointer)
		}
	case "paragraph", "heading":
		refs.collectInline(node.Content)
	default:
		for _, child := range node.Content {
			refs.collect(child)
		}
	}
}

func (refs *documentReferences) collectInline(children []documentNode) {
	type run struct {
		target     documentPointer
		start, end int
	}
	var text []rune
	var runs []run
	var previous documentPointer
	for _, child := range children {
		var target documentPointer
		for _, mark := range child.Marks {
			if mark.Type == "link" {
				href, _ := mark.Attrs["href"].(string)
				target, _ = parseDocumentLink(href)
				break
			}
		}
		start := len(text)
		if child.Type == "hardBreak" {
			text = append(text, '\n')
		} else if child.Type == "taskMention" {
			if mention, valid := taskMentionFromAttrs(child.Attrs); valid {
				refs.TaskMentions = append(refs.TaskMentions, mention)
				text = append(text, []rune("#"+mention.KeySnapshot)...)
			}
		} else if child.Type == "userMention" {
			if mention, valid := personMentionFromAttrs(child.Attrs); valid {
				refs.PersonMentions = append(refs.PersonMentions, mention)
				text = append(text, []rune("@"+mention.HandleSnapshot)...)
			}
		} else {
			text = append(text, []rune(child.Text)...)
		}
		if target.DocumentID != 0 {
			if target != previous {
				runs = append(runs, run{target: target, start: start})
			}
			runs[len(runs)-1].end = len(text)
		}
		previous = target
	}
	for _, link := range runs {
		refs.Mentions = append(refs.Mentions, documentMention{
			Target: link.target, Quote: mentionQuote(text, link.start, link.end),
		})
	}
}

func mentionQuote(text []rune, start, end int) string {
	const around = 100
	left, right := start, end
	for left > 0 && start-left < around && !strings.ContainsRune(".!?\n", text[left-1]) {
		left--
	}
	for right < len(text) && right-end < around {
		right++
		if strings.ContainsRune(".!?\n", text[right-1]) {
			break
		}
	}
	if right-left > 300 {
		right = left + 300
	}
	return strings.TrimSpace(string(text[left:right]))
}

type linkTarget struct {
	SpaceID    int64  `json:"spaceId"`
	DocumentID int64  `json:"documentId"`
	Title      string `json:"title"`
	Space      string `json:"space"`
}

func (s *Service) findLinkTargets(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) > 100 || strings.ContainsRune(query, 0) {
		invalidLibraryInput(w, "document-link-query")
		return
	}
	var spaceID *int64
	if value := r.URL.Query().Get("space"); value != "" {
		id, err := positiveID(value)
		if err != nil {
			invalidLibraryInput(w, "document-link-space")
			return
		}
		spaceID = &id
	}
	editable := r.URL.Query().Get("editable") == "1"
	var documentID *int64
	if editable {
		if id, err := positiveID(strings.TrimSpace(strings.TrimPrefix(query, "№"))); err == nil {
			documentID = &id
		}
	}
	rows, err := s.db.Query(r.Context(), `SELECT d.space_id, d.id, v.title, p.name
		FROM phara_space_member_access access
		JOIN phara_documents d ON d.space_id=access.space_id
		JOIN phara_document_versions v ON v.document_id=d.id AND v.version=d.version
		JOIN phara_spaces p ON p.id=d.space_id
		WHERE access.account_id=$1 AND ($3::bigint IS NULL OR d.space_id=$3)
			AND (NOT $4 OR access.role='editor') AND (d.id=$5 OR strpos(lower(v.title),lower($2))>0)
		ORDER BY COALESCE(d.id=$5, false) DESC, v.title, p.name, d.id LIMIT 25`, account.ID, query, spaceID, editable, documentID)
	if err != nil {
		internalError(w, err)
		return
	}
	targets, err := pgx.CollectRows(rows, pgx.RowToStructByPos[linkTarget])
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, targets)
}

type incomingMention struct {
	SpaceID      int64  `json:"spaceId"`
	DocumentID   int64  `json:"documentId"`
	Version      int64  `json:"version"`
	Position     int    `json:"position"`
	SyncRevision int64  `json:"syncRevision,omitempty"`
	Title        string `json:"title"`
	Quote        string `json:"quote"`
}

func (s *Service) listMentions(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, err := positiveID(r.PathValue("document"))
	if err != nil {
		libraryError(w, err)
		return
	}
	// Check access to the target and each source in one database snapshot. This
	// also avoids opening a transaction and issuing separate access/existence queries.
	var mentions []incomingMention
	err = s.db.QueryRow(r.Context(), `SELECT COALESCE((
		SELECT jsonb_agg(jsonb_build_object('spaceId',d.space_id,'documentId',d.id,
			'version',d.version,'position',m.position,'syncRevision',COALESCE(sync.revision,0),
			'title',v.title,'quote',m.quote) ORDER BY v.title,d.id,m.position)
		FROM phara_document_mentions m
		JOIN phara_documents d ON d.id=m.source_id AND d.version=m.source_version
		LEFT JOIN phara_collaborative_documents sync ON sync.document_id=d.id
		JOIN phara_document_versions v ON v.document_id=d.id AND v.version=d.version
		JOIN phara_space_member_access access ON access.space_id=d.space_id AND access.account_id=$3
		WHERE m.target_id=target.id
	), '[]'::jsonb)
	FROM phara_documents target
	WHERE target.id=$1 AND target.space_id=$2 AND target.version>0
	AND EXISTS (SELECT 1 FROM phara_space_member_access access WHERE access.space_id=target.space_id AND access.account_id=$3)`,
		id, spaceID, accountID).Scan(&mentions)
	if err != nil {
		libraryError(w, err)
		return
	}
	respond(w, http.StatusOK, mentions)
}

func validateLinkTargets(ctx context.Context, tx pgx.Tx, accountID, sourceID, version int64, mentions []documentMention) error {
	if len(mentions) == 0 {
		return nil
	}
	targets := make([]int64, 0, len(mentions))
	for _, mention := range mentions {
		targets = append(targets, mention.Target.DocumentID)
	}
	rows, err := tx.Query(ctx, `SELECT d.space_id, d.id FROM phara_documents d
		WHERE d.id=ANY($1) AND d.version>0 AND (
			EXISTS (SELECT 1 FROM phara_space_member_access WHERE account_id=$2 AND space_id=d.space_id)
			OR EXISTS (SELECT 1 FROM phara_document_mentions m
				WHERE m.source_id=$3 AND m.source_version=$4 AND m.target_id=d.id))`, targets, accountID, sourceID, version)
	if err != nil {
		return err
	}
	valid, err := pgx.CollectRows(rows, pgx.RowToStructByPos[documentPointer])
	if err != nil {
		return err
	}
	allowed := make(map[documentPointer]bool, len(valid))
	for _, pointer := range valid {
		allowed[pointer] = true
	}
	for _, mention := range mentions {
		if !allowed[mention.Target] {
			return errDocumentLink
		}
	}
	return nil
}

func indexPublication(ctx context.Context, tx pgx.Tx, documentID, version int64, refs documentReferences) error {
	if len(refs.Mentions) != 0 {
		positions := make([][]any, 0, len(refs.Mentions))
		for i, mention := range refs.Mentions {
			positions = append(positions, []any{documentID, version, i, mention.Target.DocumentID, mention.Quote})
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"phara_document_mentions"},
			[]string{"source_id", "source_version", "position", "target_id", "quote"}, pgx.CopyFromRows(positions)); err != nil {
			return err
		}
	}
	if len(refs.Images) != 0 {
		ids := make([]string, 0, len(refs.Images))
		for _, image := range refs.Images {
			ids = append(ids, image.ID)
		}
		_, err := tx.Exec(ctx, `INSERT INTO phara_document_version_images (document_id,version,image_id)
			SELECT $1,$2,id FROM unnest($3::text[]) AS id ON CONFLICT DO NOTHING`, documentID, version, ids)
		return err
	}
	return nil
}
