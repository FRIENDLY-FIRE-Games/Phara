package auth

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

func (q *agentQueue) editWithOpenAI(ctx context.Context, claim agentClaim, preparation agentPreparation) (json.RawMessage, error) {
	first, offers, err := q.dispatchOpenAI(ctx, claim, preparation, nil)
	if err != nil {
		return nil, err
	}
	if len(first.Images) == 0 {
		return applyOpenAIEdits(preparation.request.Target, first.Edits)
	}
	selection := openAIImageSelection{offers: offers, numbers: first.Images}
	final, _, err := q.dispatchOpenAI(ctx, claim, preparation, &selection)
	var limited openAIRateLimit
	var failure agentPageFailure
	switch {
	case errors.As(err, &limited):
		retry, markErr := q.db.Exec(ctx, `UPDATE phara_agent_pages SET automatic_retry=true
			WHERE job_id=$1 AND document_id=$2 AND attempt=$3 AND status='sent' AND NOT automatic_retry`,
			claim.job, claim.document, claim.attempt)
		if markErr != nil {
			return nil, markErr
		}
		if retry.RowsAffected() == 0 || !agentWait(ctx, max(time.Second, limited.retryAfter)) {
			return nil, agentPageFailure{"failed", "provider-rejected"}
		}
		final, _, err = q.dispatchOpenAI(ctx, claim, preparation, &selection)
	case errors.As(err, &failure) && (failure.reason == "image-format" || failure.reason == "image-limit"):
		selection.skipFiles = failure.reason
		final, _, err = q.dispatchOpenAI(ctx, claim, preparation, &selection)
	}
	if errors.Is(err, errAgentRejected) {
		return nil, agentPageFailure{"failed", "provider-rejected"}
	}
	if err != nil {
		return nil, err
	}
	if len(final.Images) != 0 {
		return nil, errDocumentMarkdown
	}
	return applyOpenAIEdits(preparation.request.Target, final.Edits)
}

func (q *agentQueue) dispatchOpenAI(ctx context.Context, claim agentClaim, preparation agentPreparation,
	selection *openAIImageSelection) (openAIResult, []openAIImageOffer, error) {
	dispatch, stop := context.WithCancel(ctx)
	defer stop()
	var response <-chan openAIResult
	var offers []openAIImageOffer
	err := pgx.BeginFunc(ctx, q.db, func(tx pgx.Tx) error {
		status, err := lockAgentClaim(ctx, tx, claim)
		if err != nil || status != "sent" {
			return err
		}
		var enabled bool
		var models, imageModels []string
		if err := tx.QueryRow(ctx, "SELECT enabled,models,image_models FROM phara_openai_policy FOR SHARE").Scan(&enabled, &models, &imageModels); err != nil {
			return err
		}
		if !enabled {
			return agentPageFailure{"failed", "provider-disabled"}
		}
		sources, err := openAISourceSpaces(ctx, tx, claim, preparation)
		if err != nil {
			return err
		}
		spaces := []int64{claim.space}
		creationSpace, err := agentCreationSpace(ctx, tx, claim)
		if err != nil {
			return err
		}
		if creationSpace != 0 {
			spaces = append(spaces, creationSpace)
		}
		for _, source := range sources {
			if source.SpaceID != 0 {
				spaces = append(spaces, source.SpaceID)
			}
		}
		slices.Sort(spaces)
		modelsBySpace := make(map[int64]string, len(spaces))
		for _, space := range slices.Compact(spaces) {
			if _, err := lockLibraryPolicy(ctx, tx, space); err != nil {
				if space == creationSpace && space != claim.space && errors.Is(err, pgx.ErrNoRows) {
					continue
				}
				return err
			}
			var model *string
			if err := tx.QueryRow(ctx, "SELECT openai_model FROM phara_spaces WHERE id=$1", space).Scan(&model); err != nil {
				return err
			}
			if model != nil {
				modelsBySpace[space] = *model
			}
		}
		model := modelsBySpace[claim.space]
		if model == "" {
			return agentPageFailure{"failed", "target-transfer"}
		}
		if !slices.Contains(models, model) {
			return agentPageFailure{"failed", "model-unavailable"}
		}
		current, err := openAITarget(ctx, tx, claim, preparation.actor)
		if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, errLibraryReadOnly) {
			return agentPageFailure{"failed", "write-access"}
		}
		if err != nil {
			return err
		}
		if current.Published == nil || !sameAgentVersion(preparation.detail, current) {
			return agentPageFailure{"conflict", "document-version"}
		}
		request := preparation.request
		skipped := make([]skippedAgentMaterial, 0)
		request.CreatedCards, err = q.agentCreationContext(ctx, tx, claim.job, preparation.actor, creationSpace,
			slices.Contains(models, modelsBySpace[creationSpace]), &skipped)
		if err != nil {
			return err
		}
		for _, source := range sources {
			content, reason, err := openAISource(ctx, tx, source, preparation.actor, slices.Contains(models, modelsBySpace[source.SpaceID]))
			if err != nil {
				return err
			}
			if reason != "" {
				if source.Explicit {
					skipped = append(skipped, skippedAgentMaterial{SourceID: source.DocumentID, Reason: reason})
				}
				continue
			}
			request.Sources = append(request.Sources, agentSource{ID: source.DocumentID, SpaceID: source.SpaceID, Content: content})
			if err := q.auditAgentDocument(ctx, tx, claim.job, preparation.actor, source.SpaceID, source.DocumentID, "document.agent.read"); err != nil {
				return err
			}
		}
		offers, err = openAIImageOffers(claim, request)
		if err != nil {
			return err
		}
		var advertised []openAIImageOffer
		if selection == nil {
			advertised = offers
		}
		payload, err := buildOpenAIRequest(model, request, advertised, selection != nil)
		if err != nil {
			return err
		}
		if selection != nil {
			if err := appendOpenAIFiles(ctx, tx, q.images, &payload, *selection, offers,
				slices.Contains(imageModels, model), &skipped); err != nil {
				return err
			}
		}
		skippedJSON, _ := json.Marshal(skipped)
		if _, err := tx.Exec(ctx, "UPDATE phara_agent_pages SET skipped=$3 WHERE job_id=$1 AND document_id=$2",
			claim.job, claim.document, skippedJSON); err != nil {
			return err
		}
		if err := q.auditAgentDocument(ctx, tx, claim.job, preparation.actor, claim.space, claim.document, "document.agent.read"); err != nil {
			return err
		}
		// Revocation and dispatch share database locks until the request body leaves the process.
		writeTimeout := 10 * time.Second
		if len(payload.files) != 0 {
			writeTimeout = 45 * time.Second
		}
		timer := time.AfterFunc(writeTimeout, stop)
		wrote, result := q.openAI.start(dispatch, payload)
		<-wrote
		timer.Stop()
		response = result
		return nil
	})
	if err != nil {
		return openAIResult{}, nil, err
	}
	if response == nil {
		return openAIResult{}, nil, context.Canceled
	}
	select {
	case result := <-response:
		return result, offers, result.err
	case <-ctx.Done():
		return openAIResult{}, nil, ctx.Err()
	}
}

