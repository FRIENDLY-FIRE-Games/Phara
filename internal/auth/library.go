package auth

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

var (
	errLibraryReadOnly      = errors.New("space role is read only")
	errFolderExists         = errors.New("folder name already exists in parent")
	errDraftConflict        = errors.New("draft changed")
	errPublishConflict      = errors.New("published version changed")
	errPublishReviewChanged = errors.New("publication changed after conflict review")
	errPublishChoices       = errors.New("publication choices do not match conflicts")
)

type libraryHandler func(http.ResponseWriter, *http.Request, int64, int64)

type folder struct {
	ID               int64  `json:"id"`
	ParentID         *int64 `json:"parentId"`
	Name             string `json:"name"`
	ParentDocumentID *int64 `json:"parentDocumentId,omitempty"`
}

type libraryDocument struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	Published bool   `json:"published"`
}

func (s *Service) registerLibrary(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/document-link-targets", s.findLinkTargets)
	mux.HandleFunc("GET /api/spaces/{space}/documents/{document}/people", s.libraryRoute(s.documentPeople))
	s.registerContentNotifications(mux)
	s.registerLibraryTree(mux)
	mux.HandleFunc("GET /api/documents/search", s.findDocuments)
	mux.HandleFunc("GET /api/spaces/{space}/library", s.libraryRoute(s.listFolder))
	mux.HandleFunc("POST /api/spaces/{space}/folders", s.sameOrigin(s.libraryRoute(s.createFolder)))
	mux.HandleFunc("POST /api/spaces/{space}/documents", s.sameOrigin(s.libraryRoute(s.createDocument)))
	mux.HandleFunc("GET /api/spaces/{space}/documents/{document}", s.libraryRoute(s.readDocument))
	mux.HandleFunc("PUT /api/spaces/{space}/documents/{document}/draft", s.sameOrigin(s.libraryRoute(s.saveDraft)))
	mux.HandleFunc("POST /api/spaces/{space}/documents/{document}/publish", s.sameOrigin(s.libraryRoute(s.publishDocument)))
	mux.HandleFunc("GET /api/spaces/{space}/documents/{document}/mentions", s.libraryRoute(s.listMentions))
	if !s.tasksDisabled {
		mux.HandleFunc("GET /api/spaces/{space}/documents/{document}/tasks", s.libraryRoute(s.listDocumentTasks))
	}
	mux.HandleFunc("GET /api/spaces/{space}/documents/{document}/versions", s.libraryRoute(s.listVersions))
	mux.HandleFunc("GET /api/spaces/{space}/documents/{document}/versions/{version}", s.libraryRoute(s.readVersion))
	mux.HandleFunc("POST /api/spaces/{space}/documents/{document}/versions/{version}/restore", s.sameOrigin(s.libraryRoute(s.restoreVersion)))
	s.registerCollaboration(mux)
}

func (s *Service) libraryRoute(next libraryHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		account, ok := s.requireAccount(w, r)
		if !ok {
			return
		}
		spaceID, err := positiveID(r.PathValue("space"))
		if err != nil {
			libraryError(w, err)
			return
		}
		next(w, r, account.ID, spaceID)
	}
}

func (s *Service) withLibraryRole(ctx context.Context, accountID, spaceID int64, write bool, operation func(pgx.Tx, string) error) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if write {
			if _, err := lockLibraryPolicy(ctx, tx, spaceID); err != nil {
				return err
			}
		}
		role, err := libraryRole(ctx, tx, accountID, spaceID)
		if err != nil {
			return err
		}
		if write && role != "editor" {
			return errLibraryReadOnly
		}
		return operation(tx, role)
	})
}

func lockLibraryPolicy(ctx context.Context, tx pgx.Tx, spaceID int64) (int64, error) {
	// Space and team locks serialize content writes with ownership, grant and roster changes.
	var ownerID int64
	if err := tx.QueryRow(ctx, `SELECT owner_id FROM phara_spaces WHERE id=$1 FOR SHARE`, spaceID).Scan(&ownerID); err != nil {
		return 0, err
	}
	return ownerID, lockSpaceTeams(ctx, tx, spaceID)
}

func lockSpaceTeams(ctx context.Context, tx pgx.Tx, spaceID int64) error {
	_, err := tx.Exec(ctx, `SELECT t.id FROM phara_space_teams g JOIN phara_teams t ON t.id=g.team_id
		WHERE g.space_id=$1 ORDER BY t.id FOR SHARE OF t`, spaceID)
	return err
}

