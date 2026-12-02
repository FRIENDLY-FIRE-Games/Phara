package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	previewProvider = "preview"
	openAIProvider  = "openai"
	agentRetention  = 30 * 24 * time.Hour
	maxAgentPages   = 20
)

var (
	errAgentInput    = errors.New("agent input is invalid")
	errAgentTarget   = errors.New("agent target is unavailable")
	errAgentState    = errors.New("agent action is unavailable in this state")
	errAgentKey      = errors.New("agent request key has another payload")
	errAgentDisabled = errors.New("agent provider is disabled")
	errAgentPolicy   = errors.New("OpenAI transfer is not permitted")
	agentKeyPattern  = regexp.MustCompile(`^[A-Za-z0-9._~-]{1,100}$`)
)

type agentQueue struct {
	*Service
	provider agentProvider
	openAI   *openAIClient
	images   string
	activeMu sync.Mutex
	active   map[agentClaim]context.CancelFunc
}

type agentInput struct {
	Documents   []int64 `json:"documents"`
	Sources     []int64 `json:"sources,omitempty"`
	Instruction string  `json:"instruction"`
	RequestKey  string  `json:"requestKey,omitempty"`
}

type agentJob struct {
	ID          int64       `json:"id"`
	ActorID     int64       `json:"actorId"`
	Provider    string      `json:"provider"`
	Instruction *string     `json:"instruction,omitempty"`
	CreatedAt   time.Time   `json:"createdAt"`
	CompletedAt *time.Time  `json:"completedAt,omitempty"`
	CanceledAt  *time.Time  `json:"canceledAt,omitempty"`
	CanControl  bool        `json:"canControl"`
	Pages       []agentPage `json:"pages,omitempty"`
}

type agentPage struct {
	DocumentID int64           `json:"documentId"`
	SpaceID    int64           `json:"spaceId"`
	Status     string          `json:"status"`
	Attempt    int             `json:"attempt"`
	Version    *int64          `json:"version,omitempty"`
	Reason     *string         `json:"reason,omitempty"`
	Skipped    json.RawMessage `json:"skipped,omitempty"`
}

func (s *Service) RegisterAgent(ctx context.Context, mux *http.ServeMux, address string, preview bool, openAIKey, images string) error {
	queue := &agentQueue{Service: s, images: images}
	if preview && openAIKey != "" {
		return errors.New("PHARA_AGENT_PREVIEW and PHARA_OPENAI_API_KEY cannot be used together")
	}
	if preview {
		origin, err := url.Parse(s.origin)
		host, _, listenErr := net.SplitHostPort(address)
		if err != nil || listenErr != nil || !loopbackHost(origin.Hostname()) || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
			return errors.New("PHARA_AGENT_PREVIEW requires a loopback origin and listen address")
		}
		queue.provider = previewAgent
	}
	if openAIKey != "" {
		if strings.ContainsAny(openAIKey, " \t\r\n") {
			return errors.New("invalid PHARA_OPENAI_API_KEY")
		}
		queue.openAI = newOpenAIClient(openAIKey)
	}
	queue.registerOpenAIPolicy(mux)
	for _, prefix := range []string{"/api/agent/jobs", "/api/v1/agent/jobs"} {
		secure := func(fn http.HandlerFunc) http.HandlerFunc { return fn }
		if prefix == "/api/agent/jobs" {
			secure = s.sameOrigin
		}
		mux.HandleFunc("GET "+prefix, queue.list)
		mux.HandleFunc("POST "+prefix, secure(queue.create))
		mux.HandleFunc("GET "+prefix+"/{job}", queue.get)
		mux.HandleFunc("POST "+prefix+"/{job}/cancel", secure(queue.change(false)))
		mux.HandleFunc("POST "+prefix+"/{job}/pages/{document}/retry", secure(queue.change(true)))
	}
	go queue.run(ctx)
	return nil
}

func (q *agentQueue) providerName() string {
	if q.openAI != nil {
		return openAIProvider
	}
	if q.provider != nil {
		return previewProvider
	}
	return ""
}

