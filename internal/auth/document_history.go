package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	errRestoreForbidden = errors.New("account cannot restore this document")
	errRestoreConflict  = errors.New("document changed before restoration")
	errRestoreCurrent   = errors.New("document is already at the selected version")
)

const historyPageSize = 50

type versionSummary struct {
	Version      int64      `json:"version"`
	Title        string     `json:"title"`
	Author       string     `json:"author"`
	AuthorPerson *PersonRef `json:"authorPerson"`
	PublishedAt  time.Time  `json:"publishedAt"`
	RestoredFrom *int64     `json:"restoredFrom,omitempty"`
	AgentJobID   *int64     `json:"agentJobId,omitempty"`
}

type historyPage struct {
	CurrentVersion  int64            `json:"currentVersion"`
	CurrentRevision int64            `json:"currentRevision"`
	Generation      int64            `json:"generation"`
	CanRestore      bool             `json:"canRestore"`
	Versions        []versionSummary `json:"versions"`
	NextBefore      *int64           `json:"nextBefore,omitempty"`
}

func canRestoreDocument(account browserSession, ownerID int64) bool {
	return account.MFA && (account.Admin || account.ID == ownerID)
}

func (s *Service) listVersions(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, err := positiveID(r.PathValue("document"))
	if err != nil {
		libraryError(w, err)
		return
	}
	var before int64
	if raw := r.URL.Query().Get("before"); raw != "" {
		before, err = positiveID(raw)
		if err != nil {
			invalidLibraryInput(w, "document-version")
			return
		}
	}
	ctx := r.Context()
	var result historyPage
	err = s.withLibraryRole(ctx, accountID, spaceID, false, func(tx pgx.Tx, _ string) error {
		var ownerID int64
		if err := tx.QueryRow(ctx, `SELECT d.version,p.owner_id,d.generation,COALESCE(sync.revision,0)
			FROM phara_documents d JOIN phara_spaces p ON p.id=d.space_id
			LEFT JOIN phara_collaborative_documents sync ON sync.document_id=d.id AND d.mode='collaborative'
			WHERE d.id=$1 AND p.id=$2 AND d.version>0`,
			id, spaceID).Scan(&result.CurrentVersion, &ownerID, &result.Generation, &result.CurrentRevision); err != nil {
			return err
		}
		account, err := s.querySession(r, tx)
		if err != nil {
			return err
		}
		result.CanRestore = canRestoreDocument(account, ownerID)
		rows, err := tx.Query(ctx, `SELECT v.version, v.title, COALESCE(service.name,a.email), phara_space_person_json($5,v.author_id), v.published_at, v.restored_from,v.agent_job_id
			FROM phara_document_versions v JOIN phara_accounts a ON a.id=v.author_id
			LEFT JOIN phara_service_accounts service ON service.account_id=a.id
			WHERE v.document_id=$1 AND v.version<=$2 AND ($3::bigint=0 OR v.version<$3)
			ORDER BY v.version DESC LIMIT $4`, id, result.CurrentVersion, before, historyPageSize+1, spaceID)
		if err != nil {
			return err
		}
		result.Versions, err = pgx.CollectRows(rows, pgx.RowToStructByPos[versionSummary])
		if len(result.Versions) > historyPageSize {
			result.Versions = result.Versions[:historyPageSize]
			result.NextBefore = &result.Versions[historyPageSize-1].Version
		}
		return err
	})
	if err != nil {
		libraryError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}

func (s *Service) readVersion(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, idErr := positiveID(r.PathValue("document"))
	version, versionErr := positiveID(r.PathValue("version"))
	if idErr != nil || versionErr != nil {
		libraryError(w, pgx.ErrNoRows)
		return
	}
	var result struct {
		versionSummary
		Body json.RawMessage `json:"body"`
	}
	ctx := r.Context()
	var admittedRole string
	err := s.withLibraryRole(ctx, accountID, spaceID, false, func(tx pgx.Tx, role string) error {
		admittedRole = role
		err := tx.QueryRow(ctx, `SELECT v.version, v.title, COALESCE(service.name,a.email), phara_space_person_json($2,v.author_id), v.published_at, v.restored_from,v.agent_job_id, v.body
			FROM phara_document_versions v
			JOIN phara_documents d ON d.id=v.document_id
			JOIN phara_accounts a ON a.id=v.author_id
			LEFT JOIN phara_service_accounts service ON service.account_id=a.id
			WHERE d.id=$1 AND d.space_id=$2 AND v.version=$3 AND d.version>=v.version`,
			id, spaceID, version).
			Scan(&result.Version, &result.Title, &result.Author, &result.AuthorPerson, &result.PublishedAt, &result.RestoredFrom, &result.AgentJobID, &result.Body)
		if err != nil || r.Method == http.MethodHead {
			return err
		}
		return recordAudit(ctx, tx, s.now(), auditEvent{actor: accountID, space: spaceID, object: id, related: version,
			action: "document.version.read", origin: "web", kind: "document"})
	})
	if err != nil {
		libraryError(w, err)
		return
	}
	// The existing read transaction, current library ACL and audit must succeed
	// even on 304. Only the exact published saved-version route opts in.
	respondAuthorizedDocumentVersion(w, r, accountID, spaceID, id, version, admittedRole, result)
}

func (s *Service) restoreVersion(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, idErr := positiveID(r.PathValue("document"))
	source, versionErr := positiveID(r.PathValue("version"))
	if idErr != nil || versionErr != nil {
		libraryError(w, pgx.ErrNoRows)
		return
	}
	var input transitionRequest
	if !readRequest(w, r, &input) {
		return
	}
	if input.ExpectedVersion < 1 || input.ExpectedGeneration < 0 || input.ExpectedRevision < 0 {
		invalidLibraryInput(w, "document-version")
		return
	}
	ctx := r.Context()
	var result documentDetail
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		ownerID, err := lockLibraryPolicy(ctx, tx, spaceID)
		if err != nil {
			return err
		}
		role, err := libraryRole(ctx, tx, accountID, spaceID)
		if err != nil {
			return err
		}
		account, err := s.querySession(r, tx)
		if err != nil {
			return err
		}
		if !canRestoreDocument(account, ownerID) {
			return errRestoreForbidden
		}
		var current, generation int64
		var mode string
		if err := tx.QueryRow(ctx, `SELECT version,generation,mode FROM phara_documents
			WHERE id=$1 AND space_id=$2 AND version>0 FOR UPDATE`, id, spaceID).Scan(&current, &generation, &mode); err != nil {
			return err
		}
		if !matchesDocumentGeneration(generation, input.ExpectedGeneration) || current != input.ExpectedVersion {
			return errRestoreConflict
		}
		if mode == collaborativeDocument {
			if err := s.checkTransition(ctx, tx, id, spaceID, accountID, current, input, errRestoreConflict); err != nil {
				return err
			}
		}
		if source == current {
			return errRestoreCurrent
		}
		var previous documentContent
		if err := tx.QueryRow(ctx, `SELECT title, body FROM phara_document_versions
			WHERE document_id=$1 AND version=$2 AND version<$3`, id, source, current).
			Scan(&previous.Title, &previous.Body); err != nil {
			return err
		}
		result = documentDetail{ID: id, Version: current + 1, Published: &previous}
		if err := setDocumentPublication(ctx, tx, &result, accountID, documentReferences{}, &source); err != nil {
			return err
		}
		if mode == collaborativeDocument {
			if err := resetCollaborativeCheckpoint(ctx, tx, id, previous); err != nil {
				return err
			}
			if err := changeDocumentGeneration(ctx, tx, id, mode); err != nil {
				return err
			}
		}
		result, err = documentState(ctx, tx, id, spaceID, accountID, role)
		if err != nil {
			return err
		}
		return recordAudit(ctx, tx, s.now(), auditEvent{actor: accountID, space: spaceID, object: id, related: source,
			action: "document.restore", origin: "web", kind: "document"})
	})
	if err != nil {
		libraryError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}

func copyPublicationIndex(ctx context.Context, tx pgx.Tx, id, source, version int64) error {
	if _, err := tx.Exec(ctx, `INSERT INTO phara_document_mentions (source_id,source_version,position,target_id,quote)
		SELECT source_id,$3,position,target_id,quote FROM phara_document_mentions
		WHERE source_id=$1 AND source_version=$2`, id, source, version); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO phara_document_person_mentions(document_id,version,position,account_id,handle_snapshot) SELECT document_id,$3,position,account_id,handle_snapshot FROM phara_document_person_mentions WHERE document_id=$1 AND version=$2`, id, source, version); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO phara_document_version_images (document_id,version,image_id)
		SELECT document_id,$3,image_id FROM phara_document_version_images
		WHERE document_id=$1 AND version=$2`, id, source, version)
	return err
}
