package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/itchyny/gojq"
	"gopkg.in/yaml.v3"

	"github.com/Autumn-27/norma/permission"
)

// NewYAMLQuery builds the YAMLQuery tool: query a YAML file or inline YAML
// string with a jq-style expression using gojq. No external binaries required.
func NewYAMLQuery() CoreTool {
	return Build(Spec{
		Name:        "YAMLQuery",
		Description: "Query a YAML file or inline YAML string with a jq-style expression. Returns matched value as JSON. Use 'file' for a path or 'yaml' for inline content — exactly one is required.",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"file":    map[string]any{"type": "string", "description": "Absolute or relative path to a YAML file. Mutually exclusive with 'yaml'."},
				"yaml":    map[string]any{"type": "string", "description": "Inline YAML string. Mutually exclusive with 'file'."},
				"query":   map[string]any{"type": "string", "description": "jq expression, e.g. '.image.tag', '.services[].name', '.dependencies | keys'"},
				"compact": map[string]any{"type": "boolean", "description": "Compact JSON output — no pretty-print (default false)."},
			},
			"required": []any{"query"},
		},
		ReadOnly:   always,
		Concurrent: always,
		Permissions: func(_ context.Context, input json.RawMessage, _ permission.Context) permission.Decision {
			var in struct {
				File string `json:"file"`
			}
			if err := json.Unmarshal(input, &in); err != nil || in.File == "" {
				return permission.Allowed()
			}
			return permission.AskUser("read file for YAML query: " + in.File)
		},
		Run: runYAMLQuery,
	})
}

func runYAMLQuery(_ context.Context, input json.RawMessage, tc *ToolContext) (Result, error) {
	var in struct {
		File    string `json:"file"`
		YAML    string `json:"yaml"`
		Query   string `json:"query"`
		Compact bool   `json:"compact"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return Result{}, err
	}

	// Validate mutual exclusion
	hasFile := in.File != ""
	hasYAML := in.YAML != ""
	if hasFile == hasYAML {
		return Errorf("Error: provide exactly one of 'file' or 'yaml'"), nil
	}
	if strings.TrimSpace(in.Query) == "" {
		return Errorf("Error: query is required"), nil
	}

	// Get YAML bytes
	var raw []byte
	if hasFile {
		path := resolvePath(tc, in.File)
		b, err := os.ReadFile(path)
		if err != nil {
			return Errorf(fmt.Sprintf("Error reading file: %v", err)), nil
		}
		raw = b
	} else {
		raw = []byte(in.YAML)
	}

	// Parse YAML → Go value
	var yamlVal any
	if err := yaml.Unmarshal(raw, &yamlVal); err != nil {
		return Errorf(fmt.Sprintf("Error parsing YAML: %v", err)), nil
	}

	// Bridge: YAML → JSON → Go (gives gojq clean types: string, float64, bool, etc.)
	jsonBytes, err := json.Marshal(yamlVal)
	if err != nil {
		return Errorf(fmt.Sprintf("Error converting YAML to JSON: %v", err)), nil
	}
	var val any
	if err := json.Unmarshal(jsonBytes, &val); err != nil {
		return Errorf(fmt.Sprintf("Error re-parsing JSON: %v", err)), nil
	}

	// Parse and run jq query
	q, err := gojq.Parse(in.Query)
	if err != nil {
		return Errorf(fmt.Sprintf("Error parsing jq query: %v", err)), nil
	}

	iter := q.Run(val)
	var parts []string
	for {
		v, ok := iter.Next()
		if !ok {
			break
		}
		if qerr, ok := v.(error); ok {
			return Errorf(fmt.Sprintf("Error running jq query: %v", qerr)), nil
		}
		s, err := marshalJQ(v, in.Compact)
		if err != nil {
			return Errorf(fmt.Sprintf("Error marshaling result: %v", err)), nil
		}
		parts = append(parts, s)
	}

	if len(parts) == 0 {
		return Text("null"), nil
	}
	return Text(strings.Join(parts, "\n")), nil
}