func (q *agentQueue) withActor(r *http.Request, operation func(pgx.Tx, browserSession) error) error {
	ctx := r.Context()
	if strings.HasPrefix(r.URL.Path, "/api/v1/") {
		return q.withCLI(r, func(tx pgx.Tx, id int64) error {
			digest, _ := cliBearer(r)
			actor := browserSession{ID: id}
			if err := tx.QueryRow(ctx, `SELECT c.mfa_verified,a.is_first_admin AND c.mfa_verified
				FROM phara_cli_connections c JOIN phara_accounts a ON a.id=c.account_id
				WHERE c.token_hash=$1`, digest).Scan(&actor.MFA, &actor.Admin); err != nil {
				return err
			}
			return operation(tx, actor)
		})
	}
	if q.cookieToken(r, "phara_session") == "" {
		return errAgentSession
	}
	return pgx.BeginFunc(ctx, q.db, func(tx pgx.Tx) error {
		actor, err := q.querySession(r, tx)
		if errors.Is(err, pgx.ErrNoRows) {
			return errAgentSession
		}
		if err != nil {
			return err
		}
		return operation(tx, actor)
	})
}

var errAgentSession = errors.New("agent session required")

func agentError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errAgentSession):
		respond(w, http.StatusUnauthorized, map[string]string{"error": "session"})
	case errors.Is(err, pgx.ErrNoRows):
		respond(w, http.StatusNotFound, map[string]string{"error": "not-found"})
	case errors.Is(err, errAgentInput):
		invalidLibraryInput(w, "agent-input")
	case errors.Is(err, errAgentTarget):
		respond(w, http.StatusForbidden, map[string]string{"error": "agent-target"})
	case errors.Is(err, errAgentKey):
		respond(w, http.StatusConflict, map[string]string{"error": "agent-key"})
	case errors.Is(err, errAgentState):
		respond(w, http.StatusConflict, map[string]string{"error": "agent-state"})
	case errors.Is(err, errAgentDisabled):
		respond(w, http.StatusServiceUnavailable, map[string]string{"error": "agent-disabled"})
	case errors.Is(err, errAgentPolicy):
		respond(w, http.StatusConflict, map[string]string{"error": "agent-policy"})
	default:
		cliError(w, err)
	}
}

func normalizeAgentInput(input *agentInput) bool {
	input.Instruction = strings.TrimSpace(input.Instruction)
	if input.Instruction == "" || len(input.Instruction) > 4000 || strings.ContainsRune(input.Instruction, 0) ||
		len(input.Documents) == 0 || len(input.Documents) > maxAgentPages || len(input.Sources) > maxAgentPages {
		return false
	}
	for _, ids := range [][]int64{input.Documents, input.Sources} {
		slices.Sort(ids)
		for i, id := range ids {
			if id < 1 || (i > 0 && ids[i-1] == id) {
				return false
			}
		}
	}
	if len(input.Sources) == 0 {
		input.Sources = []int64{}
	}
	return true
}

