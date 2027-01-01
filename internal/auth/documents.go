package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"phara/internal/collaboration"
)

const (
	manualDocument        = "manual"
	collaborativeDocument = "collaborative"
)

type documentContent struct {
	Title string          `json:"title"`
	Body  json.RawMessage `json:"body"`
}

type documentDraft struct {
	documentContent
	BaseVersion int64 `json:"baseVersion"`
	Revision    int64 `json:"revision"`
}

type documentDetail struct {
	ID               int64            `json:"id"`
	FolderID         *int64           `json:"folderId"`
	ParentDocumentID *int64           `json:"parentDocumentId,omitempty"`
	Version          int64            `json:"version"`
	Mode             string           `json:"mode"`
	Generation       int64            `json:"generation"`
	SyncRevision     int64            `json:"syncRevision,omitempty"`
	Retained         []int64          `json:"retainedDrafts,omitempty"`
	Merged           bool             `json:"merged,omitempty"`
	CanEdit          bool             `json:"canEdit"`
	Published        *documentContent `json:"published"`
	Draft            *documentDraft   `json:"draft"`
}

func (s *Service) createDocument(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	var input struct {
		Title            string
		FolderID         *int64
		ParentDocumentID *int64
		Mode             string
	}
	if !readRequest(w, r, &input) {
		return
	}
	if input.FolderID != nil && input.ParentDocumentID != nil {
		invalidLibraryInput(w, "tree-parent")
		return
	}
	title := strings.TrimSpace(input.Title)
	if !validGroupName(title) {
		invalidLibraryInput(w, "document-title")
		return
	}
	mode := input.Mode
	if mode == "" {
		mode = manualDocument
	}
	if mode != manualDocument && mode != collaborativeDocument {
		invalidLibraryInput(w, "document-mode")
		return
	}
	initial := documentContent{Title: title, Body: json.RawMessage(emptyDocument)}
	result := documentDetail{CanEdit: true, Mode: mode, Generation: 1, FolderID: input.FolderID, ParentDocumentID: input.ParentDocumentID}
	ctx := r.Context()
	err := s.withLibraryRole(ctx, accountID, spaceID, true, func(tx pgx.Tx, _ string) error {
		if err := lockLibraryTree(ctx, tx, spaceID); err != nil {
			return err
		}
		if err := visibleParentDocument(ctx, tx, spaceID, accountID, input.ParentDocumentID, true); err != nil {
			return err
		}
		if _, err := folderInSpace(ctx, tx, spaceID, accountID, input.FolderID, true); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO phara_documents (space_id,folder_id,mode,parent_document_id) VALUES ($1,$2,$3,$4) RETURNING id`, spaceID, input.FolderID, mode, input.ParentDocumentID).Scan(&result.ID); err != nil {
			return err
		}
		if mode == collaborativeDocument {
			checkpoint, err := collaboration.Seed(title)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO phara_collaborative_documents (document_id,checkpoint)
				VALUES ($1,$2)`, result.ID, checkpoint); err != nil {
				return err
			}
			result.Version, result.Published = 1, &initial
			result.SyncRevision = 1
			if err := setDocumentPublication(ctx, tx, &result, accountID, documentReferences{}, nil); err != nil {
				return err
			}
			return auditDocument(ctx, tx, s.now(), accountID, spaceID, result.ID, "document.create", "web")
		}
		result.Draft = &documentDraft{documentContent: initial, Revision: 1}
		_, err := tx.Exec(ctx, `INSERT INTO phara_document_drafts (document_id, author_id, base_version, revision, title, body)
			VALUES ($1,$2,0,1,$3,$4)`, result.ID, accountID, title, result.Draft.Body)
		if err != nil {
			return err
		}
		return auditDocument(ctx, tx, s.now(), accountID, spaceID, result.ID, "document.create", "web")
	})
	if err != nil {
		libraryError(w, err)
		return
	}
	respond(w, http.StatusCreated, result)
}

func (s *Service) readDocument(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, err := positiveID(r.PathValue("document"))
	if err != nil {
		libraryError(w, err)
		return
	}
	var result documentDetail
	ctx := r.Context()
	var role string
	err = s.withLibraryRole(ctx, accountID, spaceID, false, func(tx pgx.Tx, currentRole string) error {
		role = currentRole
		var err error
		result, err = documentState(ctx, tx, id, spaceID, accountID, role)
		if err != nil || r.Method == http.MethodHead {
			return err
		}
		return auditDocument(ctx, tx, s.now(), accountID, spaceID, id, "document.read", "web")
	})
	if err != nil {
		libraryError(w, err)
		return
	}
	respondAuthorizedDocumentPage(w, r, accountID, spaceID, role, result)
}

