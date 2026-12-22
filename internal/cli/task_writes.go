package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
)

func (c *client) taskCreate(ctx context.Context, args []string) error {
	f := flags("task create")
	spaceID := f.Int64("space", 0, "")
	file := f.String("file", "", "")
	key := f.String("key", "", "")
	if err := f.Parse(args); err != nil || f.NArg() != 0 || *spaceID < 1 {
		return fail("usage", "Укажите положительный идентификатор пространства в --space и JSON в --file.", 2)
	}
	body, err := taskJSONFile(*file)
	if err != nil {
		return err
	}
	headers := make(http.Header)
	if *key != "" {
		headers.Set("Idempotency-Key", *key)
	}
	return c.sendTaskWrite(ctx, http.MethodPost, fmt.Sprintf("/api/v1/spaces/%d/tasks", *spaceID), body, headers, *key != "")
}

func (c *client) taskWrite(ctx context.Context, action, input string, args []string) error {
	id, err := strconv.ParseInt(input, 10, 64)
	if err != nil || id < 1 {
		return fail("usage", "Идентификатор карточки должен быть положительным числом.", 2)
	}
	f := flags("task " + action)
	version := f.Int64("version", 0, "")
	base := "/api/v1/tasks/" + strconv.FormatInt(id, 10)
	method, path := http.MethodPost, base
	var body any
	switch action {
	case "update":
		file := f.String("file", "", "")
		if err := f.Parse(args); err != nil || f.NArg() != 0 || *version < 1 {
			return fail("usage", "Для task update укажите --version и --file.", 2)
		}
		raw, err := taskJSONFile(*file)
		if err != nil {
			return err
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
			return fail("file", "Файл правки должен содержать объект JSON.", 2)
		}
		for name := range fields {
			if strings.EqualFold(name, "version") {
				return fail("usage", "В task update передайте версию через --version.", 2)
			}
		}
		fields["version"] = json.RawMessage(strconv.FormatInt(*version, 10))
		method, body = http.MethodPatch, fields
	case "transition":
		status := f.Int64("to", 0, "")
		if err := f.Parse(args); err != nil || f.NArg() != 0 || *version < 1 || *status < 1 {
			return fail("usage", "Для task transition укажите --version и --to.", 2)
		}
		path += "/transitions"
		body = map[string]int64{"version": *version, "statusId": *status}
	case "link", "unlink":
		targets := []struct {
			kind string
			id   *int64
		}{
			{"document", f.Int64("document", 0, "")}, {"parent", f.Int64("parent", 0, "")},
			{"blocks", f.Int64("blocks", 0, "")}, {"blockedBy", f.Int64("blocked-by", 0, "")},
		}
		if err := f.Parse(args); err != nil || f.NArg() != 0 || *version < 1 {
			return fail("usage", "Для связи укажите --version и одну цель.", 2)
		}
		var id int64
		var kind string
		for _, target := range targets {
			if *target.id < 0 || (id != 0 && *target.id != 0) {
				return fail("usage", "Укажите ровно одну цель связи с положительным ID.", 2)
			}
			if *target.id != 0 {
				id, kind = *target.id, target.kind
			}
		}
		if id == 0 {
			return fail("usage", "Укажите --document, --parent, --blocks или --blocked-by.", 2)
		}
		path += "/links"
		body = map[string]any{"version": *version, "kind": kind, "targetId": id, "linked": action == "link"}
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return c.sendTaskWrite(ctx, method, path, encoded, nil, false)
}

func taskJSONFile(path string) ([]byte, error) {
	if path == "" {
		return nil, fail("usage", "Укажите --file PATH или --file -.", 2)
	}
	var source io.Reader = os.Stdin
	if path != "-" {
		file, err := os.Open(path)
		if err != nil {
			return nil, fail("file", "Не удалось открыть файл JSON.", 2)
		}
		defer file.Close()
		source = file
	}
	const limit = 256 << 10
	body, err := io.ReadAll(io.LimitReader(source, limit+1))
	if err != nil || len(body) > limit {
		return nil, fail("file", "Не удалось прочитать файл JSON размером до 256 КБ.", 2)
	}
	body = bytes.TrimPrefix(body, []byte{0xef, 0xbb, 0xbf})
	if !json.Valid(body) {
		return nil, fail("file", "Передайте корректный JSON размером до 256 КБ.", 2)
	}
	return body, nil
}

func (c *client) sendTaskWrite(ctx context.Context, method, path string, body []byte, headers http.Header, retryable bool) error {
	var result json.RawMessage
	err := c.callWithHeaders(ctx, method, path, "application/json", "", body, &result, headers, true)
	if err != nil {
		var failure *failure
		if errors.As(err, &failure) {
			switch failure.Code {
			case "task-version-conflict":
				failure.Message = "Версия карточки изменилась. Перечитайте её через phara task get."
			case "task-request-key-conflict":
				failure.Message = "Этот ключ уже использован для другого запроса создания."
			case "unknown-result":
				failure.Message = "Результат записи неизвестен. Проверьте карточку перед повтором."
				if retryable {
					failure.Message = "Результат создания неизвестен. Повторите тот же запрос с прежним --key."
				}
			}
		}
		return taskReadError(err)
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}