func (q *agentQueue) create(w http.ResponseWriter, r *http.Request) {
	var input agentInput
	var id int64
	ctx := r.Context()
	err := q.withActor(r, func(tx pgx.Tx, actor browserSession) error {
		if !readJSON(w, r, &input, 32<<10) {
			return errCLIResponse
		}
		key := r.Header.Get("Idempotency-Key")
		if key == "" {
			key = input.RequestKey
		} else if input.RequestKey != "" && key != input.RequestKey {
			return errAgentInput
		}
		input.RequestKey = ""
		if !normalizeAgentInput(&input) || (key != "" && !agentKeyPattern.MatchString(key)) {
			return errAgentInput
		}
		provider := q.providerName()
		if provider == "" {
			return errAgentDisabled
		}
		data, _ := json.Marshal(input)
		fingerprint := sha256.Sum256(data)
		now := q.now()
		err := tx.QueryRow(ctx, `INSERT INTO phara_agent_jobs
			(actor_id,provider,instruction,source_ids,request_key,fingerprint,created_at)
			VALUES ($1,$2,$3,$4,NULLIF($5,''),$6,$7)
			ON CONFLICT (actor_id,request_key) DO NOTHING RETURNING id`,
			actor.ID, provider, input.Instruction, input.Sources, key, fingerprint[:], now).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			var previous []byte
			if err := tx.QueryRow(ctx, `SELECT id,fingerprint FROM phara_agent_jobs WHERE actor_id=$1 AND request_key=$2
				AND (completed_at IS NULL OR completed_at>$3)`, actor.ID, key, now.Add(-agentRetention)).Scan(&id, &previous); err != nil {
				return err
			}
			if !bytes.Equal(previous, fingerprint[:]) {
				return errAgentKey
			}
			return nil
		}
		if err != nil {
			return err
		}
		created, err := tx.Exec(ctx, `INSERT INTO phara_agent_pages (job_id,document_id,space_id,available_at)
			SELECT $1,d.id,d.space_id,$4 FROM phara_documents d JOIN phara_space_member_access a ON a.space_id=d.space_id
			WHERE d.id=ANY($2) AND d.version>0 AND a.account_id=$3 AND a.role='editor'`, id, input.Documents, actor.ID, now)
		if err != nil {
			return err
		}
		if created.RowsAffected() != int64(len(input.Documents)) {
			return errAgentTarget
		}
		if provider == openAIProvider {
			var allowed bool
			err := tx.QueryRow(ctx, `SELECT policy.enabled AND NOT EXISTS (
				SELECT 1 FROM phara_agent_pages p JOIN phara_spaces s ON s.id=p.space_id
				WHERE p.job_id=$1 AND NOT COALESCE(s.openai_model=ANY(policy.models),false))
				FROM phara_openai_policy policy`, id).Scan(&allowed)
			if err != nil {
				return err
			}
			if !allowed {
				return errAgentPolicy
			}
		}
		return recordAudit(ctx, tx, now, auditEvent{actor: actor.ID, object: id, kind: "job", action: "agent.create", origin: agentClientOrigin(r)})
	})
	if errors.Is(err, errCLIResponse) {
		return
	}
	if err != nil {
		agentError(w, err)
		return
	}
	respond(w, http.StatusAccepted, map[string]int64{"id": id})
}

const agentJobFields = `j.id,j.actor_id,j.provider,CASE WHEN $2 OR j.actor_id=$1 THEN j.instruction END,
	j.created_at,CASE WHEN $2 OR j.actor_id=$1 THEN j.completed_at END,
	CASE WHEN $2 OR j.actor_id=$1 THEN j.canceled_at END,j.actor_id=$1`

const agentJobVisible = `($2 OR j.actor_id=$1 OR ($3 AND EXISTS (
	SELECT 1 FROM phara_agent_pages p JOIN phara_spaces s ON s.id=p.space_id WHERE p.job_id=j.id AND s.owner_id=$1)))`

func (q *agentQueue) list(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var result []agentJob
	provider := q.providerName()
	available := provider != ""
	err := q.withActor(r, func(tx pgx.Tx, actor browserSession) error {
		if provider == openAIProvider {
			if err := tx.QueryRow(ctx, "SELECT enabled AND cardinality(models)>0 FROM phara_openai_policy").Scan(&available); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, `SELECT `+agentJobFields+` FROM phara_agent_jobs j
			WHERE `+agentJobVisible+` AND (j.completed_at IS NULL OR j.completed_at>$4) ORDER BY j.id DESC LIMIT 50`,
			actor.ID, actor.Admin, actor.MFA, q.now().Add(-agentRetention))
		if err != nil {
			return err
		}
		for rows.Next() {
			var job agentJob
			if err := scanAgentJob(rows, &job); err != nil {
				rows.Close()
				return err
			}
			result = append(result, job)
		}
		rows.Close()
		return rows.Err()
	})
	if err != nil {
		agentError(w, err)
		return
	}
	if result == nil {
		result = []agentJob{}
	}
	respond(w, http.StatusOK, struct {
		Available bool       `json:"available"`
		Provider  string     `json:"provider,omitempty"`
		Jobs      []agentJob `json:"jobs"`
	}{available, provider, result})
}

func scanAgentJob(row pgx.Row, job *agentJob) error {
	return row.Scan(&job.ID, &job.ActorID, &job.Provider, &job.Instruction, &job.CreatedAt, &job.CompletedAt, &job.CanceledAt, &job.CanControl)
}

