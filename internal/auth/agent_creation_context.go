package auth

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

type agentCreatedCard struct {
	ItemID  string `json:"itemId"`
	ID      int64  `json:"id"`
	Number  int64  `json:"number"`
	Title   string `json:"title"`
	Kind    string `json:"kind"`
	Outcome string `json:"outcome"`
}

func agentCreationSpace(ctx context.Context, tx pgx.Tx, claim agentClaim) (int64, error) {
	var space int64
	err := tx.QueryRow(ctx, `SELECT p.space_id FROM phara_agent_prerequisites r
		JOIN phara_agent_pages p ON p.job_id=r.job_id AND p.target_key=r.prerequisite_key
		WHERE r.job_id=$1 AND r.dependent_key=$2 AND p.target_key=0 AND p.status='saved'`,
		claim.job, claim.targetKey()).Scan(&space)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return space, err
}

// The caller holds the space policy lock through dispatch.
func (q *agentQueue) agentCreationContext(ctx context.Context, tx pgx.Tx, job, actor, space int64, allowed bool,
	skipped *[]skippedAgentMaterial) ([]agentCreatedCard, error) {
	if space == 0 {
		return nil, nil
	}
	if _, err := libraryRole(ctx, tx, actor, space); errors.Is(err, pgx.ErrNoRows) {
		*skipped = append(*skipped, skippedAgentMaterial{Reason: "creation-context-unavailable"})
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if !allowed {
		*skipped = append(*skipped, skippedAgentMaterial{Reason: "creation-context-transfer"})
		return nil, nil
	}
	return q.readAgentCreatedCards(ctx, tx, job, actor, space)
}

func (q *agentQueue) readAgentCreatedCards(ctx context.Context, tx pgx.Tx, job, actor, space int64) ([]agentCreatedCard, error) {
	rows, err := tx.Query(ctx, `SELECT i.item_id,t.id,t.number,t.title,t.kind,i.status
		FROM phara_agent_creation_items i JOIN phara_tasks t ON t.id=i.task_id
		WHERE i.job_id=$1 AND i.status IN ('created','used') AND t.space_id=$2
		ORDER BY i.item_id FOR SHARE OF t`, job, space)
	if err != nil {
		return nil, err
	}
	cards, err := pgx.CollectRows(rows, pgx.RowToStructByPos[agentCreatedCard])
	if err != nil {
		return nil, err
	}
	for _, card := range cards {
		claim := agentClaim{job: job, space: space, task: card.ID}
		if err := q.auditAgentTask(ctx, tx, claim, actor, "task.agent.read"); err != nil {
			return nil, err
		}
	}
	return cards, nil
}
