package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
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
			Documents         agentIDs `json:"documents"`
			Tasks             agentIDs `json:"tasks,omitempty"`
			Sources           agentIDs `json:"sources,omitempty"`
			AttachmentSources agentIDs `json:"attachmentSources,omitempty"`
			AttachmentInputs  agentIDs `json:"attachmentInputs,omitempty"`
			CreateIn          int64    `json:"createTasksIn,omitempty"`
			SourceDoc         int64    `json:"sourceDoc,omitempty"`
			After             []string `json:"after,omitempty"`
			Instruction       string   `json:"instruction"`
			RequestKey        string   `json:"requestKey,omitempty"`
		}
		f := flags("agent run")
		f.Var(&input.Documents, "doc", "")
		f.Var(&input.Tasks, "task", "")
		f.Var(&input.Sources, "source", "")
		f.Var(&input.AttachmentSources, "attachment-source", "")
		f.Var(&input.AttachmentInputs, "attachment-input", "")
		f.Int64Var(&input.CreateIn, "create-tasks-in", 0, "")
		f.Int64Var(&input.SourceDoc, "source-doc", 0, "")
		f.Func("after", "", func(condition string) error {
			input.After = append(input.After, condition)
			return nil
		})
		f.StringVar(&input.Instruction, "instruction", "", "")
		f.StringVar(&input.RequestKey, "key", "", "")
		if err := f.Parse(args[1:]); err != nil || f.NArg() != 0 || (len(input.Documents)+len(input.Tasks) == 0 && input.CreateIn == 0) || input.Instruction == "" {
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
	case "status", "cancel", "retry", "resolve":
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
		case "resolve":
			f := flags("agent resolve")
			item := f.String("item", "", "")
			file := f.String("file", "", "")
			if err := f.Parse(args[2:]); err != nil || f.NArg() != 0 || *item == "" {
				return usageError
			}
			body, err = taskJSONFile(*file)
			if err != nil {
				return err
			}
			path, method, contentType = path+"/creation/items/"+url.PathEscape(*item), http.MethodPost, "application/json"
		case "retry":
			f := flags("agent retry")
			document := f.Int64("doc", 0, "")
			task := f.Int64("task", 0, "")
			create := f.Bool("create", false, "")
			if err := f.Parse(args[2:]); err != nil || f.NArg() != 0 || *document < 0 || *task < 0 {
				return usageError
			}
			if (*create && (*document != 0 || *task != 0)) || (!*create && (*document > 0) == (*task > 0)) {
				return usageError
			}
			if *create {
				path += "/creation/retry"
			} else if *task > 0 {
				path = fmt.Sprintf("%s/tasks/%d/retry", path, *task)
			} else {
				path = fmt.Sprintf("%s/pages/%d/retry", path, *document)
			}
			method = http.MethodPost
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