func documentState(ctx context.Context, tx pgx.Tx, id, spaceID, accountID int64, role string) (documentDetail, error) {
	result := documentDetail{ID: id, CanEdit: role == "editor"}
	var common, own documentContent
	var commonTitle, ownTitle *string
	var base, revision int64
	err := tx.QueryRow(ctx, `SELECT d.version,d.folder_id,CASE WHEN EXISTS(SELECT 1 FROM phara_documents parent WHERE parent.id=d.parent_document_id AND (parent.version>0 OR ($4 AND EXISTS(SELECT 1 FROM phara_document_drafts pd WHERE pd.document_id=parent.id AND pd.author_id=$3)))) THEN d.parent_document_id END,d.mode,d.generation,COALESCE(sync.revision,0), p.title, p.body, own.title, own.body,
		COALESCE(own.base_version,0), COALESCE(own.revision,0), ARRAY(
			SELECT generation FROM phara_retained_document_drafts
			WHERE document_id=d.id AND author_id=$3 AND $4 ORDER BY generation DESC)
		FROM phara_documents d
		LEFT JOIN phara_collaborative_documents sync ON sync.document_id=d.id AND d.mode='collaborative'
		LEFT JOIN phara_document_versions p ON p.document_id=d.id AND p.version=d.version
		LEFT JOIN phara_document_drafts own ON own.document_id=d.id AND own.author_id=$3 AND $4 AND d.mode='manual'
		WHERE d.id=$1 AND d.space_id=$2 AND (p.document_id IS NOT NULL OR own.document_id IS NOT NULL)`,
		id, spaceID, accountID, result.CanEdit).
		Scan(&result.Version, &result.FolderID, &result.ParentDocumentID, &result.Mode, &result.Generation, &result.SyncRevision,
			&commonTitle, &common.Body, &ownTitle, &own.Body, &base, &revision, &result.Retained)
	if err != nil {
		return result, err
	}
	if commonTitle != nil {
		common.Title = *commonTitle
		result.Published = &common
	}
	if ownTitle != nil {
		own.Title = *ownTitle
		result.Draft = &documentDraft{documentContent: own, BaseVersion: base, Revision: revision}
	}
	return result, nil
}

type draftInput struct {
	documentContent
	BaseVersion *int64
	Revision    *int64
	Generation  int64
}

func (s *Service) saveDraft(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, err := positiveID(r.PathValue("document"))
	if err != nil {
		libraryError(w, err)
		return
	}
	var input draftInput
	if !readJSON(w, r, &input, 1<<20) {
		return
	}
	input.Title = strings.TrimSpace(input.Title)
	if !validGroupName(input.Title) {
		invalidLibraryInput(w, "document-title")
		return
	}
	body, valid := normalizeDocumentBody(input.Body)
	if input.BaseVersion == nil || input.Revision == nil || *input.BaseVersion < 0 || *input.Revision < 0 || !valid {
		invalidLibraryInput(w, "document-content")
		return
	}
	input.Body = body
	refs, err := referencesInDocument(body)
	if err != nil {
		libraryError(w, err)
		return
	}
	ctx := r.Context()
	var revision int64
	err = s.withLibraryRole(ctx, accountID, spaceID, true, func(tx pgx.Tx, _ string) error {
		var err error
		version, _, _, _, err := lockDocument(ctx, tx, spaceID, id, accountID)
		if err != nil {
			return err
		}
		if err := requireDocumentPeopleClient(ctx, tx, r, id, version, accountID); err != nil {
			return err
		}
		if err := requireDocumentMediaClient(ctx, tx, r, id, version, accountID); err != nil {
			return err
		}

		revision, err = writeDocumentDraft(ctx, tx, accountID, spaceID, id, input, refs)
		if err != nil {
			return err
		}
		return auditDocument(ctx, tx, s.now(), accountID, spaceID, id, "document.autosave", "web")
	})
	if err != nil {
		libraryError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]int64{"revision": revision})
}

