package auth

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestPreviewAgentPreservesDocument(t *testing.T) {
	request := agentRequest{
		Instruction: "<script>Изменение</script>",
		Target:      documentContent{Body: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Исходный текст","marks":[{"type":"bold"}]}]}]}`)},
	}
	body, err := previewAgent(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	var result documentNode
	if err := decodeMarkdownTree(body, &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Content) != 2 || result.Content[0].Content[0].Marks[0].Type != "bold" ||
		result.Content[1].Content[0].Text != request.Instruction {
		t.Fatalf("unexpected document: %s", body)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := previewAgent(ctx, request); err != context.Canceled {
		t.Fatalf("canceled provider call returned %v", err)
	}
}

func TestNormalizeAgentInput(t *testing.T) {
	valid := agentInput{Documents: []int64{4, 2}, Sources: []int64{7, 1}, Instruction: " правка "}
	if !normalizeAgentInput(&valid) || valid.Documents[0] != 2 || valid.Sources[0] != 1 || valid.Instruction != "правка" {
		t.Fatalf("incorrect normalization: %+v", valid)
	}
	for _, invalid := range []agentInput{
		{Documents: []int64{2, 2}, Instruction: "правка"},
		{Documents: []int64{0}, Instruction: "правка"},
		{Documents: []int64{2}, Sources: []int64{-1}, Instruction: "правка"},
		{Documents: []int64{2}, Instruction: strings.Repeat("я", 2001)},
	} {
		if normalizeAgentInput(&invalid) {
			t.Fatalf("accepted invalid request: %+v", invalid)
		}
	}
}
