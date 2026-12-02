package auth

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func textPublication(title string, texts ...string) documentContent {
	body := mergeNode{Type: "doc"}
	for _, text := range texts {
		inline, _ := json.Marshal(mergeNode{Type: "text", Text: text})
		block, _ := json.Marshal(mergeNode{Type: "paragraph", Content: []json.RawMessage{inline}})
		body.Content = append(body.Content, block)
	}
	encoded, _ := json.Marshal(body)
	return documentContent{Title: title, Body: encoded}
}

func TestPublicationKeepsIndependentEdits(t *testing.T) {
	base := textPublication("Регламент", "Запуск в 10:00.", "Резервная копия.", "Проверить журнал.")
	common := textPublication("Регламент", "Запуск в 12:00.", "Резервная копия.", "Проверить метрики.")
	draft := textPublication("Регламент выпуска", "Проверка в 10:00.", "Сделать резервную копию.", "Проверить журнал.")
	want := textPublication("Регламент выпуска", "Проверка в 12:00.", "Сделать резервную копию.", "Проверить метрики.")
	got, conflicts, err := mergePublications(base, common, draft, nil)
	if err != nil || len(conflicts) != 0 || !reflect.DeepEqual(got, want) {
		t.Fatalf("merged = %s / %s; conflicts = %+v; err = %v", got.Title, got.Body, conflicts, err)
	}
}

func TestPublicationResolvesOnlyOverlappingWordsAndTitle(t *testing.T) {
	base := textPublication("Инструкция", "deploy --wait 30 --target staging", "Добавить лог.")
	common := textPublication("Общая инструкция", "deploy --wait 45 --target prod", "Добавить лог.")
	draft := textPublication("Личный заголовок", "deploy --wait 60 --target staging --verbose", "Добавить журнал.")
	_, conflicts, err := mergePublications(base, common, draft, nil)
	if err != nil || len(conflicts) != 2 {
		t.Fatalf("conflicts = %+v; err = %v", conflicts, err)
	}
	if conflicts[0].Kind != "title" || !reflect.DeepEqual(conflicts[1], publicationConflict{
		Kind: "text", Context: "30", Common: mergeVariant{Text: "45"}, Draft: mergeVariant{Text: "60"},
	}) {
		t.Fatalf("unexpected conflicts: %+v", conflicts)
	}
	got, resolved, err := mergePublications(base, common, draft, []string{"common", "draft"})
	want := textPublication("Общая инструкция", "deploy --wait 60 --target prod --verbose", "Добавить журнал.")
	if err != nil || !reflect.DeepEqual(conflicts, resolved) || !reflect.DeepEqual(got, want) {
		t.Fatalf("merged = %s / %s; conflicts = %+v; err = %v", got.Title, got.Body, resolved, err)
	}
}

func TestPublicationPreservesChecklistEdits(t *testing.T) {
	original := `{"type":"doc","content":[{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":false},"content":[{"type":"paragraph","content":[{"type":"text","text":"Проверить журнал"}]}]},{"type":"taskItem","attrs":{"checked":false},"content":[{"type":"paragraph","content":[{"type":"text","text":"Проверить архив"}]}]}]}]}`
	base := documentContent{Title: "Проверки", Body: json.RawMessage(original)}
	common := documentContent{Title: base.Title, Body: json.RawMessage(strings.Replace(original, `"checked":false`, `"checked":true`, 1))}
	draft := documentContent{Title: base.Title, Body: json.RawMessage(strings.Replace(original, "Проверить журнал", "Проверить метрики", 1))}
	result, conflicts, err := mergePublications(base, common, draft, nil)
	if err != nil || len(conflicts) > 0 || !strings.Contains(string(result.Body), `"checked":true`) ||
		!strings.Contains(string(result.Body), "Проверить метрики") {
		t.Fatalf("checklist = %s; conflicts = %+v; err = %v", result.Body, conflicts, err)
	}
}

func TestPublicationDeletionAndConcurrentInsertions(t *testing.T) {
	base := textPublication("План", "А", "Б", "В")
	common := textPublication("План", "А", "В", "Г")
	draft := textPublication("План", "А", "Б изменён", "В", "Д")
	_, conflicts, err := mergePublications(base, common, draft, nil)
	if err != nil || len(conflicts) != 2 || len(conflicts[0].Common.Blocks) != 0 || len(conflicts[0].Draft.Blocks) != 1 {
		t.Fatalf("conflicts = %+v; err = %v", conflicts, err)
	}
	got, _, err := mergePublications(base, common, draft, []string{"draft", "common"})
	if err != nil || !reflect.DeepEqual(got, textPublication("План", "А", "Б изменён", "В", "Г")) {
		t.Fatalf("resolved body = %s; err = %v", got.Body, err)
	}
}
