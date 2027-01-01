package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/collaboration"
)

var errCLIVersion = errors.New("CLI document version changed")

type cliDocument struct {
	ID         int64   `json:"id"`
	SpaceID    int64   `json:"spaceId"`
	Mode       string  `json:"mode"`
	Title      string  `json:"title"`
	Revision   int64   `json:"publishedVersion"`
	Version    string  `json:"version"`
	Markdown   *string `json:"markdown,omitempty"`
	Draft      bool    `json:"draft,omitempty"`
	DraftSaved bool    `json:"draftSaved,omitempty"`
}

func (s *Service) registerCLIDocuments(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/documents/search", s.cliSearch)
	mux.HandleFunc("GET /api/v1/documents/{document}/markdown", s.cliMarkdown(false))
	mux.HandleFunc("GET /api/v1/documents/{document}/draft/markdown", s.cliMarkdown(true))
	mux.HandleFunc("PUT /api/v1/documents/{document}/markdown", s.cliMarkdown(false))
	mux.HandleFunc("PUT /api/v1/documents/{document}/draft/markdown", s.cliMarkdown(true))
	mux.HandleFunc("POST /api/v1/documents/{document}/draft/publish", s.cliPublish)
}

func cliError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errCLIAuth):
		w.Header().Set("WWW-Authenticate", "Bearer")
		respond(w, http.StatusUnauthorized, map[string]string{"error": "cli-credentials"})
	case errors.Is(err, errCLIVersion), errors.Is(err, errDraftConflict), errors.Is(err, errPublishReviewChanged):
		respond(w, http.StatusPreconditionFailed, map[string]string{"error": "document-version"})
	case errors.Is(err, errDocumentMarkdown):
		respond(w, http.StatusUnprocessableEntity, map[string]string{"error": "document-markdown"})
	default:
		libraryError(w, err)
	}
}

