package auth

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const agentLeaderLock = 719780326240176

var errAgentRejected = errors.New("provider explicitly rejected the request before processing")

type agentClaim struct {
	job, document, space int64
	task                 int64
	attempt              int
}

func (claim agentClaim) targetKey() int64 {
	if claim.task != 0 {
		return -claim.task
	}
	return claim.document
}

type agentSource struct {
	ID      int64
	SpaceID int64
	Content documentContent
}

type agentRequest struct {
	Instruction  string
	Target       documentContent
	Sources      []agentSource
	CreatedCards []agentCreatedCard
}

type agentProvider func(context.Context, agentRequest) (json.RawMessage, error)

type agentPreparation struct {
	request           agentRequest
	actor             int64
	detail            documentDetail
	sources           []int64
	attachmentSources []int64
	attachmentInputs  []int64
	copyAttachments   map[int64]int64
	removeAttachments []taskAttachment
	taskVersion       int64
	creationVersion   int64
}

func previewAgent(ctx context.Context, request agentRequest) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var body documentNode
	if err := decodeMarkdownTree(request.Target.Body, &body); err != nil {
		return nil, errDocumentMarkdown
	}
	body.Content = append(body.Content, documentNode{Type: "paragraph",
		Content: []documentNode{{Type: "text", Text: request.Instruction}}})
	return json.Marshal(body)
}

func (q *agentQueue) run(ctx context.Context) {
	if q.providerName() == "" {
		q.maintain(ctx)
		return
	}
	for ctx.Err() == nil {
		if err := q.lead(ctx); err != nil && ctx.Err() == nil {
			log.Printf("agent queue unavailable: %T", err)
		}
		if !agentWait(ctx, time.Second) {
			return
		}
	}
}

func (q *agentQueue) lead(ctx context.Context) error {
	conn, err := q.db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	var leader bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", agentLeaderLock).Scan(&leader); err != nil || !leader {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if _, err := conn.Exec(cleanup, "SELECT pg_advisory_unlock($1)", agentLeaderLock); err != nil {
			_ = conn.Conn().Close(cleanup)
		}
	}()
	if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE phara_agent_pages p SET status=CASE WHEN p.status='sent' THEN 'interrupted' ELSE 'queued' END,
			reason=CASE WHEN p.status='sent' THEN 'provider-interrupted' ELSE NULL END FROM phara_agent_jobs j
			WHERE j.id=p.job_id AND p.status IN ('preparing','sent') AND ($1 OR `+agentJobDocumentsOnly+`)`, !q.tasksDisabled); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE phara_agent_jobs j SET completed_at=$1 WHERE completed_at IS NULL
			AND ($2 OR `+agentJobDocumentsOnly+`)
			AND NOT EXISTS (SELECT 1 FROM phara_agent_pages p WHERE p.job_id=j.id AND p.status IN ('queued','preparing','sent'))`, q.now(), !q.tasksDisabled)
		return err
	}); err != nil {
		return err
	}
	working, cancel := context.WithCancel(ctx)
	defer cancel()
	var workers sync.WaitGroup
	for range 2 {
		workers.Go(func() { q.worker(working) })
	}
	workers.Go(func() { q.maintain(working) })
	// A broken leader connection must stop its workers before another instance takes over.
	for agentWait(working, time.Second) {
		ping, stop := context.WithTimeout(working, 2*time.Second)
		err = conn.Ping(ping)
		stop()
		if err != nil {
			break
		}
	}
	cancel()
	workers.Wait()
	return err
}

func (q *agentQueue) maintain(ctx context.Context) {
	for ctx.Err() == nil {
		cleanup, cancel := context.WithTimeout(ctx, 10*time.Second)
		_, err := q.db.Exec(cleanup, "DELETE FROM phara_agent_jobs WHERE completed_at<=$1", q.now().Add(-agentRetention))
		cancel()
		if err != nil && ctx.Err() == nil {
			log.Printf("agent cleanup failed: %T", err)
		}
		if !agentWait(ctx, time.Hour) {
			return
		}
	}
}

