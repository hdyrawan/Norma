package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runYAMLQueryTool(t *testing.T, input map[string]any) string {
	t.Helper()
	raw, _ := json.Marshal(input)
	tool := NewYAMLQuery()
	result, err := tool.Call(context.Background(), raw, &ToolContext{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return strings.Join(func() []string {
		var parts []string
		for _, b := range result.Content {
			if b.Type == "text" {
				parts = append(parts, b.Text)
			}
		}
		return parts
	}(), "")
}

func TestYAMLQueryInlineSimple(t *testing.T) {
	got := runYAMLQueryTool(t, map[string]any{
		"yaml":  "name: myapp\nversion: 1.0\n",
		"query": ".name",
	})
	if got != `"myapp"` {
		t.Errorf("expected \"myapp\", got %q", got)
	}
}

func TestYAMLQueryFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	os.WriteFile(path, []byte("version: 2.5.1\nenv: production\n"), 0644)

	got := runYAMLQueryTool(t, map[string]any{
		"file":  path,
		"query": ".version",
	})
	if got != `"2.5.1"` {
		t.Errorf("expected \"2.5.1\", got %q", got)
	}
}

func TestYAMLQueryArray(t *testing.T) {
	yamlStr := "items:\n  - alpha\n  - beta\n  - gamma\n"
	got := runYAMLQueryTool(t, map[string]any{
		"yaml":    yamlStr,
		"query":   ".items[]",
		"compact": true,
	})
	parts := strings.Split(got, "\n")
	if len(parts) != 3 || parts[0] != `"alpha"` || parts[1] != `"beta"` || parts[2] != `"gamma"` {
		t.Errorf("unexpected array result: %q", got)
	}
}

func TestYAMLQueryNested(t *testing.T) {
	yamlStr := `spec:
  containers:
    - name: web
      image: nginx:1.25
    - name: db
      image: postgres:15
`
	got := runYAMLQueryTool(t, map[string]any{
		"yaml":    yamlStr,
		"query":   ".spec.containers[0].image",
		"compact": true,
	})
	if got != `"nginx:1.25"` {
		t.Errorf("expected \"nginx:1.25\", got %q", got)
	}
}

func TestYAMLQueryMissingKey(t *testing.T) {
	got := runYAMLQueryTool(t, map[string]any{
		"yaml":  "name: test\n",
		"query": ".nonexistent",
	})
	if got != "null" {
		t.Errorf("expected \"null\", got %q", got)
	}
}

func TestYAMLQueryInvalidYAML(t *testing.T) {
	got := runYAMLQueryTool(t, map[string]any{
		"yaml":  "key: [unclosed\n",
		"query": ".key",
	})
	if !strings.HasPrefix(strings.ToLower(got), "error") {
		t.Errorf("expected error message, got %q", got)
	}
}

func TestYAMLQueryCompact(t *testing.T) {
	yamlStr := "obj:\n  a: 1\n  b: 2\n"
	got := runYAMLQueryTool(t, map[string]any{
		"yaml":    yamlStr,
		"query":   ".obj",
		"compact": true,
	})
	// compact JSON should be single line with no extra spaces
	if strings.Contains(got, "\n") || strings.Contains(got, "  ") {
		t.Errorf("compact output is not compact: %q", got)
	}
	if !strings.Contains(got, `"a"`) || !strings.Contains(got, `"b"`) {
		t.Errorf("compact output missing keys: %q", got)
	}
}
