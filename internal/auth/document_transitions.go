package auth

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"phara/internal/collaboration"
)

const (
	collaborationHeartbeat = 8 * time.Second
	collaborationGrace     = 30 * time.Second
)

var (
	errCollaborationReset = errors.New("document generation changed")
	errCollaborationBusy  = errors.New("other editors are present")
	errDocumentChanged    = errors.New("document changed before switching modes")
)

type transitionRequest struct {
	ExpectedVersion    int64
	ExpectedGeneration int64
	ExpectedRevision   int64
	Client             pgtype.UUID
}

type collaborationPresence struct {
	Email     string     `json:"email"`
	Person    *PersonRef `json:"person"`
	WaitUntil *time.Time `json:"waitUntil,omitempty"`
}

type retainedDraft struct {
	documentContent
	Generation int64 `json:"generation"`
}

func (s *Service) collaborationEditors(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, err := positiveID(r.PathValue("document"))
	if err != nil {
		libraryError(w, err)
		return
	}
	var client pgtype.UUID
	if value := r.URL.Query().Get("client"); value != "" && client.Scan(value) != nil {
		invalidLibraryInput(w, "collaboration-client")
		return
	}
	ctx := r.Context()
	result := []collaborationPresence{}
	err = s.withLibraryRole(ctx, accountID, spaceID, false, func(tx pgx.Tx, _ string) error {
		var err error
		result, err = activeCollaborators(ctx, tx, id, spaceID, accountID, client, s.now())
		return err
	})
	if err != nil {
		libraryError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}

func activeCollaborators(ctx context.Context, tx pgx.Tx, id, spaceID, accountID int64, client pgtype.UUID, now time.Time) ([]collaborationPresence, error) {
	rows, err := tx.Query(ctx, `SELECT a.email,max(session.seen_at),phara_space_person_json($2,a.id)
		FROM phara_collaboration_sessions session
		JOIN phara_documents d ON d.id=session.document_id
		JOIN phara_accounts a ON a.id=session.account_id
		JOIN phara_space_member_access access ON access.space_id=d.space_id AND access.account_id=a.id AND access.role='editor'
		WHERE d.id=$1 AND d.space_id=$2 AND d.mode='collaborative' AND session.seen_at>$5
		AND NOT (session.account_id=$3 AND session.client_id IS NOT DISTINCT FROM $4::uuid)
		GROUP BY a.id,a.email ORDER BY a.email`, id, spaceID, accountID, client, now.Add(-collaborationHeartbeat-collaborationGrace))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []collaborationPresence{}
	for rows.Next() {
		var member collaborationPresence
		var seen time.Time
		if err := rows.Scan(&member.Email, &seen, &member.Person); err != nil {
			return nil, err
		}
		detected := seen.Add(collaborationHeartbeat)
		if !now.Before(detected) {
			deadline := detected.Add(collaborationGrace)
			member.WaitUntil = &deadline
		}
		result = append(result, member)
	}
	return result, rows.Err()
}

func (s *Service) checkTransition(ctx context.Context, tx pgx.Tx, id, spaceID, accountID int64, current int64, input transitionRequest, conflict error) error {
	var revision int64
	if err := tx.QueryRow(ctx, `SELECT revision FROM phara_collaborative_documents WHERE document_id=$1`, id).Scan(&revision); err != nil {
		return err
	}
	if current != input.ExpectedVersion || revision != input.ExpectedRevision {
		return conflict
	}
	others, err := activeCollaborators(ctx, tx, id, spaceID, accountID, input.Client, s.now())
	if err != nil {
		return err
	}
	if len(others) > 0 {
		return errCollaborationBusy
	}
	return nil
}

func (s *Service) switchDocumentMode(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, err := positiveID(r.PathValue("document"))
	if err != nil {
		libraryError(w, err)
		return
	}
	var input struct {
		transitionRequest
		Mode                  string
		ExpectedDraftRevision int64
	}
	if !readRequest(w, r, &input) {
		return
	}
	if (input.Mode != manualDocument && input.Mode != collaborativeDocument) || input.ExpectedVersion < 0 ||
		input.ExpectedGeneration < 1 || input.ExpectedDraftRevision < 0 {
		invalidLibraryInput(w, "document-mode")
		return
	}

	ctx := r.Context()
	alertBroker := s.workspaceAlertReviewBroker
	ctx, alertSources := collectWorkspaceAlertSourcesReview(ctx, alertBroker != nil)
	var result documentDetail
	err = s.withLibraryRole(ctx, accountID, spaceID, true, func(tx pgx.Tx, role string) error {
		version, generation, mode, draft, err := lockDocument(ctx, tx, spaceID, id, accountID)
		if err != nil {
			return err
		}
		if generation != input.ExpectedGeneration || mode == input.Mode || version != input.ExpectedVersion {
			return errDocumentChanged
		}
		if mode == collaborativeDocument {
			if err := s.checkTransition(ctx, tx, id, spaceID, accountID, version, input.transitionRequest, errDocumentChanged); err != nil {
				return err
			}
		} else {
			if (draft == nil && input.ExpectedDraftRevision != 0) || (draft != nil && draft.Revision != input.ExpectedDraftRevision) {
				return errDraftConflict
			}
			if err := enableCollaboration(ctx, tx, id, spaceID, accountID, version, generation, draft); err != nil {
				return err
			}
		}
		if err := changeDocumentGeneration(ctx, tx, id, input.Mode); err != nil {
			return err
		}
		result, err = documentState(ctx, tx, id, spaceID, accountID, role)
		if err != nil {
			return err
		}
		return auditDocument(ctx, tx, s.now(), accountID, spaceID, id, "document.mode", "web")
	})
	publishWorkspaceAlertSourcesToBrokerReview(err, alertSources, alertBroker)
	if err != nil {
		libraryError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}

func enableCollaboration(ctx context.Context, tx pgx.Tx, id, spaceID, accountID, version, generation int64, draft *documentDraft) error {
	var start documentContent
	if draft != nil {
		start = draft.documentContent
		if draft.BaseVersion != version {
			merged, conflicts, err := mergeDraftPublication(ctx, tx, id, version, draft, nil)
			if err != nil {
				return err
			}
			if len(conflicts) > 0 {
				return errPublishConflict
			}
			start = merged
		}
		refs, err := referencesInDocument(start.Body)
		if err != nil {
			return err
		}
		if err := validateDocumentImages(ctx, tx, accountID, spaceID, id, refs.Images); err != nil {
			return err
		}
		if err := validateLinkTargets(ctx, tx, accountID, id, version, refs.Mentions); err != nil {
			return err
		}
		if err := validateDocumentPeople(ctx, tx, spaceID, id, version, refs.PersonMentions, draft, true); err != nil {
			return err
		}
		if err := validateDocumentTasks(ctx, tx, accountID, id, version, refs.TaskMentions, draft, true); err != nil {
			return err
		}
		if err := setDocumentPublication(ctx, tx, &documentDetail{ID: id, Version: version + 1, Published: &start}, accountID, refs, nil); err != nil {
			return err
		}
	} else if err := tx.QueryRow(ctx, `SELECT title,body FROM phara_document_versions
		WHERE document_id=$1 AND version=$2`, id, version).Scan(&start.Title, &start.Body); err != nil {
		return err
	}
	if err := resetCollaborativeCheckpoint(ctx, tx, id, start); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO phara_retained_document_drafts (document_id,author_id,generation,title,body)
		SELECT document_id,author_id,$3,title,body FROM phara_document_drafts WHERE document_id=$1 AND author_id<>$2`,
		id, accountID, generation); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM phara_document_drafts WHERE document_id=$1`, id)
	return err
}

func resetCollaborativeCheckpoint(ctx context.Context, tx pgx.Tx, id int64, content documentContent) error {
	checkpoint, err := collaboration.SeedDocument(content.Title, content.Body)
	if err != nil {
		return err
	}
	if len(checkpoint) > maxCollaborationUpdate {
		return errCollaborationUpdate
	}
	_, err = tx.Exec(ctx, `INSERT INTO phara_collaborative_documents (document_id,checkpoint) VALUES ($1,$2)
		ON CONFLICT (document_id) DO UPDATE SET checkpoint=excluded.checkpoint,
			revision=phara_collaborative_documents.revision+1,saved_window=NULL`, id, checkpoint)
	return err
}

func changeDocumentGeneration(ctx context.Context, tx pgx.Tx, id int64, mode string) error {
	if _, err := tx.Exec(ctx, `UPDATE phara_documents SET generation=generation+1,mode=$2 WHERE id=$1`, id, mode); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM phara_collaboration_sessions WHERE document_id=$1`, id)
	return err
}

func (s *Service) readRetainedDraft(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, idErr := positiveID(r.PathValue("document"))
	generation, generationErr := positiveID(r.PathValue("generation"))
	if idErr != nil || generationErr != nil {
		libraryError(w, pgx.ErrNoRows)
		return
	}
	ctx := r.Context()
	result := retainedDraft{Generation: generation}
	err := s.withLibraryRole(ctx, accountID, spaceID, false, func(tx pgx.Tx, role string) error {
		if role != "editor" {
			return errLibraryReadOnly
		}
		err := tx.QueryRow(ctx, `SELECT retained.title,retained.body FROM phara_retained_document_drafts retained
			JOIN phara_documents d ON d.id=retained.document_id
			WHERE d.id=$1 AND d.space_id=$2 AND retained.author_id=$3 AND retained.generation=$4`,
			id, spaceID, accountID, generation).Scan(&result.Title, &result.Body)
		if err != nil || r.Method == http.MethodHead {
			return err
		}
		return auditDocument(ctx, tx, s.now(), accountID, spaceID, id, "document.retained.read", "web")
	})
	if err != nil {
		libraryError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}
