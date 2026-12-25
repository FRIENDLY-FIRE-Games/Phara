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
	"strings"
	"unicode"
)

func (c *client) task(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return fail("usage", "Укажите запрос для task search или идентификатор для task get.", 2)
	}
	switch args[0] {
	case "people":
		return c.taskPeople(ctx, args[1], args[2:])
	case "search":
		return c.taskSearch(ctx, args[1], args[2:])
	case "get":
		return c.taskGet(ctx, args[1], args[2:])
	case "create":
		return c.taskCreate(ctx, args[1:])
	case "update", "transition", "link", "unlink":
		return c.taskWrite(ctx, args[0], args[1], args[2:])
	default:
		return fail("usage", "Команды задач перечислены в phara help.", 2)
	}
}

func (c *client) taskSearch(ctx context.Context, term string, args []string) error {
	f := flags("task search")
	spaceID := f.Int64("space", 0, "")
	archived := f.Bool("include-archived", false, "")
	completion := f.String("completion", "", "")
	exact := f.Bool("exact", false, "")
	offset := f.Int("offset", 0, "")
	machine := f.Bool("json", false, "")
	if err := f.Parse(args); err != nil || f.NArg() != 0 || *spaceID < 1 || *offset < 0 || strings.TrimSpace(term) == "" ||
		(*completion != "" && *completion != "open" && *completion != "completed") {
		return fail("usage", "Укажите поисковый запрос и положительный идентификатор пространства в --space.", 2)
	}
	query := url.Values{"q": {term}}
	if *archived {
		query.Set("includeArchived", "1")
	}
	if *completion != "" {
		query.Set("completion", *completion)
	}
	if *exact {
		query.Set("exact", "1")
	}
	if *offset != 0 {
		query.Set("offset", strconv.Itoa(*offset))
	}

	var result json.RawMessage
	path := fmt.Sprintf("/api/v1/spaces/%d/tasks?%s", *spaceID, query.Encode())
	if err := c.call(ctx, http.MethodGet, path, "", "", nil, &result); err != nil {
		return taskReadError(err)
	}
	if *machine {
		return json.NewEncoder(os.Stdout).Encode(result)
	}
	var page struct {
		Results []struct {
			TaskID                          int64
			Number, Title, Space, Status    string
			Before, Match, After, FieldName string
			InTitle, Archived               bool
		}
		NextOffset int
	}
	if err := json.Unmarshal(result, &page); err != nil {
		return err
	}
	for _, hit := range page.Results {
		fmt.Fprintf(os.Stdout, "%d\t%s %s · %s · %s%s\n", hit.TaskID, hit.Number, taskOutputText(hit.Title),
			taskOutputText(hit.Space), taskOutputText(hit.Status), taskArchiveLabel(hit.Archived))
		if !hit.InTitle && hit.Match != "" {
			snippet := strings.Join(strings.Fields(hit.Before+hit.Match+hit.After), " ")
			if hit.FieldName != "" {
				snippet = hit.FieldName + " · " + snippet
			}
			fmt.Fprintln(os.Stdout, taskOutputText(snippet))
		}
	}
	if page.NextOffset > 0 {
		fmt.Fprintf(os.Stderr, "Следующая страница — --offset %d\n", page.NextOffset)
	}
	return nil
}

