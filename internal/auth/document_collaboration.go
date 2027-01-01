package auth

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/antst/go-yjs/crdt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"phara/internal/collaboration"
)

const maxCollaborationUpdate = 2 << 20

var (
	errDocumentMode        = errors.New("operation does not apply to document mode")
	errCollaborationUpdate = errors.New("invalid collaborative update")
	errCollaborationLimit  = errors.New("too many collaborative editor sessions")
)

type collaborationState struct {
	Revision   int64  `json:"revision"`
	Version    int64  `json:"version"`
	Generation int64  `json:"generation"`
	Update     []byte `json:"update,omitempty"`
}

func (s *Service) registerCollaboration(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/spaces/{space}/documents/{document}/sync", s.libraryRoute(s.readCollaboration))
	mux.HandleFunc("GET /api/spaces/{space}/documents/{document}/editors", s.libraryRoute(s.collaborationEditors))
	mux.HandleFunc("GET /api/spaces/{space}/documents/{document}/retained-drafts/{generation}", s.libraryRoute(s.readRetainedDraft))
	mux.HandleFunc("POST /api/spaces/{space}/documents/{document}/mode", s.sameOrigin(s.libraryRoute(s.switchDocumentMode)))
	mux.HandleFunc("DELETE /api/spaces/{space}/documents/{document}/sync", s.sameOrigin(s.libraryRoute(s.closeCollaboration)))
	slots := make(chan struct{}, 2)
	mux.HandleFunc("POST /api/spaces/{space}/documents/{document}/sync",
		s.sameOrigin(s.libraryRoute(s.writeCollaboration(slots))))
}

func collaborationClient(w http.ResponseWriter, r *http.Request) (pgtype.UUID, int64, bool) {
	query := r.URL.Query()
	var client pgtype.UUID
	err := client.Scan(query.Get("client"))
	generation, generationErr := positiveID(query.Get("generation"))
	if err != nil || !client.Valid || generationErr != nil {
		invalidLibraryInput(w, "collaboration-client")
		return client, 0, false
	}
	return client, generation, true
}

