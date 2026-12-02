package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
)

type agentIDs []int64

func (ids *agentIDs) String() string { return fmt.Sprint([]int64(*ids)) }

func (ids *agentIDs) Set(value string) error {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id < 1 {
		return errors.New("ожидается положительный номер документа")
	}
	*ids = append(*ids, id)
	return nil
}

func (c *client) agent(ctx context.Context, args []string) error {
	usageError := fail("usage", "Проверьте параметры команды agent в phara help.", 2)
	if len(args) == 0 {
		return usageError
	}
	path, method, contentType := "/api/v1/agent/jobs", http.MethodGet, ""
	var body []byte
	switch args[0] {
	case "run":
		var input struct {
			Documents   agentIDs `json:"documents"`
			Sources     agentIDs `json:"sources,omitempty"`
			Instruction string   `json:"instruction"`
			RequestKey  string   `json:"requestKey,omitempty"`
		}
		f := flags("agent run")
		f.Var(&input.Documents, "doc", "")
		f.Var(&input.Sources, "source", "")
		f.StringVar(&input.Instruction, "instruction", "", "")
		f.StringVar(&input.RequestKey, "key", "", "")
		if err := f.Parse(args[1:]); err != nil || f.NArg() != 0 || len(input.Documents) == 0 || input.Instruction == "" {
			return usageError
		}
		body, _ = json.Marshal(input)
		method, contentType = http.MethodPost, "application/json"
	case "list":
		f := flags("agent list")
		f.Bool("json", true, "")
		if err := f.Parse(args[1:]); err != nil || f.NArg() != 0 {
			return usageError
		}
	case "status", "cancel", "retry":
		if len(args) < 2 {
			return usageError
		}
		id, err := strconv.ParseInt(args[1], 10, 64)
		if err != nil || id < 1 {
			return usageError
		}
		path += "/" + strconv.FormatInt(id, 10)
		switch args[0] {
		case "status":
			f := flags("agent status")
			f.Bool("json", true, "")
			if err := f.Parse(args[2:]); err != nil || f.NArg() != 0 {
				return usageError
			}
		case "cancel":
			if len(args) != 2 {
				return usageError
			}
			path, method = path+"/cancel", http.MethodPost
		case "retry":
			f := flags("agent retry")
			document := f.Int64("doc", 0, "")
			if err := f.Parse(args[2:]); err != nil || f.NArg() != 0 || *document < 1 {
				return usageError
			}
			path, method = fmt.Sprintf("%s/pages/%d/retry", path, *document), http.MethodPost
		}
	default:
		return usageError
	}
	var result json.RawMessage
	if err := c.call(ctx, method, path, contentType, "", body, &result); err != nil {
		var diagnostic *failure
		if errors.As(err, &diagnostic) && diagnostic.Code == "not-found" {
			diagnostic.Message = "Поручение недоступно или уже удалено."
		}
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}
