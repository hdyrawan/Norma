package tool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestJsonQuery_ObjectField(t *testing.T) {
	tool := NewJsonQuery()
	input, _ := json.Marshal(map[string]any{"input": `{"name":"alice"}`, "query": ".name"})
	res, err := tool.Call(context.Background(), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatal(res.Flatten())
	}
	got := strings.TrimSpace(res.Flatten())
	if got != `"alice"` {
		t.Errorf("expected %q, got %q", `"alice"`, got)
	}
}

func TestJsonQuery_ArrayPipe(t *testing.T) {
	tool := NewJsonQuery()
	input, _ := json.Marshal(map[string]any{"input": `[{"id":1},{"id":2}]`, "query": ".[] | .id"})
	res, _ := tool.Call(context.Background(), input, nil)
	got := strings.TrimSpace(res.Flatten())
	// Should produce "1\n2"
	lines := strings.Split(got, "\n")
	if len(lines) != 2 {
		t.Errorf("expected 2 lines, got %d: %q", len(lines), got)
	}
}

func TestJsonQuery_Arithmetic(t *testing.T) {
	tool := NewJsonQuery()
	input, _ := json.Marshal(map[string]any{"input": `{"a":3}`, "query": ".a * 2"})
	res, _ := tool.Call(context.Background(), input, nil)
	got := strings.TrimSpace(res.Flatten())
	if got != "6" {
		t.Errorf("expected 6, got %q", got)
	}
}

func TestJsonQuery_InvalidJSON(t *testing.T) {
	tool := NewJsonQuery()
	input, _ := json.Marshal(map[string]any{"input": `{not json}`, "query": "."})
	res, _ := tool.Call(context.Background(), input, nil)
	if !res.IsError {
		t.Error("expected error for invalid JSON input")
	}
}

func TestJsonQuery_InvalidQuery(t *testing.T) {
	tool := NewJsonQuery()
	input, _ := json.Marshal(map[string]any{"input": `{}`, "query": "... INVALID ..."})
	res, _ := tool.Call(context.Background(), input, nil)
	if !res.IsError {
		t.Error("expected error for invalid jq query")
	}
}

func TestJsonQuery_CompactFlag(t *testing.T) {
	tool := NewJsonQuery()
	input, _ := json.Marshal(map[string]any{"input": `{"a":1}`, "query": ".", "compact": true})
	res, _ := tool.Call(context.Background(), input, nil)
	got := strings.TrimSpace(res.Flatten())
	if strings.Contains(got, "\n") || strings.Contains(got, "  ") {
		t.Errorf("expected compact output, got %q", got)
	}
}