func (s *Service) readCollaboration(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, err := positiveID(r.PathValue("document"))
	if err != nil {
		libraryError(w, err)
		return
	}
	var after int64
	if value := r.URL.Query().Get("after"); value != "" {
		after, err = strconv.ParseInt(value, 10, 64)
		if err != nil || after < 0 {
			invalidLibraryInput(w, "collaboration-revision")
			return
		}
	}
	client, generation, ok := collaborationClient(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	var state collaborationState
	err = s.withLibraryRole(ctx, accountID, spaceID, true, func(tx pgx.Tx, _ string) error {
		if err := lockCollaboration(ctx, tx, id, spaceID, generation, false, &state); err != nil {
			return err
		}
		if err := s.touchCollaboration(ctx, tx, id, accountID, client); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT revision,CASE WHEN revision<>$2 THEN checkpoint END
			FROM phara_collaborative_documents WHERE document_id=$1`, id, after).Scan(&state.Revision, &state.Update)
	})
	if err != nil {
		libraryError(w, err)
		return
	}
	respond(w, http.StatusOK, state)
}

func (s *Service) writeCollaboration(slots chan struct{}) libraryHandler {
	return func(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
		id, err := positiveID(r.PathValue("document"))
		if err != nil {
			libraryError(w, err)
			return
		}
		client, generation, ok := collaborationClient(w, r)
		if !ok {
			return
		}
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if media != "application/octet-stream" {
			respond(w, http.StatusUnsupportedMediaType, map[string]string{"error": "collaboration-binary"})
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			respond(w, http.StatusTooManyRequests, map[string]string{"error": "collaboration-busy"})
			return
		}
		update, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCollaborationUpdate))
		if err != nil || len(update) == 0 {
			invalidLibraryInput(w, "collaboration-update")
			return
		}
		ctx := r.Context()
		alertBroker := s.workspaceAlertReviewBroker
		ctx, alertSources := collectWorkspaceAlertSourcesReview(ctx, alertBroker != nil)
		var state collaborationState
		err = s.withLibraryRole(ctx, accountID, spaceID, true, func(tx pgx.Tx, _ string) error {
			if err := lockCollaboration(ctx, tx, id, spaceID, generation, true, &state); err != nil {
				return err
			}
			if err := requireDocumentPeopleClient(ctx, tx, r, id, state.Version, accountID); err != nil {
				return err
			}
			if err := requireDocumentMediaClient(ctx, tx, r, id, state.Version, accountID); err != nil {
				return err
			}

			if err := s.touchCollaboration(ctx, tx, id, accountID, client); err != nil {
				return err
			}
			return s.commitCollaboration(ctx, tx, spaceID, id, accountID, update, &state)
		})
		publishWorkspaceAlertSourcesToBrokerReview(err, alertSources, alertBroker)
		if err != nil {
			libraryError(w, err)
			return
		}
		respond(w, http.StatusOK, state)
	}
}

func lockCollaboration(ctx context.Context, tx pgx.Tx, id, spaceID, generation int64, write bool, state *collaborationState) error {
	var mode string
	lock := " FOR SHARE"
	if write {
		lock = " FOR UPDATE"
	}
	if err := tx.QueryRow(ctx, `SELECT version,generation,mode FROM phara_documents WHERE id=$1 AND space_id=$2`+lock,
		id, spaceID).Scan(&state.Version, &state.Generation, &mode); err != nil {
		return err
	}
	if state.Generation != generation || mode != collaborativeDocument {
		return errCollaborationReset
	}
	return nil
}

func (s *Service) touchCollaboration(ctx context.Context, tx pgx.Tx, id, accountID int64, client pgtype.UUID) error {
	// Keep the per-document admission ledger bounded even when a client supplies
	// a nonzero replay cursor and fresh arbitrary UUIDs. The document row lock
	// precedes this advisory lock consistently for readers and writers.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('collab-session:'||$1::bigint::text,0))`, id); err != nil {
		return err
	}
	now := s.now()
	if _, err := tx.Exec(ctx, `DELETE FROM phara_collaboration_sessions WHERE document_id=$1 AND seen_at<=$2`, id, now.Add(-collaborationHeartbeat-collaborationGrace)); err != nil {
		return err
	}
	var count int
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT count(*),COALESCE(bool_or(client_id=$3),false) FROM phara_collaboration_sessions WHERE document_id=$1 AND account_id=$2`, id, accountID, client).Scan(&count, &exists); err != nil {
		return err
	}
	if count >= 32 && !exists {
		return errCollaborationLimit
	}
	_, err := tx.Exec(ctx, `INSERT INTO phara_collaboration_sessions (document_id,account_id,client_id,seen_at)
 VALUES ($1,$2,$3,$4) ON CONFLICT (document_id,account_id,client_id) DO UPDATE SET seen_at=excluded.seen_at
 WHERE phara_collaboration_sessions.seen_at<=$5`, id, accountID, client, now, now.Add(-2*time.Second))
	return err
}

func (s *Service) closeCollaboration(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, err := positiveID(r.PathValue("document"))
	if err != nil {
		libraryError(w, err)
		return
	}
	client, generation, ok := collaborationClient(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err = s.withLibraryRole(ctx, accountID, spaceID, false, func(tx pgx.Tx, _ string) error {
		if err := lockCollaboration(ctx, tx, id, spaceID, generation, false, &collaborationState{}); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM phara_collaboration_sessions
			WHERE document_id=$1 AND account_id=$2 AND client_id=$3`, id, accountID, client)
		return err
	})
	if err != nil {
		libraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) commitCollaboration(ctx context.Context, tx pgx.Tx, spaceID, id, accountID int64, update []byte, state *collaborationState) error {
	err := tx.QueryRow(ctx, `SELECT revision,checkpoint FROM phara_collaborative_documents
		WHERE document_id=$1`, id).Scan(&state.Revision, &state.Update)
	if err != nil {
		return err
	}
	doc, err := collaboration.Open(state.Update)
	if err != nil {
		return err
	}
	defer doc.Destroy()
	if err := collaboration.Apply(doc, update); err != nil {
		return errCollaborationUpdate
	}
	return s.saveCollaboration(ctx, tx, spaceID, id, accountID, doc, state, false)
}

