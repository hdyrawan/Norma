package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSQLite_SelectFromTempDB(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	tool := NewSQLite()
	tc := &ToolContext{}

	// CREATE TABLE
	input, _ := json.Marshal(map[string]any{"path": dbPath, "sql": "CREATE TABLE foo (id INTEGER, name TEXT)"})
	res, err := tool.Call(context.Background(), input, tc)
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatal("CREATE TABLE:", res.Flatten())
	}

	// INSERT
	input, _ = json.Marshal(map[string]any{"path": dbPath, "sql": "INSERT INTO foo VALUES (1, 'alice')"})
	res, _ = tool.Call(context.Background(), input, tc)
	if res.IsError {
		t.Fatal("INSERT:", res.Flatten())
	}

	// SELECT
	input, _ = json.Marshal(map[string]any{"path": dbPath, "sql": "SELECT * FROM foo"})
	res, _ = tool.Call(context.Background(), input, tc)
	if res.IsError {
		t.Fatal("SELECT:", res.Flatten())
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(res.Flatten()), &rows); err != nil {
		t.Fatalf("SELECT output not JSON: %v — output: %s", err, res.Flatten())
	}
	if len(rows) != 1 || rows[0]["name"] != "alice" {
		t.Errorf("unexpected rows: %v", rows)
	}
}

func TestSQLite_RowsAffected(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	tool := NewSQLite()
	tc := &ToolContext{}

	for _, stmt := range []string{
		"CREATE TABLE t (id INTEGER, v INTEGER)",
		"INSERT INTO t VALUES (1, 10)",
		"INSERT INTO t VALUES (2, 20)",
	} {
		input, _ := json.Marshal(map[string]any{"path": dbPath, "sql": stmt})
		tool.Call(context.Background(), input, tc)
	}

	input, _ := json.Marshal(map[string]any{"path": dbPath, "sql": "UPDATE t SET v = 99"})
	res, _ := tool.Call(context.Background(), input, tc)
	if res.IsError {
		t.Fatal(res.Flatten())
	}
	if !strings.Contains(res.Flatten(), "2 rows affected") {
		t.Errorf("expected '2 rows affected', got %q", res.Flatten())
	}
}

func TestSQLite_ParamsBinding(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	tool := NewSQLite()
	tc := &ToolContext{}

	for _, stmt := range []string{
		"CREATE TABLE t (name TEXT)",
		"INSERT INTO t VALUES ('alpha')",
		"INSERT INTO t VALUES ('beta')",
	} {
		input, _ := json.Marshal(map[string]any{"path": dbPath, "sql": stmt})
		tool.Call(context.Background(), input, tc)
	}

	input, _ := json.Marshal(map[string]any{
		"path":   dbPath,
		"sql":    "SELECT * FROM t WHERE name = ?",
		"params": []any{"alpha"},
	})
	res, _ := tool.Call(context.Background(), input, tc)
	if res.IsError {
		t.Fatal(res.Flatten())
	}
	var rows []map[string]any
	json.Unmarshal([]byte(res.Flatten()), &rows)
	if len(rows) != 1 {
		t.Errorf("expected 1 row, got %d", len(rows))
	}
}

func TestSQLite_MaxRowsTruncation(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	tool := NewSQLite()
	tc := &ToolContext{}

	tool.Call(context.Background(), mustMarshal(map[string]any{"path": dbPath, "sql": "CREATE TABLE t (id INTEGER)"}), tc)
	for i := 0; i < 10; i++ {
		tool.Call(context.Background(), mustMarshal(map[string]any{"path": dbPath, "sql": "INSERT INTO t VALUES (?)", "params": []any{i}}), tc)
	}

	input, _ := json.Marshal(map[string]any{"path": dbPath, "sql": "SELECT * FROM t", "max_rows": 3})
	res, _ := tool.Call(context.Background(), input, tc)
	out := res.Flatten()
	if !strings.Contains(out, "truncated") {
		t.Errorf("expected truncation notice, got %q", out)
	}
}

func TestSQLite_InvalidSQL(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	tool := NewSQLite()
	tc := &ToolContext{}

	input, _ := json.Marshal(map[string]any{"path": dbPath, "sql": "NOT VALID SQL ;;;;"})
	res, _ := tool.Call(context.Background(), input, tc)
	if !res.IsError {
		t.Error("expected error for invalid SQL")
	}
}

func mustMarshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// ensure no leftover temp files
func TestSQLite_Cleanup(t *testing.T) {
	t.Cleanup(func() { os.RemoveAll(t.TempDir()) })
}
