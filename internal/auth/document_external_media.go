package auth

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
)

var errDocumentMediaClient = errors.New("update the document editor before modifying external links")

// A stale web editor understands only internal links and may discard the
// preview attribute when rebuilding JSON or Yjs marks. Block writes to such a
// document until it reloads the new editor; CLI writes use the server parser.
// This query reads only the locked document's current version and actor draft.
func requireDocumentMediaClient(ctx context.Context, tx pgx.Tx, r *http.Request, id, version, actor int64) error {
	if r.Header.Get("X-Phara-Document-Media") == "1" {
		return nil
	}
	var found bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM phara_document_versions WHERE document_id=$1 AND version=$2 AND jsonb_path_exists(body,'$.** ? (@.type == "link" && @.attrs.href like_regex "^https?://" flag "i")')) OR EXISTS(SELECT 1 FROM phara_document_drafts WHERE document_id=$1 AND author_id=$3 AND jsonb_path_exists(body,'$.** ? (@.type == "link" && @.attrs.href like_regex "^https?://" flag "i")'))`, id, version, actor).Scan(&found)
	if err != nil {
		return err
	}
	if found {
		return errDocumentMediaClient
	}
	return nil
}