func (s *Service) cliSearch(w http.ResponseWriter, r *http.Request) {
	var page documentSearchPage
	err := s.withCLI(r, func(tx pgx.Tx, accountID int64) error {
		pattern, offset, ok := readSearchParameters(w, r)
		if !ok {
			return errCLIResponse
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		var err error
		page, err = searchDocuments(ctx, tx, accountID, pattern, offset)
		if ctx.Err() == context.DeadlineExceeded {
			return context.DeadlineExceeded
		}
		return err
	})
	if errors.Is(err, errCLIResponse) {
		return
	}
	if errors.Is(err, context.DeadlineExceeded) {
		respond(w, http.StatusGatewayTimeout, map[string]string{"error": "document-search-timeout"})
	} else if err != nil {
		cliError(w, err)
	} else {
		respond(w, http.StatusOK, page)
	}
}

var errCLIResponse = errors.New("CLI response was sent")

func cliDocumentState(ctx context.Context, tx pgx.Tx, id, accountID int64, draft, write bool) (int64, documentDetail, error) {
	var spaceID int64
	if err := tx.QueryRow(ctx, "SELECT space_id FROM phara_documents WHERE id=$1", id).Scan(&spaceID); err != nil {
		return 0, documentDetail{}, err
	}
	if write {
		if _, err := lockLibraryPolicy(ctx, tx, spaceID); err != nil {
			return 0, documentDetail{}, err
		}
	}
	role, err := libraryRole(ctx, tx, accountID, spaceID)
	if err != nil {
		return 0, documentDetail{}, err
	}
	if (draft || write) && role != "editor" {
		return 0, documentDetail{}, errLibraryReadOnly
	}
	if write {
		if err := tx.QueryRow(ctx, "SELECT id FROM phara_documents WHERE id=$1 AND space_id=$2 FOR UPDATE", id, spaceID).Scan(&id); err != nil {
			return 0, documentDetail{}, err
		}
	}
	document, err := documentState(ctx, tx, id, spaceID, accountID, role)
	if err != nil {
		return 0, documentDetail{}, err
	}
	if draft && document.Mode != manualDocument {
		return 0, documentDetail{}, errDocumentMode
	}
	if !draft && document.Published == nil {
		return 0, documentDetail{}, pgx.ErrNoRows
	}
	return spaceID, document, nil
}

func cliDocumentContent(spaceID, accountID int64, detail documentDetail, draft bool) (cliDocument, documentContent) {
	var selected documentContent
	if detail.Published != nil {
		selected = *detail.Published
	}
	result := cliDocument{ID: detail.ID, SpaceID: spaceID, Mode: detail.Mode, Revision: detail.Version, Draft: draft}
	if draft {
		base, revision := detail.Version, int64(0)
		if detail.Draft != nil {
			base, revision = detail.Draft.BaseVersion, detail.Draft.Revision
			selected = detail.Draft.documentContent
			result.DraftSaved = true
		}
		result.Version = fmt.Sprintf("draft-%d-%d-%d-%d-%d", detail.ID, accountID, detail.Generation, base, revision)
	} else {
		result.Version = fmt.Sprintf("common-%d-%d-%d-%d", detail.ID, detail.Generation, detail.Version, detail.SyncRevision)
	}
	result.Title = selected.Title
	return result, selected
}

func respondCLIDocument(w http.ResponseWriter, result cliDocument) {
	w.Header().Set("ETag", strconv.Quote(result.Version))
	respond(w, http.StatusOK, result)
}

func (s *Service) cliMarkdown(draft bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := positiveID(r.PathValue("document"))
		if err != nil {
			cliError(w, err)
			return
		}
		writing := r.Method == http.MethodPut
		var result cliDocument
		ctx := r.Context()
		alertBroker := s.workspaceAlertReviewBroker
		ctx, alertSources := collectWorkspaceAlertSourcesReview(ctx, writing && !draft && alertBroker != nil)
		err = s.withCLI(r, func(tx pgx.Tx, accountID int64) error {
			var body json.RawMessage
			var inputErr error
			if writing {
				body, inputErr = readCLIMarkdown(w, r)
				if errors.Is(inputErr, errCLIResponse) {
					return inputErr
				}
			}
			spaceID, document, err := cliDocumentState(ctx, tx, id, accountID, draft, writing)
			if err != nil {
				return err
			}
			current, selected := cliDocumentContent(spaceID, accountID, document, draft)
			result = current
			if !writing {
				markdown, err := exportDocumentMarkdown(selected.Body)
				result.Markdown = &markdown
				if err != nil || r.Method == http.MethodHead {
					return err
				}
				return auditDocument(ctx, tx, s.now(), accountID, spaceID, id, "document.read", "cli")
			}
			if !draft && document.Mode != collaborativeDocument {
				return errDocumentMode
			}
			if err := requireCLIIfMatch(w, r, current.Version); err != nil {
				return err
			}
			if inputErr != nil {
				return inputErr
			}
			if err := requireDocumentTaskClient(ctx, tx, r, id, document.Version, accountID); err != nil {
				return err
			}
			if sameMarkdownBody(body, selected.Body) {
				return nil
			}
			selected.Body = body
			if draft {
				base, revision := document.Version, int64(0)
				if document.Draft != nil {
					base, revision = document.Draft.BaseVersion, document.Draft.Revision
				}
				refs, err := referencesInDocument(body)
				if err != nil {
					return err
				}
				revision, err = writeDocumentDraft(ctx, tx, accountID, spaceID, id,
					draftInput{documentContent: selected, BaseVersion: &base, Revision: &revision, Generation: document.Generation}, refs)
				if err != nil {
					return err
				}
				document.Draft = &documentDraft{documentContent: selected, BaseVersion: base, Revision: revision}
			} else {
				state := collaborationState{Version: document.Version, Generation: document.Generation, Revision: document.SyncRevision}
				if err := s.editSharedMarkdown(ctx, tx, accountID, spaceID, id, selected.Body, &state); err != nil {
					return err
				}
				document.Version, document.SyncRevision = state.Version, state.Revision
			}
			result, _ = cliDocumentContent(spaceID, accountID, document, draft)
			return auditDocument(ctx, tx, s.now(), accountID, spaceID, id, "document.save", "cli")
		})
		publishWorkspaceAlertSourcesToBrokerReview(err, alertSources, alertBroker)
		if errors.Is(err, errCLIResponse) {
			return
		}
		if err != nil {
			cliError(w, err)
			return
		}
		respondCLIDocument(w, result)
	}
}

