package tool

import (
	"context"
	"encoding/json"
	"os"
	"strings"

	"github.com/Autumn-27/norma/permission"
)

// NewEnvRead builds the EnvRead tool: read specific environment variables by
// name. Host can allowlist permitted keys in CanUseTool.
func NewEnvRead() CoreTool {
	return Build(Spec{
		Name:        "EnvRead",
		Description: "Read specific environment variables by name. Unset variables return null. Host can allowlist keys via CanUseTool.",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"keys": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Environment variable names to read.",
				},
			},
			"required": []any{"keys"},
		},
		ReadOnly:   always,
		Concurrent: always,
		Permissions: func(_ context.Context, input json.RawMessage, _ permission.Context) permission.Decision {
			var in struct {
				Keys []string `json:"keys"`
			}
			_ = json.Unmarshal(input, &in)
			return permission.AskUser("read env: " + strings.Join(in.Keys, ", "))
		},
		Run: runEnvRead,
	})
}

func runEnvRead(_ context.Context, input json.RawMessage, _ *ToolContext) (Result, error) {
	var in struct {
		Keys []string `json:"keys"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return Result{}, err
	}

	result := make(map[string]any, len(in.Keys))
	for _, k := range in.Keys {
		v, exists := os.LookupEnv(k)
		if exists {
			result[k] = v
		} else {
			result[k] = nil
		}
	}

	b, _ := json.Marshal(result)
	return Text(string(b)), nil
}