func (s *Service) saveCollaboration(ctx context.Context, tx pgx.Tx, spaceID, id, accountID int64, doc *crdt.Doc, state *collaborationState, explicit bool) error {
	checkpoint, err := crdt.EncodeStateAsUpdate(doc, nil)
	if err != nil || len(checkpoint) > maxCollaborationUpdate {
		return errCollaborationUpdate
	}
	if bytes.Equal(checkpoint, state.Update) {
		return nil
	}
	value := doc.GetMap(collaboration.Metadata).Get("title")
	title, ok := value.(string)
	if !ok || !validGroupName(title) {
		return errCollaborationUpdate
	}
	raw, err := collaboration.Body(doc)
	if err != nil {
		return errCollaborationUpdate
	}
	body, ok := normalizeDocumentBody(raw)
	if !ok || len(body) > 1<<20 {
		return errCollaborationUpdate
	}
	var unchanged bool
	if err := tx.QueryRow(ctx, `SELECT title=$3 AND body=$4::jsonb FROM phara_document_versions
		WHERE document_id=$1 AND version=$2`, id, state.Version, title, body).Scan(&unchanged); err != nil {
		return err
	}
	var window *time.Time
	if err := tx.QueryRow(ctx, "SELECT saved_window FROM phara_collaborative_documents WHERE document_id=$1", id).Scan(&window); err != nil {
		return err
	}
	if !unchanged {
		next := documentContent{Title: title, Body: body}
		refs, err := referencesInDocument(body)
		if err != nil {
			return err
		}
		if err := validateDocumentImages(ctx, tx, accountID, spaceID, id, refs.Images); err != nil {
			return err
		}
		if err := validateLinkTargets(ctx, tx, accountID, id, state.Version, refs.Mentions); err != nil {
			return err
		}
		if err := validateDocumentPeople(ctx, tx, spaceID, id, state.Version, refs.PersonMentions, nil, true); err != nil {
			return err
		}
		if err := validateDocumentTasks(ctx, tx, accountID, id, state.Version, refs.TaskMentions, nil, true); err != nil {
			return err
		}
		now := s.now().UTC()
		slot := now.Truncate(5 * time.Minute)
		if explicit || window == nil || slot.After(*window) {
			state.Version++
			result := documentDetail{ID: id, Version: state.Version, Published: &next}
			if err := setDocumentPublication(ctx, tx, &result, accountID, refs, nil); err != nil {
				return err
			}
			if explicit {
				window = nil
			} else {
				window = &slot
			}
		} else if err := replaceCollaborationPoint(ctx, tx, id, state.Version, accountID, now, next, refs); err != nil {
			return err
		}
	}
	err = tx.QueryRow(ctx, `UPDATE phara_collaborative_documents SET revision=revision+1,checkpoint=$2,saved_window=$3
		WHERE document_id=$1 RETURNING revision`, id, checkpoint, window).Scan(&state.Revision)
	state.Update = checkpoint
	if err == nil && !explicit {
		err = auditDocument(ctx, tx, s.now(), accountID, spaceID, id, "document.autosave", "web")
	}
	return err
}

func replaceCollaborationPoint(ctx context.Context, tx pgx.Tx, id, version, accountID int64, now time.Time,
	content documentContent, refs documentReferences,
) error {
	if _, err := tx.Exec(ctx, `UPDATE phara_document_versions SET title=$3,body=$4,author_id=$5,published_at=$6
		WHERE document_id=$1 AND version=$2`, id, version, content.Title, content.Body, accountID, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM phara_document_mentions WHERE source_id=$1 AND source_version=$2`, id, version); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM phara_document_version_images WHERE document_id=$1 AND version=$2`, id, version); err != nil {
		return err
	}
	if err := indexDocumentPeople(ctx, tx, id, version, version, accountID, refs.PersonMentions, true); err != nil {
		return err
	}
	return indexPublication(ctx, tx, id, version, refs)
}
