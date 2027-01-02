package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

var errTreeCycle = errors.New("tree move would create a cycle")
var errTreeConflict = errors.New("tree node moved in another request")

const libraryTreePageSize = 250

type libraryTreeRef struct {
	Kind string `json:"kind"`
	ID   int64  `json:"id"`
}

func (r libraryTreeRef) valid(root bool) bool {
	return (r.Kind == "folder" || r.Kind == "document") && r.ID > 0 && r.ID <= 9007199254740991 || root && r.Kind == "root" && r.ID == 0
}
func treeParent(folderID, docID *int64) libraryTreeRef {
	if folderID != nil {
		return libraryTreeRef{"folder", *folderID}
	}
	if docID != nil {
		return libraryTreeRef{"document", *docID}
	}
	return libraryTreeRef{"root", 0}
}
func (r libraryTreeRef) columns() (*int64, *int64) {
	switch r.Kind {
	case "folder":
		return &r.ID, nil
	case "document":
		return nil, &r.ID
	}
	return nil, nil
}

type libraryTreeNode struct {
	Kind        string `json:"kind"`
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	Published   bool   `json:"published"`
	ParentKind  string `json:"parentKind"`
	ParentID    int64  `json:"parentId"`
	HasChildren bool   `json:"hasChildren"`
	SortKind    int    `json:"-"`
	SortTitle   string `json:"-"`
}
type libraryTreeCursor struct {
	Kind  int    `json:"kind"`
	Title string `json:"title"`
	ID    int64  `json:"id"`
}

func treeRefQuery(r *http.Request) (libraryTreeRef, error) {
	kind := r.URL.Query().Get("kind")
	if kind == "" {
		kind = "root"
	}
	if kind == "root" && r.URL.Query().Get("id") == "" {
		return libraryTreeRef{"root", 0}, nil
	}
	id, err := positiveID(r.URL.Query().Get("id"))
	ref := libraryTreeRef{kind, id}
	if err != nil || !ref.valid(false) {
		return libraryTreeRef{}, pgx.ErrNoRows
	}
	return ref, nil
}

// A document is visible iff its publication or the viewer's own draft exists.
// A visible node under a hidden draft is promoted to the visible root. Neither
// the node response nor its path exposes the hidden parent's ID/title.
const visibleLibraryTree = `WITH RECURSIVE visible_documents AS MATERIALIZED (
 SELECT d.id,d.folder_id,d.parent_document_id,COALESCE(v.title,own.title) AS title,d.version>0 AS published
 FROM phara_documents d
 LEFT JOIN phara_document_versions v ON v.document_id=d.id AND v.version=d.version
 LEFT JOIN phara_document_drafts own ON own.document_id=d.id AND own.author_id=$2 AND $3
 WHERE d.space_id=$1 AND (v.document_id IS NOT NULL OR own.document_id IS NOT NULL)
), tree_nodes AS MATERIALIZED (
 SELECT 'folder'::text AS kind,f.id,f.name AS title,true AS published,
 CASE WHEN f.parent_id IS NOT NULL THEN 'folder' WHEN parent.id IS NOT NULL THEN 'document' ELSE 'root' END AS parent_kind,
 COALESCE(f.parent_id,parent.id,0)::bigint AS parent_id,0 AS sort_kind
 FROM phara_folders f LEFT JOIN visible_documents parent ON parent.id=f.parent_document_id WHERE f.space_id=$1
 UNION ALL
 SELECT 'document',d.id,d.title,d.published,
 CASE WHEN d.folder_id IS NOT NULL THEN 'folder' WHEN parent.id IS NOT NULL THEN 'document' ELSE 'root' END,
 COALESCE(d.folder_id,parent.id,0)::bigint,1
 FROM visible_documents d LEFT JOIN visible_documents parent ON parent.id=d.parent_document_id
), tree_child_counts AS (SELECT parent_kind,parent_id FROM tree_nodes GROUP BY parent_kind,parent_id) `
const treeNodeColumns = `n.kind,n.id,n.title,n.published,n.parent_kind,n.parent_id, c.parent_id IS NOT NULL,n.sort_kind,lower(n.title)`
const treeNodeJoin = ` LEFT JOIN tree_child_counts c ON c.parent_kind=n.kind AND c.parent_id=n.id `

