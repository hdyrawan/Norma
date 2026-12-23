package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/itchyny/gojq"
)

// NewJsonQuery builds the JsonQuery tool: run a jq-style query against a JSON
// string. Pure Go via gojq — no jq binary required.
func NewJsonQuery() CoreTool {
	return Build(Spec{
		Name:        "JsonQuery",
		Description: "Run a jq expression against a JSON string. Pure Go via gojq — no jq binary required. Auto-allows (read-only, no I/O).",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"input":   map[string]any{"type": "string", "description": "JSON string to query."},
				"query":   map[string]any{"type": "string", "description": "jq expression, e.g. '.[] | .name'."},
				"compact": map[string]any{"type": "boolean", "description": "Compact output — no pretty-print (default false)."},
			},
			"required": []any{"input", "query"},
		},
		ReadOnly:    always,
		Concurrent:  always,
		Permissions: allowReadOnly,
		Run:         runJsonQuery,
	})
}

func runJsonQuery(_ context.Context, input json.RawMessage, _ *ToolContext) (Result, error) {
	var in struct {
		Input   string `json:"input"`
		Query   string `json:"query"`
		Compact bool   `json:"compact"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(in.Input) == "" {
		return Errorf("Error: input is required"), nil
	}
	if strings.TrimSpace(in.Query) == "" {
		return Errorf("Error: query is required"), nil
	}

	q, err := gojq.Parse(in.Query)
	if err != nil {
		return Errorf(fmt.Sprintf("Error parsing jq query: %v", err)), nil
	}

	var inputVal any
	dec := json.NewDecoder(strings.NewReader(in.Input))
	dec.UseNumber()
	if err := dec.Decode(&inputVal); err != nil {
		return Errorf(fmt.Sprintf("Error parsing input JSON: %v", err)), nil
	}

	iter := q.Run(inputVal)
	var parts []string
	for {
		v, ok := iter.Next()
		if !ok {
			break
		}
		if err, ok := v.(error); ok {
			return Errorf(fmt.Sprintf("Error running jq query: %v", err)), nil
		}
		s, err := marshalJQ(v, in.Compact)
		if err != nil {
			return Errorf(fmt.Sprintf("Error marshaling result: %v", err)), nil
		}
		parts = append(parts, s)
	}
	return Text(strings.Join(parts, "\n")), nil
}

func marshalJQ(v any, compact bool) (string, error) {
	if compact {
		b, err := json.Marshal(v)
		return string(b), err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimRight(buf.String(), "\n"), nil
}