func writeDocumentDraft(ctx context.Context, tx pgx.Tx, accountID, spaceID, id int64, input draftInput, refs documentReferences) (int64, error) {
	version, generation, mode, draft, err := lockDocument(ctx, tx, spaceID, id, accountID)
	if err != nil {
		return 0, err
	}
	if !matchesDocumentGeneration(generation, input.Generation) {
		return 0, errCollaborationReset
	}
	if mode != manualDocument {
		return 0, errDocumentMode
	}
	if err := validateDocumentImages(ctx, tx, accountID, spaceID, id, refs.Images); err != nil {
		return 0, err
	}
	if err := validateLinkTargets(ctx, tx, accountID, id, version, refs.Mentions); err != nil {
		return 0, err
	}
	if err := validateDocumentPeople(ctx, tx, spaceID, id, version, refs.PersonMentions, draft, false); err != nil {
		return 0, err
	}
	if err := validateDocumentTasks(ctx, tx, accountID, id, version, refs.TaskMentions, draft, false); err != nil {
		return 0, err
	}
	base := *input.BaseVersion
	var revision int64
	if draft == nil {
		if *input.Revision != 0 || base < 1 || base > version {
			return 0, errDraftConflict
		}
		err = tx.QueryRow(ctx, `INSERT INTO phara_document_drafts (document_id, author_id, base_version, revision, title, body)
			VALUES ($1,$2,$3,1,$4,$5) RETURNING revision`, id, accountID, base, input.Title, input.Body).Scan(&revision)
		return revision, err
	}
	if draft.BaseVersion != base {
		return 0, errDraftConflict
	}
	if draft.Revision != *input.Revision {
		if draft.Revision == *input.Revision+1 && draft.Title == input.Title {
			var sameBody bool
			err := tx.QueryRow(ctx, `SELECT $1::jsonb = $2::jsonb`, draft.Body, input.Body).Scan(&sameBody)
			if err != nil {
				return 0, err
			}
			if sameBody {
				return draft.Revision, nil
			}
		}
		return 0, errDraftConflict
	}
	err = tx.QueryRow(ctx, `UPDATE phara_document_drafts SET title=$3, body=$4, revision=revision+1
		WHERE document_id=$1 AND author_id=$2 RETURNING revision`,
		id, accountID, input.Title, input.Body).Scan(&revision)
	return revision, err
}

type documentPublishInput struct {
	Revision        int64
	BaseVersion     *int64
	ExpectedVersion *int64
	Choices         []string
	Generation      int64
}