func libraryRole(ctx context.Context, tx pgx.Tx, accountID, spaceID int64) (string, error) {
	var role string
	err := tx.QueryRow(ctx, `SELECT role FROM phara_space_member_access WHERE account_id=$1 AND space_id=$2`,
		accountID, spaceID).Scan(&role)
	return role, err
}

func positiveID(value string) (int64, error) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id < 1 {
		return 0, pgx.ErrNoRows
	}
	return id, nil
}

func folderInSpace(ctx context.Context, tx pgx.Tx, spaceID, accountID int64, folderID *int64, editor bool) (*folder, error) {
	if folderID == nil {
		return nil, nil
	}
	var result folder
	err := tx.QueryRow(ctx, `SELECT id,parent_id,name,CASE WHEN EXISTS(SELECT 1 FROM phara_documents d WHERE d.id=f.parent_document_id AND (d.version>0 OR ($4 AND EXISTS(SELECT 1 FROM phara_document_drafts own WHERE own.document_id=d.id AND own.author_id=$3)))) THEN parent_document_id END FROM phara_folders f WHERE f.space_id=$1 AND f.id=$2`,
		spaceID, *folderID, accountID, editor).Scan(&result.ID, &result.ParentID, &result.Name, &result.ParentDocumentID)
	return &result, err
}

func (s *Service) listFolder(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	var folderID *int64
	if param := r.URL.Query().Get("folder"); param != "" {
		id, err := positiveID(param)
		if err != nil {
			libraryError(w, err)
			return
		}
		folderID = &id
	}
	var result struct {
		Folder    *folder           `json:"folder"`
		Folders   []folder          `json:"folders"`
		Documents []libraryDocument `json:"documents"`
	}
	ctx := r.Context()
	var role string
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		role, err = libraryRole(ctx, tx, accountID, spaceID)
		if err != nil {
			return err
		}
		current, err := folderInSpace(ctx, tx, spaceID, accountID, folderID, role == "editor")
		if err != nil {
			return err
		}
		result.Folder = current
		folders, err := tx.Query(ctx, `SELECT id,parent_id,name,CASE WHEN EXISTS(SELECT 1 FROM phara_documents d WHERE d.id=f.parent_document_id AND (d.version>0 OR ($4 AND EXISTS(SELECT 1 FROM phara_document_drafts own WHERE own.document_id=d.id AND own.author_id=$3)))) THEN parent_document_id END FROM phara_folders f WHERE f.space_id=$1 AND (parent_id=$2 OR ($2::bigint IS NULL AND parent_id IS NULL)) ORDER BY name,id`, spaceID, folderID, accountID, role == "editor")
		if err != nil {
			return err
		}
		result.Folders, err = pgx.CollectRows(folders, pgx.RowToStructByPos[folder])
		if err != nil {
			return err
		}
		docs, err := tx.Query(ctx, `SELECT d.id, COALESCE(v.title, own.title), d.version>0
			FROM phara_documents d
			LEFT JOIN phara_document_versions v ON v.document_id=d.id AND v.version=d.version
			LEFT JOIN phara_document_drafts own ON own.document_id=d.id AND own.author_id=$3 AND $4
			WHERE d.space_id=$1 AND (d.folder_id=$2 OR ($2::bigint IS NULL AND d.folder_id IS NULL))
			AND (v.document_id IS NOT NULL OR own.document_id IS NOT NULL)
			ORDER BY 2, d.id`, spaceID, folderID, accountID, role == "editor")
		if err != nil {
			return err
		}
		result.Documents, err = pgx.CollectRows(docs, pgx.RowToStructByPos[libraryDocument])
		return err
	})
	if err != nil {
		libraryError(w, err)
		return
	}
	respondAuthorizedFolderPage(w, r, accountID, spaceID, role, folderID, result)
}

