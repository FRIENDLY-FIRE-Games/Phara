package auth

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

var (
	errAgentCondition = errors.New("agent condition must reference two distinct selected targets")
	errAgentCycle     = errors.New("agent conditions contain a cycle")
)

type agentCondition struct {
	dependent, prerequisite int64
}

func parseAgentConditionTarget(raw string) int64 {
	kind, id, ok := strings.Cut(raw, ":")
	if !ok {
		return 0
	}
	value, err := positiveID(id)
	if err != nil || strconv.FormatInt(value, 10) != id {
		return 0
	}
	switch kind {
	case "doc":
		return value
	case "task":
		return -value
	}
	return 0
}

func validateAgentConditions(input *agentInput) ([]agentCondition, error) {
	if len(input.After) == 0 {
		return nil, nil
	}
	// Reject payloads larger than the number of distinct directed edges.
	count := len(input.Documents) + len(input.Tasks)
	if input.CreateIn != 0 {
		count++
	}
	if len(input.After) > count*(count-1) {
		return nil, errAgentCondition
	}
	targets := make(map[int64]int, count)
	for _, id := range input.Documents {
		targets[id] = 0
	}
	for _, id := range input.Tasks {
		targets[-id] = 0
	}
	if input.CreateIn != 0 {
		targets[0] = 0
	}
	slices.Sort(input.After)
	edges := make([]agentCondition, 0, len(input.After))
	dependents := make(map[int64][]int64)
	for index, raw := range input.After {
		left, right, ok := strings.Cut(raw, "=")
		dependent, prerequisite := parseAgentConditionTarget(left), parseAgentConditionTarget(right)
		if prerequisite == 0 && right != "create:all" {
			return nil, errAgentCondition
		}
		_, hasDependent := targets[dependent]
		_, hasPrerequisite := targets[prerequisite]
		if !ok || dependent == 0 || dependent == prerequisite || !hasDependent || !hasPrerequisite ||
			(index > 0 && raw == input.After[index-1]) {
			return nil, errAgentCondition
		}
		edges = append(edges, agentCondition{dependent, prerequisite})
		targets[dependent]++
		dependents[prerequisite] = append(dependents[prerequisite], dependent)
	}

	ready := make([]int64, 0, count)
	for target, remaining := range targets {
		if remaining == 0 {
			ready = append(ready, target)
		}
	}
	for i := 0; i < len(ready); i++ {
		for _, dependent := range dependents[ready[i]] {
			targets[dependent]--
			if targets[dependent] == 0 {
				ready = append(ready, dependent)
			}
		}
	}
	if len(ready) != count {
		return nil, errAgentCycle
	}
	return edges, nil
}

func saveAgentConditions(ctx context.Context, tx pgx.Tx, jobID int64, conditions []agentCondition) error {
	if len(conditions) == 0 {
		return nil
	}
	targets, prerequisites := make([]int64, 0, len(conditions)), make([]int64, 0, len(conditions))
	for _, edge := range conditions {
		targets = append(targets, edge.dependent)
		prerequisites = append(prerequisites, edge.prerequisite)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO phara_agent_prerequisites (job_id,dependent_key,prerequisite_key)
		SELECT $1,links.dependent,links.prerequisite FROM unnest($2::bigint[],$3::bigint[]) links(dependent,prerequisite)`,
		jobID, targets, prerequisites); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "UPDATE phara_agent_pages SET status='waiting' WHERE job_id=$1 AND target_key=ANY($2)", jobID, targets)
	return err
}

const agentWaitingFor = `CASE WHEN p.status='waiting' THEN (
	SELECT jsonb_agg(CASE WHEN $2 OR ($3 AND ps.owner_id=$1) OR ($4 AND EXISTS (
			SELECT 1 FROM phara_space_member_access a WHERE a.space_id=pr.space_id AND a.account_id=$1
		)) THEN jsonb_strip_nulls(jsonb_build_object('documentId',NULLIF(pr.document_id,0),'taskId',pr.task_id,'creation',CASE WHEN pr.target_key=0 THEN true END,
			'spaceId',pr.space_id,'status',pr.status)) ELSE '{}'::jsonb END ORDER BY pr.target_key)
	FROM phara_agent_prerequisites c
	JOIN phara_agent_pages pr ON pr.job_id=c.job_id AND pr.target_key=c.prerequisite_key
	LEFT JOIN phara_spaces ps ON ps.id=pr.space_id
	WHERE c.job_id=p.job_id AND c.dependent_key=p.target_key AND pr.status<>'saved'
) END`

const agentRetryable = `(p.status IN ('conflict','failed','interrupted') OR (p.status='unchanged' AND EXISTS (
	SELECT 1 FROM phara_agent_prerequisites c
	JOIN phara_agent_pages waiting ON waiting.job_id=c.job_id AND waiting.target_key=c.dependent_key
	WHERE c.job_id=p.job_id AND c.prerequisite_key=p.target_key AND waiting.status='waiting'
)))`

func releaseAgentDependents(ctx context.Context, tx pgx.Tx, claim agentClaim) error {
	// finishPage holds the job lock, so the last successful prerequisite releases each target once.
	_, err := tx.Exec(ctx, `UPDATE phara_agent_pages p SET status='queued'
		WHERE p.job_id=$1 AND p.status='waiting'
		AND EXISTS (SELECT 1 FROM phara_agent_prerequisites c
			WHERE c.job_id=p.job_id AND c.dependent_key=p.target_key AND c.prerequisite_key=$2)
		AND NOT EXISTS (SELECT 1 FROM phara_agent_prerequisites c
			JOIN phara_agent_pages pr ON pr.job_id=c.job_id AND pr.target_key=c.prerequisite_key
			WHERE c.job_id=p.job_id AND c.dependent_key=p.target_key AND pr.status<>'saved')`,
		claim.job, claim.targetKey())
	return err
}