func (s *Service) publishDocument(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, err := positiveID(r.PathValue("document"))
	if err != nil {
		libraryError(w, err)
		return
	}
	var input documentPublishInput
	if !readRequest(w, r, &input) {
		return
	}
	if input.Revision < 1 || input.BaseVersion == nil || *input.BaseVersion < 0 {
		invalidLibraryInput(w, "document-content")
		return
	}
	if !validMergeRequest(input.ExpectedVersion, input.Choices) {
		invalidLibraryInput(w, "publish-choices")
		return
	}
	ctx := r.Context()
	alertBroker := s.workspaceAlertReviewBroker
	ctx, alertSources := collectWorkspaceAlertSourcesReview(ctx, alertBroker != nil)
	var result documentDetail
	var review *publicationReview
	err = s.withLibraryRole(ctx, accountID, spaceID, true, func(tx pgx.Tx, _ string) error {
		var err error
		version, _, _, _, err := lockDocument(ctx, tx, spaceID, id, accountID)
		if err != nil {
			return err
		}
		if err := requireRichEditorClient(ctx, tx, r, id, version, accountID); err != nil {
			return err
		}
		if err := requireDocumentMediaClient(ctx, tx, r, id, version, accountID); err != nil {
			return err
		}
		result, review, err = publishDraft(ctx, tx, accountID, spaceID, id, input)
		if err != nil {
			return err
		}
		return auditDocument(ctx, tx, s.now(), accountID, spaceID, id, "document.publish", "web")
	})
	publishWorkspaceAlertSourcesToBrokerReview(err, alertSources, alertBroker)
	if err != nil {
		if errors.Is(err, errPublishConflict) && review != nil {
			respond(w, http.StatusConflict, review)
			return
		}
		libraryError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}

func publishDraft(ctx context.Context, tx pgx.Tx, accountID, spaceID, id int64, input documentPublishInput) (documentDetail, *publicationReview, error) {
	result := documentDetail{ID: id, CanEdit: true, Mode: manualDocument}
	version, generation, mode, draft, err := lockDocument(ctx, tx, spaceID, id, accountID)
	if err != nil {
		return result, nil, err
	}
	if !matchesDocumentGeneration(generation, input.Generation) {
		return result, nil, errCollaborationReset
	}
	if mode != manualDocument {
		return result, nil, errDocumentMode
	}
	if draft == nil || draft.Revision != input.Revision || draft.BaseVersion != *input.BaseVersion {
		return result, nil, errDraftConflict
	}
	if input.ExpectedVersion != nil && *input.ExpectedVersion != version {
		return result, nil, errPublishReviewChanged
	}
	publication := draft.documentContent
	if draft.BaseVersion != version {
		var conflicts []publicationConflict
		publication, conflicts, err = mergeDraftPublication(ctx, tx, id, version, draft, input.Choices)
		if err != nil {
			return result, nil, err
		}
		if len(conflicts) > 0 && input.ExpectedVersion == nil {
			return result, &publicationReview{Error: "publish-conflict", CurrentVersion: version, Conflicts: conflicts}, errPublishConflict
		}
		if len(conflicts) != len(input.Choices) {
			return result, nil, errPublishChoices
		}
		result.Merged = true
	} else if input.ExpectedVersion != nil {
		return result, nil, errPublishChoices
	}
	refs, err := referencesInDocument(publication.Body)
	if err != nil {
		return result, nil, err
	}
	if err := validateDocumentImages(ctx, tx, accountID, spaceID, id, refs.Images); err != nil {
		return result, nil, err
	}
	if err := validateLinkTargets(ctx, tx, accountID, id, version, refs.Mentions); err != nil {
		return result, nil, err
	}
	if err := validateDocumentPeople(ctx, tx, spaceID, id, version, refs.PersonMentions, draft, true); err != nil {
		return result, nil, err
	}
	if err := validateDocumentTasks(ctx, tx, accountID, id, version, refs.TaskMentions, draft, true); err != nil {
		return result, nil, err
	}
	result.Version = version + 1
	result.Published = &publication
	if err := setDocumentPublication(ctx, tx, &result, accountID, refs, nil); err != nil {
		return result, nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM phara_document_drafts WHERE document_id=$1 AND author_id=$2`, id, accountID); err != nil {
		return result, nil, err
	}
	merged := result.Merged
	result, err = documentState(ctx, tx, id, spaceID, accountID, "editor")
	result.Merged = merged
	return result, nil, err
}

func validMergeRequest(expected *int64, choices []string) bool {
	if expected == nil {
		return len(choices) == 0
	}
	if *expected < 1 || len(choices) == 0 || len(choices) > maxPublicationConflicts {
		return false
	}
	for _, choice := range choices {
		if choice != "common" && choice != "draft" {
			return false
		}
	}
	return true
}

func mergeDraftPublication(ctx context.Context, tx pgx.Tx, id, latest int64, draft *documentDraft, choices []string) (documentContent, []publicationConflict, error) {
	var base, common documentContent
	err := tx.QueryRow(ctx, `SELECT b.title,b.body,c.title,c.body
		FROM phara_document_versions b JOIN phara_document_versions c ON c.document_id=b.document_id
		WHERE b.document_id=$1 AND b.version=$2 AND c.version=$3`, id, draft.BaseVersion, latest).
		Scan(&base.Title, &base.Body, &common.Title, &common.Body)
	if err != nil {
		return documentContent{}, nil, err
	}
	return mergePublications(base, common, draft.documentContent, choices)
}

func setDocumentPublication(ctx context.Context, tx pgx.Tx, result *documentDetail, authorID int64, refs documentReferences, restoredFrom *int64) error {
	id, version := result.ID, result.Version
	if _, err := tx.Exec(ctx, `INSERT INTO phara_document_versions (document_id, version, title, body, author_id, restored_from)
		VALUES ($1,$2,$3,$4,$5,$6)`, id, version, result.Published.Title, result.Published.Body, authorID, restoredFrom); err != nil {
		return err
	}
	if restoredFrom == nil {
		if err := indexDocumentPeople(ctx, tx, id, version, version-1, authorID, refs.PersonMentions, true); err != nil {
			return err
		}
		if err := indexPublication(ctx, tx, id, version, refs); err != nil {
			return err
		}
	} else if err := copyPublicationIndex(ctx, tx, id, *restoredFrom, version); err != nil {
		return err
	}
	return tx.QueryRow(ctx, `UPDATE phara_documents AS d SET version=$2 WHERE id=$1 RETURNING folder_id,CASE WHEN EXISTS(SELECT 1 FROM phara_documents parent WHERE parent.id=d.parent_document_id AND (parent.version>0 OR EXISTS(SELECT 1 FROM phara_document_drafts pd WHERE pd.document_id=parent.id AND pd.author_id=$3))) THEN d.parent_document_id END`,
		id, version, authorID).Scan(&result.FolderID, &result.ParentDocumentID)
}

func matchesDocumentGeneration(current, expected int64) bool {
	return current == expected || (current == 1 && expected == 0)
}

func lockDocument(ctx context.Context, tx pgx.Tx, spaceID, id, accountID int64) (int64, int64, string, *documentDraft, error) {
	var version, generation int64
	var mode string
	if err := tx.QueryRow(ctx, `SELECT version, generation, mode FROM phara_documents WHERE id=$1 AND space_id=$2 FOR UPDATE`, id, spaceID).
		Scan(&version, &generation, &mode); err != nil {
		return 0, 0, "", nil, err
	}
	if mode == collaborativeDocument {
		return version, generation, mode, nil, nil
	}
	var draft documentDraft
	err := tx.QueryRow(ctx, `SELECT base_version, revision, title, body FROM phara_document_drafts
		WHERE document_id=$1 AND author_id=$2`, id, accountID).
		Scan(&draft.BaseVersion, &draft.Revision, &draft.Title, &draft.Body)
	if errors.Is(err, pgx.ErrNoRows) && version > 0 {
		return version, generation, mode, nil, nil
	}
	return version, generation, mode, &draft, err
}
