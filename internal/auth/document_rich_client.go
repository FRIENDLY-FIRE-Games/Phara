package auth

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
)

var errDocumentRichClient = errors.New("the editor must be updated before changing rich formatting")

// A stale browser schema must never overwrite marks/attributes it cannot render.
// This is an additive capability check, after the normal ACL and document locks.
// CLI Markdown uses the server's canonical structured round-trip representation.
func requireRichEditorClient(ctx context.Context, tx pgx.Tx, r *http.Request, id, version, actor int64) error {
	if r.Header.Get("X-Phara-Rich-Editor") == "1" {
		return nil
	}
	var rich bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(
        SELECT 1 FROM (
            SELECT body FROM phara_document_versions WHERE document_id=$1 AND version=$2
            UNION ALL
            SELECT body FROM phara_document_drafts WHERE document_id=$1 AND author_id=$3
        ) accepted WHERE jsonb_path_exists(body,'$.** ? (@.type == "textStyle" || @.type == "highlight" || @.attrs.textAlign == "left" || @.attrs.textAlign == "center" || @.attrs.textAlign == "right" || @.attrs.textAlign == "justify")')
    )`, id, version, actor).Scan(&rich)
	if err != nil {
		return err
	}
	if rich {
		return errDocumentRichClient
	}
	return nil
}
