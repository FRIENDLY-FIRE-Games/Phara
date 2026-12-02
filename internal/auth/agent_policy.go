package auth

import (
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

var openAIModelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

type openAIPolicy struct {
	Configured  bool     `json:"configured"`
	Enabled     bool     `json:"enabled"`
	Models      []string `json:"models"`
	ImageModels []string `json:"imageModels"`
}

func (q *agentQueue) registerOpenAIPolicy(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/agent/openai", q.serverOpenAIPolicy)
	mux.HandleFunc("PUT /api/agent/openai", q.sameOrigin(q.serverOpenAIPolicy))
	mux.HandleFunc("GET /api/spaces/{space}/agent/openai", q.spaceOpenAIPolicy)
	mux.HandleFunc("PUT /api/spaces/{space}/agent/openai", q.sameOrigin(q.spaceOpenAIPolicy))
}

func (q *agentQueue) serverOpenAIPolicy(w http.ResponseWriter, r *http.Request) {
	account, ok := q.requireAccount(w, r)
	if !ok {
		return
	}
	if !account.Admin {
		forbiddenAdmin(w)
		return
	}
	ctx := r.Context()
	policy := openAIPolicy{Configured: q.openAI != nil}
	if r.Method == http.MethodGet {
		if err := q.db.QueryRow(ctx, "SELECT enabled,models,image_models FROM phara_openai_policy").Scan(&policy.Enabled, &policy.Models, &policy.ImageModels); err != nil {
			internalError(w, err)
			return
		}
		respond(w, http.StatusOK, policy)
		return
	}
	var input struct {
		Enabled     *bool
		Models      []string
		ImageModels []string
	}
	if !readRequest(w, r, &input) {
		return
	}
	models, validModels := normalizeOpenAIModels(input.Models)
	imageModels, validImages := normalizeOpenAIModels(input.ImageModels)
	if input.Enabled == nil || !validModels || !validImages || (*input.Enabled && len(models) == 0) ||
		slices.ContainsFunc(imageModels, func(model string) bool { return !slices.Contains(models, model) }) {
		invalidLibraryInput(w, "agent-model")
		return
	}
	err := pgx.BeginFunc(ctx, q.db, func(tx pgx.Tx) error {
		changed, err := tx.Exec(ctx, `UPDATE phara_openai_policy SET enabled=$1,models=$2,image_models=$3
			WHERE enabled IS DISTINCT FROM $1 OR models IS DISTINCT FROM $2 OR image_models IS DISTINCT FROM $3`, *input.Enabled, models, imageModels)
		if err != nil || changed.RowsAffected() == 0 {
			return err
		}
		return recordAudit(ctx, tx, q.now(), auditEvent{actor: account.ID, action: "agent.openai.policy", origin: "web"})
	})
	if err != nil {
		internalError(w, err)
		return
	}
	policy.Enabled, policy.Models, policy.ImageModels = *input.Enabled, models, imageModels
	respond(w, http.StatusOK, policy)
}

func normalizeOpenAIModels(input []string) ([]string, bool) {
	models := make([]string, 0, len(input))
	for _, model := range input {
		model = strings.TrimSpace(model)
		if !openAIModelID.MatchString(model) {
			return nil, false
		}
		models = append(models, model)
	}
	slices.Sort(models)
	models = slices.Compact(models)
	return models, len(models) <= 50
}

func (q *agentQueue) spaceOpenAIPolicy(w http.ResponseWriter, r *http.Request) {
	account, ok := q.requireAccount(w, r)
	if !ok {
		return
	}
	space, err := positiveID(r.PathValue("space"))
	if err != nil || !account.MFA {
		agentError(w, pgx.ErrNoRows)
		return
	}
	var input struct{ Model *string }
	update := r.Method == http.MethodPut
	if update {
		if !readRequest(w, r, &input) {
			return
		}
		if input.Model == nil || (*input.Model != "" && !openAIModelID.MatchString(*input.Model)) {
			invalidLibraryInput(w, "agent-model")
			return
		}
	}
	result := struct {
		openAIPolicy
		Model *string `json:"model,omitempty"`
	}{openAIPolicy: openAIPolicy{Configured: q.openAI != nil}}
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, q.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT enabled,models,image_models FROM phara_openai_policy FOR SHARE").Scan(&result.Enabled, &result.Models, &result.ImageModels); err != nil {
			return err
		}
		query := "SELECT openai_model FROM phara_spaces WHERE id=$1 AND owner_id=$2 FOR SHARE"
		if update {
			query = "SELECT openai_model FROM phara_spaces WHERE id=$1 AND owner_id=$2 FOR UPDATE"
		}
		if err := tx.QueryRow(ctx, query, space, account.ID).Scan(&result.Model); err != nil || !update {
			return err
		}
		model := *input.Model
		if model != "" && (!result.Enabled || !slices.Contains(result.Models, model)) {
			return errAgentPolicy
		}
		changed, err := tx.Exec(ctx, `UPDATE phara_spaces SET openai_model=NULLIF($2,'')
			WHERE id=$1 AND openai_model IS DISTINCT FROM NULLIF($2,'')`, space, model)
		if err != nil {
			return err
		}
		result.Model = nil
		if model != "" {
			result.Model = &model
		}
		if changed.RowsAffected() != 0 {
			return recordAudit(ctx, tx, q.now(), auditEvent{actor: account.ID, space: space, object: space,
				kind: "space", action: "space.openai.policy", origin: "web"})
		}
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, errAgentPolicy) {
		agentError(w, err)
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}