func (c *client) taskGet(ctx context.Context, input string, args []string) error {
	f := flags("task get")
	machine := f.Bool("json", false, "")
	id, err := strconv.ParseInt(input, 10, 64)
	if err != nil || id < 1 {
		return fail("usage", "Идентификатор карточки должен быть положительным числом.", 2)
	}
	if err := f.Parse(args); err != nil || f.NArg() != 0 {
		return fail("usage", "Проверьте параметры phara task get.", 2)
	}
	var result json.RawMessage
	if err := c.call(ctx, http.MethodGet, "/api/v1/tasks/"+strconv.FormatInt(id, 10), "", "", nil, &result); err != nil {
		return taskReadError(err)
	}
	if *machine {
		return json.NewEncoder(os.Stdout).Encode(result)
	}
	type field struct {
		Name  string
		Value *string
	}
	type choiceField struct {
		Name    string
		Value   []int64
		Options []struct {
			ID       int64
			Name     string
			Excluded bool
		}
	}
	var card struct {
		ID, SpaceID, Version        int64
		Number, Title, Kind, Status string
		Description                 string
		DescriptionMentions         []struct {
			Start, End     int
			AccountID      int64
			HandleSnapshot string
		}
		DescriptionPeople map[int64]struct {
			ID          int64
			DisplayName string
		}
		AssigneeEmail, DueDate                               *string
		Archived, Overdue                                    bool
		DateValues, TextValues, NumberValues, CheckboxValues []field
		ListValues, EmployeeValues                           []choiceField
	}
	if err := json.Unmarshal(result, &card); err != nil {
		return err
	}
	kind := map[string]string{"task": "Задача", "epic": "Эпик", "subtask": "Подзадача"}[card.Kind]
	fmt.Fprintf(os.Stdout, "%s %s\n%s · %s%s\nID %d · Пространство %d · Версия %d\n", card.Number, taskOutputText(card.Title),
		kind, taskOutputText(card.Status), taskArchiveLabel(card.Archived), card.ID, card.SpaceID, card.Version)
	if card.AssigneeEmail != nil {
		fmt.Fprintln(os.Stdout, "Исполнитель · "+taskOutputText(*card.AssigneeEmail))
	}
	if card.DueDate != nil {
		label := "Срок"
		if card.Overdue {
			label = "Просрочено"
		}
		fmt.Fprintf(os.Stdout, "%s · %s\n", label, *card.DueDate)
	}
	for _, fields := range [][]field{card.DateValues, card.TextValues, card.NumberValues} {
		for _, field := range fields {
			if field.Value != nil {
				fmt.Fprintf(os.Stdout, "%s · %s\n", taskOutputText(field.Name), taskOutputText(*field.Value))
			}
		}
	}
	for _, field := range card.CheckboxValues {
		if field.Value != nil {
			label := "Нет"
			if *field.Value == "true" {
				label = "Да"
			}
			fmt.Fprintf(os.Stdout, "%s · %s\n", taskOutputText(field.Name), label)
		}
	}
	for _, field := range append(card.ListValues, card.EmployeeValues...) {
		var labels []string
		for _, id := range field.Value {
			for _, option := range field.Options {
				if option.ID != id {
					continue
				}
				label := taskOutputText(option.Name)
				if option.Excluded {
					label += " (исключён)"
				}
				labels = append(labels, label)
				break
			}
		}
		if len(labels) != 0 {
			fmt.Fprintf(os.Stdout, "%s · %s\n", taskOutputText(field.Name), strings.Join(labels, ", "))
		}
	}
	if card.Description != "" {
		chars := []rune(card.Description)
		var display strings.Builder
		at := 0
		for _, a := range card.DescriptionMentions {
			if a.Start < at || a.End <= a.Start || a.End > len(chars) || string(chars[a.Start:a.End]) != "@"+a.HandleSnapshot {
				continue
			}
			display.WriteString(string(chars[at:a.Start]))
			name := "Пользователь недоступен"
			if person, ok := card.DescriptionPeople[a.AccountID]; ok && person.DisplayName != "" {
				name = person.DisplayName
			}
			display.WriteString("@" + name)
			at = a.End
		}
		display.WriteString(string(chars[at:]))
		fmt.Fprintln(os.Stdout, "\n"+taskOutputText(display.String()))
	}
	return nil
}

func taskArchiveLabel(archived bool) string {
	if archived {
		return " · В архиве"
	}
	return ""
}

func taskReadError(err error) error {
	var diagnostic *failure
	if errors.As(err, &diagnostic) && diagnostic.exit == 4 {
		return fail(diagnostic.Code, "Карточка или пространство недоступны.", 4)
	}
	return err
}

func taskOutputText(value string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, value)
}

func (c *client) taskPeople(ctx context.Context, query string, args []string) error {
	f := flags("task people")
	space := f.Int64("space", 0, "")
	machine := f.Bool("json", false, "")
	if err := f.Parse(args); err != nil || f.NArg() != 0 || *space < 1 {
		return fail("usage", "Укажите тег или имя и --space ID.", 2)
	}
	path := fmt.Sprintf("/api/v1/spaces/%d/people/mention-targets?%s", *space, url.Values{"q": {query}}.Encode())
	var raw json.RawMessage
	if err := c.call(ctx, http.MethodGet, path, "", "", nil, &raw); err != nil {
		return taskReadError(err)
	}
	if *machine {
		return json.NewEncoder(os.Stdout).Encode(raw)
	}
	var people []struct {
		ID                  int64
		Handle, DisplayName string
	}
	if err := json.Unmarshal(raw, &people); err != nil {
		return err
	}
	for _, person := range people {
		fmt.Fprintf(os.Stdout, "%d\t@%s · %s\n", person.ID, taskOutputText(person.Handle), taskOutputText(person.DisplayName))
	}
	return nil
}