func openAITarget(ctx context.Context, tx pgx.Tx, claim agentClaim, actor int64) (documentDetail, error) {
	role, err := libraryRole(ctx, tx, actor, claim.space)
	if err != nil {
		return documentDetail{}, err
	}
	if role != "editor" {
		return documentDetail{}, errLibraryReadOnly
	}
	var id int64
	if err := tx.QueryRow(ctx, "SELECT id FROM phara_documents WHERE id=$1 AND space_id=$2 AND version>0 FOR SHARE",
		claim.document, claim.space).Scan(&id); err != nil {
		return documentDetail{}, err
	}
	return documentState(ctx, tx, id, claim.space, actor, role)
}

type openAISourceSpace struct {
	DocumentID, SpaceID int64
	Explicit            bool
}

func openAISourceSpaces(ctx context.Context, tx pgx.Tx, claim agentClaim, preparation agentPreparation) ([]openAISourceSpace, error) {
	rows, err := tx.Query(ctx, `WITH linked AS (
			SELECT CASE WHEN m.source_id=$1 THEN m.target_id ELSE m.source_id END AS doc_id
			FROM phara_document_mentions m JOIN phara_documents d ON d.id=m.source_id AND d.version=m.source_version
			WHERE m.source_id=$1 OR m.target_id=$1
		), candidates AS (
			SELECT DISTINCT doc_id FROM linked JOIN phara_documents d ON d.id=doc_id
			JOIN phara_space_member_access a ON a.space_id=d.space_id AND a.account_id=$4
			WHERE doc_id<>$1 AND NOT doc_id=ANY($2) ORDER BY doc_id LIMIT $3
		)
		SELECT chosen.id,COALESCE(d.space_id,0),chosen.explicit
		FROM (SELECT unnest($2::bigint[]) AS id,true AS explicit UNION ALL SELECT doc_id,false FROM candidates) chosen
		LEFT JOIN phara_documents d ON d.id=chosen.id AND EXISTS (
			SELECT 1 FROM phara_space_member_access a WHERE a.space_id=d.space_id AND a.account_id=$4)
		WHERE chosen.id<>$1
		ORDER BY chosen.explicit DESC,chosen.id`, claim.document, preparation.sources, maxAgentPages-len(preparation.sources), preparation.actor)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[openAISourceSpace])
}

func openAISource(ctx context.Context, tx pgx.Tx, source openAISourceSpace, actor int64, allowed bool) (documentContent, string, error) {
	var content documentContent
	if source.SpaceID == 0 {
		return content, "source-unavailable", nil
	}
	if _, err := libraryRole(ctx, tx, actor, source.SpaceID); errors.Is(err, pgx.ErrNoRows) {
		return content, "source-unavailable", nil
	} else if err != nil {
		return content, "", err
	}
	if !allowed {
		return content, "source-transfer", nil
	}
	err := tx.QueryRow(ctx, `SELECT v.title,v.body FROM phara_documents d JOIN phara_document_versions v
		ON v.document_id=d.id AND v.version=d.version WHERE d.id=$1 AND d.space_id=$2 FOR SHARE OF d`,
		source.DocumentID, source.SpaceID).Scan(&content.Title, &content.Body)
	if errors.Is(err, pgx.ErrNoRows) {
		return content, "source-unavailable", nil
	}
	return content, "", err
}