func requireCLIIfMatch(w http.ResponseWriter, r *http.Request, version string) error {
	values := r.Header.Values("If-Match")
	if len(values) == 0 {
		respond(w, http.StatusPreconditionRequired, map[string]string{"error": "document-if-match"})
		return errCLIResponse
	}
	if len(values) != 1 || values[0] != strconv.Quote(version) {
		return errCLIVersion
	}
	return nil
}

func readCLIMarkdown(w http.ResponseWriter, r *http.Request) (json.RawMessage, error) {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "text/markdown" {
		respond(w, http.StatusUnsupportedMediaType, map[string]string{"error": "markdown-content-type"})
		return nil, errCLIResponse
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxMarkdownBytes))
	if err != nil {
		return nil, errDocumentMarkdown
	}
	return parseDocumentMarkdown(data)
}

func sameMarkdownBody(left, right json.RawMessage) bool {
	var a, b documentNode
	return decodeMarkdownTree(left, &a) == nil && decodeMarkdownTree(right, &b) == nil && markdownEqual(a, b)
}

func (s *Service) editSharedMarkdown(ctx context.Context, tx pgx.Tx, accountID, spaceID, id int64, body json.RawMessage, state *collaborationState) error {
	if err := tx.QueryRow(ctx, "SELECT checkpoint FROM phara_collaborative_documents WHERE document_id=$1", id).Scan(&state.Update); err != nil {
		return err
	}
	doc, err := collaboration.Open(state.Update)
	if err != nil {
		return err
	}
	defer doc.Destroy()
	if err := collaboration.EditBody(doc, body); err != nil {
		return errDocumentMarkdown
	}
	raw, err := collaboration.Body(doc)
	normalized, valid := normalizeDocumentBody(raw)
	if err != nil || !valid || !sameMarkdownBody(body, normalized) {
		return errDocumentMarkdown
	}
	return s.saveCollaboration(ctx, tx, spaceID, id, accountID, doc, state, true)
}

func (s *Service) cliPublish(w http.ResponseWriter, r *http.Request) {
	id, err := positiveID(r.PathValue("document"))
	if err != nil {
		cliError(w, err)
		return
	}
	var result cliDocument
	var review *publicationReview
	ctx := r.Context()
	alertBroker := s.workspaceAlertReviewBroker
	ctx, alertSources := collectWorkspaceAlertSourcesReview(ctx, alertBroker != nil)
	err = s.withCLI(r, func(tx pgx.Tx, accountID int64) error {
		var input struct {
			ExpectedVersion *int64
			Choices         []string
		}
		if !readRequest(w, r, &input) {
			return errCLIResponse
		}
		spaceID, document, err := cliDocumentState(ctx, tx, id, accountID, true, true)
		if err != nil {
			return err
		}
		current, _ := cliDocumentContent(spaceID, accountID, document, true)
		if err := requireCLIIfMatch(w, r, current.Version); err != nil {
			return err
		}
		if document.Draft == nil {
			return errDraftConflict
		}
		if !validMergeRequest(input.ExpectedVersion, input.Choices) {
			return errPublishChoices
		}
		updated, conflicts, err := publishDraft(ctx, tx, accountID, spaceID, id, documentPublishInput{
			Revision: document.Draft.Revision, BaseVersion: &document.Draft.BaseVersion, Generation: document.Generation,
			ExpectedVersion: input.ExpectedVersion, Choices: input.Choices,
		})
		review = conflicts
		if err != nil {
			return err
		}
		result, _ = cliDocumentContent(spaceID, accountID, updated, false)
		return auditDocument(ctx, tx, s.now(), accountID, spaceID, id, "document.publish", "cli")
	})
	publishWorkspaceAlertSourcesToBrokerReview(err, alertSources, alertBroker)
	if errors.Is(err, errCLIResponse) {
		return
	}
	if errors.Is(err, errPublishConflict) && review != nil {
		respond(w, http.StatusConflict, review)
	} else if err != nil {
		cliError(w, err)
	} else {
		respondCLIDocument(w, result)
	}
}