func (s *Service) createFolder(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	var input struct {
		Name             string
		ParentID         *int64
		ParentDocumentID *int64
	}
	if !readRequest(w, r, &input) {
		return
	}
	if input.ParentID != nil && input.ParentDocumentID != nil {
		invalidLibraryInput(w, "tree-parent")
		return
	}
	result := folder{ParentID: input.ParentID, ParentDocumentID: input.ParentDocumentID, Name: strings.TrimSpace(input.Name)}
	if !validGroupName(result.Name) {
		invalidLibraryInput(w, "folder-name")
		return
	}
	ctx := r.Context()
	err := s.withLibraryRole(ctx, accountID, spaceID, true, func(tx pgx.Tx, _ string) error {
		if err := lockLibraryTree(ctx, tx, spaceID); err != nil {
			return err
		}
		if err := visibleParentDocument(ctx, tx, spaceID, accountID, input.ParentDocumentID, true); err != nil {
			return err
		}
		if _, err := folderInSpace(ctx, tx, spaceID, accountID, input.ParentID, true); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO phara_folders(space_id,parent_id,name,parent_document_id) VALUES($1,$2,$3,$4) RETURNING id`, spaceID, input.ParentID, result.Name, input.ParentDocumentID).Scan(&result.ID)
	})
	if err != nil {
		libraryError(w, err)
		return
	}
	respond(w, http.StatusCreated, result)
}

func invalidLibraryInput(w http.ResponseWriter, code string) {
	respond(w, http.StatusBadRequest, map[string]string{"error": code})
}

func libraryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		respond(w, http.StatusNotFound, map[string]string{"error": "library-access"})
	case errors.Is(err, errLibraryReadOnly):
		respond(w, http.StatusForbidden, map[string]string{"error": "library-read-only"})
	case errors.Is(err, errTreeCycle):
		invalidLibraryInput(w, "tree-cycle")
	case errors.Is(err, errTreeConflict):
		respond(w, http.StatusConflict, map[string]string{"error": "tree-conflict"})
	case errors.Is(err, errFolderExists):
		respond(w, http.StatusConflict, map[string]string{"error": "folder-exists"})
	case errors.Is(err, errDraftConflict):
		respond(w, http.StatusConflict, map[string]string{"error": "draft-conflict"})
	case errors.Is(err, errPublishConflict):
		respond(w, http.StatusConflict, map[string]string{"error": "publish-conflict"})
	case errors.Is(err, errPublishReviewChanged):
		respond(w, http.StatusConflict, map[string]string{"error": "publish-review-changed"})
	case errors.Is(err, errPublishChoices):
		invalidLibraryInput(w, "publish-choices")
	case errors.Is(err, errRestoreConflict):
		respond(w, http.StatusConflict, map[string]string{"error": "restore-conflict"})
	case errors.Is(err, errRestoreForbidden):
		respond(w, http.StatusForbidden, map[string]string{"error": "restore-forbidden"})
	case errors.Is(err, errRestoreCurrent):
		invalidLibraryInput(w, "restore-current")
	case errors.Is(err, errDocumentMode):
		respond(w, http.StatusConflict, map[string]string{"error": "document-mode"})
	case errors.Is(err, errCollaborationLimit):
		respond(w, http.StatusTooManyRequests, map[string]string{"error": "collaboration-session-limit"})
	case errors.Is(err, errCollaborationUpdate):
		invalidLibraryInput(w, "collaboration-update")
	case errors.Is(err, errCollaborationReset):
		respond(w, http.StatusConflict, map[string]string{"error": "collaboration-reset"})
	case errors.Is(err, errCollaborationBusy):
		respond(w, http.StatusConflict, map[string]string{"error": "collaboration-active-editors"})
	case errors.Is(err, errDocumentChanged):
		respond(w, http.StatusConflict, map[string]string{"error": "document-changed"})
	case errors.Is(err, errDocumentLink):
		invalidLibraryInput(w, "document-link")
	case errors.Is(err, errDocumentImage):
		invalidLibraryInput(w, "document-image")
	case errors.Is(err, errDocumentTaskMention):
		invalidLibraryInput(w, "document-task-mention")
	case errors.Is(err, errDocumentTaskClient):
		respond(w, http.StatusConflict, map[string]string{"error": "document-task-client-update"})
	case errors.Is(err, errDocumentPersonMention):
		invalidLibraryInput(w, "document-person-mention")
	case errors.Is(err, errDocumentRichClient):
		respond(w, http.StatusConflict, map[string]string{"error": "document-rich-client-update"})
	case errors.Is(err, errDocumentPersonClient):
		respond(w, http.StatusConflict, map[string]string{"error": "document-person-client-update"})
	case errors.Is(err, errDocumentMediaClient):
		respond(w, http.StatusConflict, map[string]string{"error": "document-media-client-update"})
	case errors.Is(err, errDocumentRefs):
		invalidLibraryInput(w, "document-references")
	default:
		internalError(w, err)
	}
}