func agentWait(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (q *agentQueue) worker(ctx context.Context) {
	for ctx.Err() == nil {
		var claim agentClaim
		err := q.db.QueryRow(ctx, `WITH next AS (
			SELECT p.job_id,p.target_key FROM phara_agent_pages p JOIN phara_agent_jobs j ON j.id=p.job_id
			WHERE p.status='queued' AND p.available_at<=$1 AND j.canceled_at IS NULL AND j.provider=$2
			AND ($3 OR `+agentJobDocumentsOnly+`)
			ORDER BY p.available_at,p.job_id,p.target_key LIMIT 1 FOR UPDATE OF p SKIP LOCKED
		) UPDATE phara_agent_pages p SET status='preparing' FROM next
			WHERE p.job_id=next.job_id AND p.target_key=next.target_key
			RETURNING p.job_id,COALESCE(p.document_id,0),COALESCE(p.task_id,0),p.space_id,p.attempt`, q.now(), q.providerName(), !q.tasksDisabled).
			Scan(&claim.job, &claim.document, &claim.task, &claim.space, &claim.attempt)
		if err != nil {
			if !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
				log.Printf("agent claim failed: %T", err)
			}
			agentWait(ctx, 350*time.Millisecond)
			continue
		}
		if err := q.process(ctx, claim); err != nil && ctx.Err() == nil {
			log.Printf("agent page interrupted: %T", err)
			for ctx.Err() == nil {
				recovery := q.recoverClaim(ctx, claim)
				if recovery == nil || !agentWait(ctx, time.Second) {
					break
				}
			}
		}
	}
}