func (q *agentQueue) get(w http.ResponseWriter, r *http.Request) {
	id, err := positiveID(r.PathValue("job"))
	if err != nil {
		agentError(w, err)
		return
	}
	ctx := r.Context()
	var job agentJob
	err = q.withActor(r, func(tx pgx.Tx, actor browserSession) error {
		if err := scanAgentJob(tx.QueryRow(ctx, `SELECT `+agentJobFields+` FROM phara_agent_jobs j
			WHERE `+agentJobVisible+` AND (j.completed_at IS NULL OR j.completed_at>$4) AND j.id=$5`,
			actor.ID, actor.Admin, actor.MFA, q.now().Add(-agentRetention), id), &job); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT p.document_id,p.space_id,p.status,p.attempt,p.version,p.reason,
			CASE WHEN $2 OR $4 THEN p.skipped ELSE '[]' END
			FROM phara_agent_pages p JOIN phara_spaces s ON s.id=p.space_id
			WHERE p.job_id=$5 AND ($2 OR ($3 AND s.owner_id=$1) OR ($4 AND EXISTS (
				SELECT 1 FROM phara_space_member_access a WHERE a.space_id=p.space_id AND a.account_id=$1)))
			ORDER BY p.document_id`, actor.ID, actor.Admin, actor.MFA, job.CanControl, id)
		if err != nil {
			return err
		}
		job.Pages, err = pgx.CollectRows(rows, pgx.RowToStructByPos[agentPage])
		return err
	})
	if err != nil {
		agentError(w, err)
		return
	}
	respond(w, http.StatusOK, job)
}

func (q *agentQueue) change(retry bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := positiveID(r.PathValue("job"))
		if err != nil {
			agentError(w, err)
			return
		}
		var document int64
		if retry {
			document, err = positiveID(r.PathValue("document"))
			if err != nil {
				agentError(w, err)
				return
			}
		}
		ctx := r.Context()
		err = q.withActor(r, func(tx pgx.Tx, actor browserSession) error {
			now := q.now()
			var canceled *time.Time
			var provider string
			if err := tx.QueryRow(ctx, `SELECT canceled_at,provider FROM phara_agent_jobs WHERE id=$1 AND actor_id=$2
				AND (completed_at IS NULL OR completed_at>$3) FOR UPDATE`, id, actor.ID, now.Add(-agentRetention)).Scan(&canceled, &provider); err != nil {
				return err
			}
			event := auditEvent{actor: actor.ID, object: id, kind: "job", origin: agentClientOrigin(r)}
			if retry {
				if q.providerName() != provider {
					return errAgentDisabled
				}
				if canceled != nil {
					return errAgentState
				}
				var space int64
				err := tx.QueryRow(ctx, `UPDATE phara_agent_pages SET status='queued',attempt=attempt+1,
					automatic_retry=false,available_at=$3,version=NULL,reason=NULL,skipped='[]'
					WHERE job_id=$1 AND document_id=$2 AND status IN ('conflict','failed','interrupted')
					AND EXISTS (SELECT 1 FROM phara_space_member_access a WHERE a.space_id=phara_agent_pages.space_id
						AND a.account_id=$4 AND a.role='editor') RETURNING space_id`, id, document, now, actor.ID).Scan(&space)
				if errors.Is(err, pgx.ErrNoRows) {
					return errAgentState
				}
				if err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, "UPDATE phara_agent_jobs SET completed_at=NULL WHERE id=$1", id); err != nil {
					return err
				}
				event.action, event.space, event.related = "agent.retry", space, document
				return recordAudit(ctx, tx, now, event)
			}
			if canceled != nil {
				return nil
			}
			rows, err := tx.Exec(ctx, `UPDATE phara_agent_pages SET status='canceled',reason=NULL
				WHERE job_id=$1 AND status IN ('queued','preparing','sent')`, id)
			if err != nil {
				return err
			}
			if rows.RowsAffected() == 0 {
				return errAgentState
			}
			if _, err := tx.Exec(ctx, "UPDATE phara_agent_jobs SET canceled_at=$2,completed_at=$2 WHERE id=$1", id, now); err != nil {
				return err
			}
			event.action = "agent.cancel"
			return recordAudit(ctx, tx, now, event)
		})
		if err != nil {
			agentError(w, err)
			return
		}
		if !retry {
			q.cancelRunning(id)
		}
		respond(w, http.StatusOK, map[string]int64{"id": id})
	}
}

func agentClientOrigin(r *http.Request) string {
	if strings.HasPrefix(r.URL.Path, "/api/v1/") {
		return "cli"
	}
	return "web"
}