func loadVisibleTreeNode(ctx context.Context, tx pgx.Tx, spaceID, accountID int64, editor bool, ref libraryTreeRef) (libraryTreeNode, error) {
	var node libraryTreeNode
	rows, err := tx.Query(ctx, visibleLibraryTree+`SELECT `+treeNodeColumns+` FROM tree_nodes n `+treeNodeJoin+`WHERE n.kind=$4 AND n.id=$5`, spaceID, accountID, editor, ref.Kind, ref.ID)
	if err != nil {
		return node, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[libraryTreeNode])
}
func visibleParentDocument(ctx context.Context, tx pgx.Tx, spaceID, accountID int64, id *int64, editor bool) error {
	if id == nil {
		return nil
	}
	var found bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM phara_documents d WHERE d.space_id=$1 AND d.id=$2 AND (d.version>0 OR ($4 AND EXISTS(SELECT 1 FROM phara_document_drafts own WHERE own.document_id=d.id AND own.author_id=$3))))`, spaceID, *id, accountID, editor).Scan(&found); err != nil {
		return err
	}
	if !found {
		return pgx.ErrNoRows
	}
	return nil
}
func lockLibraryTree(ctx context.Context, tx pgx.Tx, spaceID int64) error {
	// A separate advisory lock serializes structural mutations in one space;
	// policy locks still serialize member/grant changes independently.
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('phara-library-tree:'||$1::bigint::text,0))`, spaceID)
	return err
}
func (s *Service) registerLibraryTree(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/spaces/{space}/library/tree", s.libraryRoute(s.listLibraryTree))
	mux.HandleFunc("GET /api/spaces/{space}/library/tree/path", s.libraryRoute(s.libraryTreePath))
	mux.HandleFunc("PUT /api/spaces/{space}/library/tree/move", s.sameOrigin(s.libraryRoute(s.moveLibraryTreeNode)))
	mux.HandleFunc("PUT /api/spaces/{space}/folders/{folder}/name", s.sameOrigin(s.libraryRoute(s.renameLibraryFolder)))
}
func (s *Service) listLibraryTree(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	parent, err := treeRefQuery(r)
	if err != nil {
		libraryError(w, err)
		return
	}
	var cursor libraryTreeCursor
	cursor.Kind = -1
	if raw := r.URL.Query().Get("after"); raw != "" {
		decoded, e := base64.RawURLEncoding.DecodeString(raw)
		if len(raw) > 1024 || e != nil || json.Unmarshal(decoded, &cursor) != nil || cursor.Kind < 0 || cursor.Kind > 1 || cursor.ID < 1 || len([]rune(cursor.Title)) > 100 {
			invalidLibraryInput(w, "tree-cursor")
			return
		}
	}
	result := struct {
		Nodes []libraryTreeNode `json:"nodes"`
		Next  *string           `json:"next"`
	}{Nodes: []libraryTreeNode{}}
	ctx := r.Context()
	var authorizedRole string
	err = s.withLibraryRole(ctx, accountID, spaceID, false, func(tx pgx.Tx, role string) error {
		authorizedRole = role
		if parent.Kind == "folder" {
			if _, e := folderInSpace(ctx, tx, spaceID, accountID, &parent.ID, role == "editor"); e != nil {
				return e
			}
		}
		if parent.Kind == "document" {
			if e := visibleParentDocument(ctx, tx, spaceID, accountID, &parent.ID, role == "editor"); e != nil {
				return e
			}
		}
		rows, e := tx.Query(ctx, visibleLibraryTree+`SELECT `+treeNodeColumns+` FROM tree_nodes n `+treeNodeJoin+`WHERE n.parent_kind=$4 AND n.parent_id=$5 AND (n.sort_kind,lower(n.title),n.id)>($6,$7,$8) ORDER BY n.sort_kind,lower(n.title),n.id LIMIT $9`, spaceID, accountID, role == "editor", parent.Kind, parent.ID, cursor.Kind, cursor.Title, cursor.ID, libraryTreePageSize+1)
		if e != nil {
			return e
		}
		result.Nodes, e = pgx.CollectRows(rows, pgx.RowToStructByPos[libraryTreeNode])
		if e != nil {
			return e
		}
		if len(result.Nodes) > libraryTreePageSize {
			last := result.Nodes[libraryTreePageSize-1]
			data, _ := json.Marshal(libraryTreeCursor{last.SortKind, last.SortTitle, last.ID})
			next := base64.RawURLEncoding.EncodeToString(data)
			result.Next = &next
			result.Nodes = result.Nodes[:libraryTreePageSize]
		}
		return nil
	})
	if err != nil {
		libraryError(w, err)
		return
	}
	// Only the canonical first root page gets a conditional representation.
	// The current ACL and full visible ordered result above always run first.
	respondAuthorizedTreePage(w,r,accountID,spaceID,authorizedRole,result)
}
func (s *Service) libraryTreePath(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	node, err := treeRefQuery(r)
	if err != nil || !node.valid(false) {
		libraryError(w, pgx.ErrNoRows)
		return
	}
	var result []libraryTreeNode
	ctx := r.Context()
	err = s.withLibraryRole(ctx, accountID, spaceID, false, func(tx pgx.Tx, role string) error {
		rows, e := tx.Query(ctx, visibleLibraryTree+`, path AS (SELECT n.*,0 AS depth,ARRAY[n.kind||':'||n.id::text] AS visited FROM tree_nodes n WHERE n.kind=$4 AND n.id=$5 UNION ALL SELECT n.*,p.depth+1,p.visited||(n.kind||':'||n.id::text) FROM path p JOIN tree_nodes n ON n.kind=p.parent_kind AND n.id=p.parent_id WHERE NOT (n.kind||':'||n.id::text)=ANY(p.visited)) SELECT `+treeNodeColumns+` FROM path n `+treeNodeJoin+`ORDER BY n.depth DESC`, spaceID, accountID, role == "editor", node.Kind, node.ID)
		if e != nil {
			return e
		}
		result, e = pgx.CollectRows(rows, pgx.RowToStructByPos[libraryTreeNode])
		if e != nil {
			return e
		}
		if len(result) == 0 {
			return pgx.ErrNoRows
		}
		if result[0].ParentKind != "root" {
			return errTreeCycle
		}
		return nil
	})
	if err != nil {
		libraryError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}
type libraryTreeMoveCommand struct{ Node, Parent, ExpectedParent libraryTreeRef }

func (s *Service) moveLibraryTreeNode(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	var input libraryTreeMoveCommand
	if !readRequest(w, r, &input) { return }
	if !input.Node.valid(false) || !input.Parent.valid(true) || !input.ExpectedParent.valid(true) {
		invalidLibraryInput(w, "tree-node")
		return
	}
	var result libraryTreeNode
	ctx := r.Context()
	err := s.withLibraryRole(ctx, accountID, spaceID, true, func(tx pgx.Tx, _ string) error {
		if e := lockLibraryTree(ctx, tx, spaceID); e != nil { return e }
		var e error
		result, e = s.moveLibraryTreeNodeLocked(ctx, tx, accountID, spaceID, input)
		return e
	})
	if err != nil { libraryError(w, err); return }
	respond(w, http.StatusOK, result)
}

// The caller holds the existing library editor policy and structural locks.
// Both ordinary reparenting and dormant ranked reparenting use this exact
// authority, including actual mixed ancestry and the one existing audit event.
func (s *Service) moveLibraryTreeNodeLocked(ctx context.Context, tx pgx.Tx, accountID, spaceID int64, input libraryTreeMoveCommand) (libraryTreeNode, error) {
	var result libraryTreeNode
	current, e := loadVisibleTreeNode(ctx, tx, spaceID, accountID, true, input.Node)
	if e != nil { return result, e }
	if (libraryTreeRef{current.ParentKind, current.ParentID}) != input.ExpectedParent { return result, errTreeConflict }
	if input.Parent == input.ExpectedParent { return current, nil }
	if input.Parent.Kind != "root" {
		if _, e = loadVisibleTreeNode(ctx, tx, spaceID, accountID, true, input.Parent); e != nil { return result, e }
	}
	// Walk actual mixed parent edges, including any invisible ancestor. UNION
	// deduplicates corrupt legacy rows; the space lock forbids concurrent cycles.
	var cycle bool
	e = tx.QueryRow(ctx, `WITH RECURSIVE nodes AS (SELECT 'folder'::text kind,id,CASE WHEN parent_id IS NOT NULL THEN 'folder' WHEN parent_document_id IS NOT NULL THEN 'document' ELSE 'root' END parent_kind,COALESCE(parent_id,parent_document_id,0) parent_id FROM phara_folders WHERE space_id=$1 UNION ALL SELECT 'document',id,CASE WHEN folder_id IS NOT NULL THEN 'folder' WHEN parent_document_id IS NOT NULL THEN 'document' ELSE 'root' END,COALESCE(folder_id,parent_document_id,0) FROM phara_documents WHERE space_id=$1), ancestors AS (SELECT * FROM nodes WHERE kind=$2 AND id=$3 UNION SELECT n.* FROM ancestors a JOIN nodes n ON n.kind=a.parent_kind AND n.id=a.parent_id) SELECT EXISTS(SELECT 1 FROM ancestors WHERE kind=$4 AND id=$5)`, spaceID, input.Parent.Kind, input.Parent.ID, input.Node.Kind, input.Node.ID).Scan(&cycle)
	if e != nil { return result, e }
	if cycle { return result, errTreeCycle }
	parentFolder, parentDoc := input.Parent.columns()
	query := `UPDATE phara_documents SET folder_id=$3,parent_document_id=$4 WHERE space_id=$1 AND id=$2`
	if input.Node.Kind == "folder" { query = `UPDATE phara_folders SET parent_id=$3,parent_document_id=$4 WHERE space_id=$1 AND id=$2` }
	if _, e = tx.Exec(ctx, query, spaceID, input.Node.ID, parentFolder, parentDoc); e != nil { return result, e }
	result, e = loadVisibleTreeNode(ctx, tx, spaceID, accountID, true, input.Node)
	if e != nil { return result, e }
	return result, recordAudit(ctx, tx, s.now(), auditEvent{actor: accountID, space: spaceID, kind: input.Node.Kind, object: input.Node.ID, action: input.Node.Kind + ".move", origin: "web"})
}
func (s *Service) renameLibraryFolder(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, err := positiveID(r.PathValue("folder"))
	if err != nil {
		libraryError(w, err)
		return
	}
	var input struct{ Name string }
	if !readRequest(w, r, &input) {
		return
	}
	name := strings.TrimSpace(input.Name)
	if !validGroupName(name) {
		invalidLibraryInput(w, "folder-name")
		return
	}
	var result libraryTreeNode
	ctx := r.Context()
	err = s.withLibraryRole(ctx, accountID, spaceID, true, func(tx pgx.Tx, _ string) error {
		if e := lockLibraryTree(ctx, tx, spaceID); e != nil {
			return e
		}
		ref := libraryTreeRef{"folder", id}
		if _, e := loadVisibleTreeNode(ctx, tx, spaceID, accountID, true, ref); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `UPDATE phara_folders SET name=$3 WHERE space_id=$1 AND id=$2`, spaceID, id, name); e != nil {
			return e
		}
		var e error
		result, e = loadVisibleTreeNode(ctx, tx, spaceID, accountID, true, ref)
		if e != nil {
			return e
		}
		return recordAudit(ctx, tx, s.now(), auditEvent{actor: accountID, space: spaceID, kind: "folder", object: id, action: "folder.rename", origin: "web"})
	})
	if err != nil {
		libraryError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}