func lockAgentClaim(ctx context.Context, tx pgx.Tx, claim agentClaim) (string, error) {
	var canceled *time.Time
	err := tx.QueryRow(ctx, "SELECT canceled_at FROM phara_agent_jobs WHERE id=$1 FOR UPDATE", claim.job).Scan(&canceled)
	if errors.Is(err, pgx.ErrNoRows) || canceled != nil {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var status string
	err = tx.QueryRow(ctx, "SELECT status FROM phara_agent_pages WHERE job_id=$1 AND target_key=$2 AND attempt=$3 FOR UPDATE",
		claim.job, claim.targetKey(), claim.attempt).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return status, err
}

func (q *agentQueue) recoverClaim(ctx context.Context, claim agentClaim) error {
	return pgx.BeginFunc(ctx, q.db, func(tx pgx.Tx) error {
		status, err := lockAgentClaim(ctx, tx, claim)
		if err != nil {
			return err
		}
		switch status {
		case "preparing":
			_, err = tx.Exec(ctx, "UPDATE phara_agent_pages SET status='queued',available_at=$3 WHERE job_id=$1 AND target_key=$2",
				claim.job, claim.targetKey(), q.now().Add(time.Second))
			return err
		case "sent":
			return q.finishPage(ctx, tx, claim, "interrupted", "provider-unknown", 0)
		}
		return nil
	})
}

func (q *agentQueue) process(ctx context.Context, claim agentClaim) error {
	prepared, err := q.prepare(ctx, claim)
	if err != nil || prepared == nil {
		return err
	}
	call, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	key := claim
	q.activeMu.Lock()
	if q.active == nil {
		q.active = make(map[agentClaim]context.CancelFunc)
	}
	q.active[key] = cancel
	q.activeMu.Unlock()
	defer func() {
		q.activeMu.Lock()
		delete(q.active, key)
		q.activeMu.Unlock()
	}()
	var sent bool
	err = q.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM phara_agent_pages
		WHERE job_id=$1 AND target_key=$2 AND attempt=$3 AND status='sent')`, claim.job, claim.targetKey(), claim.attempt).Scan(&sent)
	if err != nil || !sent {
		return err
	}
	var body json.RawMessage
	var providerErr error
	if claim.targetKey() == 0 {
		body, providerErr = q.planAgentCreation(call, claim, prepared)
	} else if claim.task != 0 {
		body, providerErr = q.editAgentTask(call, claim, prepared)
	} else if q.openAI != nil {
		body, providerErr = q.editWithOpenAI(call, claim, *prepared)
	} else {
		body, providerErr = q.provider(call, prepared.request)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return q.applyResult(ctx, claim, *prepared, body, providerErr)
}

func (q *agentQueue) cancelRunning(job int64) {
	q.activeMu.Lock()
	defer q.activeMu.Unlock()
	for key, cancel := range q.active {
		if key.job == job {
			cancel()
		}
	}
}

type skippedAgentMaterial struct {
	SourceID     int64  `json:"sourceId,omitempty"`
	AttachmentID int64  `json:"attachmentId,omitempty"`
	ImageNumber  *int   `json:"imageNumber,omitempty"`
	Reason       string `json:"reason"`
}

func (q *agentQueue) prepare(ctx context.Context, claim agentClaim) (*agentPreparation, error) {
	var result *agentPreparation
	err := pgx.BeginFunc(ctx, q.db, func(tx pgx.Tx) error {
		status, err := lockAgentClaim(ctx, tx, claim)
		if err != nil || status != "preparing" {
			return err
		}
		prepared := &agentPreparation{}
		if err := tx.QueryRow(ctx, "SELECT actor_id,instruction,source_ids,attachment_source_ids,attachment_input_ids FROM phara_agent_jobs WHERE id=$1", claim.job).
			Scan(&prepared.actor, &prepared.request.Instruction, &prepared.sources, &prepared.attachmentSources, &prepared.attachmentInputs); err != nil {
			return err
		}
		if claim.targetKey() == 0 {
			if _, err := tx.Exec(ctx, "UPDATE phara_agent_pages SET status='sent' WHERE job_id=$1 AND target_key=0", claim.job); err != nil {
				return err
			}
			result = prepared
			return nil
		}
		if claim.task != 0 {
			if err := prepareAgentTask(ctx, tx, claim, prepared); err != nil {
				var failure agentPageFailure
				if errors.As(err, &failure) {
					return q.finishPage(ctx, tx, claim, failure.status, failure.reason, 0)
				}
				return err
			}
			result = prepared
			return nil
		}
		space, detail, err := cliDocumentState(ctx, tx, claim.document, prepared.actor, false, true)
		if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, errLibraryReadOnly) || (err == nil && space != claim.space) {
			return q.finishPage(ctx, tx, claim, "failed", "write-access", 0)
		}
		if err != nil {
			return err
		}
		prepared.detail = detail
		prepared.request.Target = *detail.Published
		if q.openAI != nil {
			if _, err := tx.Exec(ctx, "UPDATE phara_agent_pages SET status='sent' WHERE job_id=$1 AND document_id=$2",
				claim.job, claim.document); err != nil {
				return err
			}
			result = prepared
			return nil
		}
		skipped := []skippedAgentMaterial{}
		for _, id := range prepared.sources {
			if id == claim.document {
				continue
			}
			var source agentSource
			var space int64
			source.ID = id
			err := tx.QueryRow(ctx, `SELECT d.space_id,v.title,v.body FROM phara_documents d
				JOIN phara_document_versions v ON v.document_id=d.id AND v.version=d.version
				JOIN phara_space_member_access a ON a.space_id=d.space_id AND a.account_id=$2 WHERE d.id=$1`,
				id, prepared.actor).Scan(&space, &source.Content.Title, &source.Content.Body)
			if errors.Is(err, pgx.ErrNoRows) {
				skipped = append(skipped, skippedAgentMaterial{SourceID: id, Reason: "source-unavailable"})
				continue
			}
			if err != nil {
				return err
			}
			if err := q.auditAgentDocument(ctx, tx, claim.job, prepared.actor, space, id, "document.agent.read"); err != nil {
				return err
			}
			prepared.request.Sources = append(prepared.request.Sources, source)
		}
		if err := q.auditAgentDocument(ctx, tx, claim.job, prepared.actor, space, claim.document, "document.agent.read"); err != nil {
			return err
		}
		skippedJSON, _ := json.Marshal(skipped)
		if _, err := tx.Exec(ctx, "UPDATE phara_agent_pages SET status='sent',skipped=$3 WHERE job_id=$1 AND document_id=$2",
			claim.job, claim.document, skippedJSON); err != nil {
			return err
		}
		result = prepared
		return nil
	})
	return result, err
}

func (q *agentQueue) applyResult(ctx context.Context, claim agentClaim, preparation agentPreparation, raw json.RawMessage, providerErr error) error {
	return pgx.BeginFunc(ctx, q.db, func(tx pgx.Tx) error {
		status, err := lockAgentClaim(ctx, tx, claim)
		if err != nil || status != "sent" {
			return err
		}
		var failure agentPageFailure
		switch {
		case errors.As(providerErr, &failure):
			return q.finishPage(ctx, tx, claim, failure.status, failure.reason, 0)
		case errors.Is(providerErr, errAgentRejected):
			delay := time.Second
			var limited openAIRateLimit
			if errors.As(providerErr, &limited) {
				delay = max(delay, limited.retryAfter)
			}
			retry, err := tx.Exec(ctx, `UPDATE phara_agent_pages SET status='queued',automatic_retry=true,available_at=$3
				WHERE job_id=$1 AND target_key=$2 AND NOT automatic_retry`, claim.job, claim.targetKey(), q.now().Add(delay))
			if err != nil || retry.RowsAffected() == 1 {
				return err
			}
			return q.finishPage(ctx, tx, claim, "failed", "provider-rejected", 0)
		case errors.Is(providerErr, errDocumentMarkdown):
			return q.finishPage(ctx, tx, claim, "failed", "invalid-edit", 0)
		case providerErr != nil:
			return q.finishPage(ctx, tx, claim, "interrupted", "provider-unknown", 0)
		}
		if len(raw) > 1<<20 {
			return q.finishPage(ctx, tx, claim, "failed", "invalid-edit", 0)
		}
		if claim.targetKey() == 0 {
			return q.applyCreationPlan(ctx, tx, claim, preparation, raw)
		}
		if claim.task != 0 {
			return q.applyAgentTask(ctx, tx, claim, preparation, raw)
		}
		body, valid := normalizeDocumentBody(raw)
		if !valid || len(body) > 1<<20 {
			return q.finishPage(ctx, tx, claim, "failed", "invalid-edit", 0)
		}
		space, current, err := cliDocumentState(ctx, tx, claim.document, preparation.actor, false, true)
		if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, errLibraryReadOnly) || (err == nil && space != claim.space) {
			return q.finishPage(ctx, tx, claim, "failed", "write-access", 0)
		}
		if err != nil {
			return err
		}
		if !sameAgentVersion(preparation.detail, current) {
			return q.finishPage(ctx, tx, claim, "conflict", "document-version", 0)
		}
		if sameMarkdownBody(body, current.Published.Body) {
			return q.finishPage(ctx, tx, claim, "unchanged", "", current.Version)
		}
		version, err := q.saveAgentDocument(ctx, tx, claim, preparation.actor, current, body)
		if errors.Is(err, errDocumentMarkdown) || errors.Is(err, errDocumentImage) || errors.Is(err, errDocumentLink) ||
			errors.Is(err, errDocumentRefs) || errors.Is(err, errDocumentTaskMention) || errors.Is(err, errDocumentPersonMention) || errors.Is(err, errCollaborationUpdate) {
			return q.finishPage(ctx, tx, claim, "failed", "invalid-edit", 0)
		}
		if err != nil {
			return err
		}
		return q.finishPage(ctx, tx, claim, "saved", "", version)
	})
}

func sameAgentVersion(before, current documentDetail) bool {
	return current.Generation == before.Generation && current.Version == before.Version && current.SyncRevision == before.SyncRevision
}

func (q *agentQueue) saveAgentDocument(ctx context.Context, tx pgx.Tx, claim agentClaim, actor int64, current documentDetail, body json.RawMessage) (int64, error) {
	version := current.Version + 1
	if current.Mode == collaborativeDocument {
		state := collaborationState{Version: current.Version, Generation: current.Generation, Revision: current.SyncRevision}
		if err := q.editSharedMarkdown(ctx, tx, actor, claim.space, claim.document, body, &state); err != nil {
			return 0, err
		}
		version = state.Version
	} else {
		refs, err := referencesInDocument(body)
		if err != nil {
			return 0, err
		}
		if err := validateDocumentImages(ctx, tx, actor, claim.space, claim.document, refs.Images); err != nil {
			return 0, err
		}
		if err := validateLinkTargets(ctx, tx, actor, claim.document, current.Version, refs.Mentions); err != nil {
			return 0, err
		}
		if err := validateDocumentPeople(ctx, tx, claim.space, claim.document, current.Version, refs.PersonMentions, nil, true); err != nil {
			return 0, err
		}
		if err := validateDocumentTasks(ctx, tx, actor, claim.document, current.Version, refs.TaskMentions, nil, true); err != nil {
			return 0, err
		}
		next := documentDetail{ID: claim.document, Version: version,
			Published: &documentContent{Title: current.Published.Title, Body: body}}
		if err := setDocumentPublication(ctx, tx, &next, actor, refs, nil); err != nil {
			return 0, err
		}
	}
	if version == current.Version {
		return 0, errors.New("agent save did not create a document version")
	}
	if _, err := tx.Exec(ctx, "UPDATE phara_document_versions SET agent_job_id=$3 WHERE document_id=$1 AND version=$2",
		claim.document, version, claim.job); err != nil {
		return 0, err
	}
	return version, q.auditAgentDocument(ctx, tx, claim.job, actor, claim.space, claim.document, "document.agent.save")
}

func (q *agentQueue) auditAgentDocument(ctx context.Context, tx pgx.Tx, job, actor, space, document int64, action string) error {
	return recordAudit(ctx, tx, q.now(), auditEvent{actor: actor, space: space, object: document, related: job,
		kind: "document", action: action, origin: "agent"})
}

func (q *agentQueue) finishPage(ctx context.Context, tx pgx.Tx, claim agentClaim, status, reason string, version int64) error {
	if _, err := tx.Exec(ctx, `UPDATE phara_agent_pages SET status=$3,reason=NULLIF($4,''),version=NULLIF($5::bigint,0)
		WHERE job_id=$1 AND target_key=$2`, claim.job, claim.targetKey(), status, reason, version); err != nil {
		return err
	}
	if status == "saved" {
		if err := releaseAgentDependents(ctx, tx, claim); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `UPDATE phara_agent_jobs SET completed_at=$2 WHERE id=$1
		AND NOT EXISTS (SELECT 1 FROM phara_agent_pages WHERE job_id=$1 AND status IN ('queued','preparing','sent'))`, claim.job, q.now())
	return err
}
