package tool

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Autumn-27/norma/permission"
	_ "modernc.org/sqlite" // pure-Go SQLite driver
)

// NewSQLite builds the SQLite tool: query or execute against a SQLite database
// file. Pure Go via modernc.org/sqlite — no CGO required.
func NewSQLite() CoreTool {
	return Build(Spec{
		Name:        "SQLite",
		Description: "Query or execute SQL against a SQLite database file. Pure Go driver — no CGO, no sqlite3 binary required. SELECT returns JSON rows; writes return rows affected.",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":     map[string]any{"type": "string", "description": "Path to .db file. Created if not exists and statement is not SELECT."},
				"sql":      map[string]any{"type": "string", "description": "SQL statement to execute."},
				"params":   map[string]any{"type": "array", "description": "Positional parameters bound to '?' placeholders."},
				"max_rows": map[string]any{"type": "integer", "description": "Max rows returned for SELECT (default 500, max 5000)."},
			},
			"required": []any{"path", "sql"},
		},
		Permissions: func(_ context.Context, input json.RawMessage, _ permission.Context) permission.Decision {
			var in struct {
				Path string `json:"path"`
				SQL  string `json:"sql"`
			}
			_ = json.Unmarshal(input, &in)
			if isSQLiteSelect(in.SQL) {
				return permission.AskUser("SQLite SELECT on " + in.Path)
			}
			return permission.AskUser("SQLite WRITE on " + in.Path)
		},
		Run: runSQLite,
	})
}

func isSQLiteSelect(s string) bool {
	return strings.HasPrefix(strings.TrimSpace(strings.ToUpper(s)), "SELECT")
}

func runSQLite(_ context.Context, input json.RawMessage, tc *ToolContext) (Result, error) {
	var in struct {
		Path    string        `json:"path"`
		SQL     string        `json:"sql"`
		Params  []interface{} `json:"params"`
		MaxRows int           `json:"max_rows"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return Result{}, err
	}
	if in.Path == "" {
		return Errorf("Error: path is required"), nil
	}
	if strings.TrimSpace(in.SQL) == "" {
		return Errorf("Error: sql is required"), nil
	}
	maxRows := 500
	if in.MaxRows > 0 {
		maxRows = in.MaxRows
		if maxRows > 5000 {
			maxRows = 5000
		}
	}

	path := resolvePath(tc, in.Path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return Errorf(fmt.Sprintf("Error opening database: %v", err)), nil
	}
	defer db.Close()

	if isSQLiteSelect(in.SQL) {
		return sqliteSelect(db, in.SQL, in.Params, maxRows)
	}
	return sqliteExec(db, in.SQL, in.Params)
}

func sqliteSelect(db *sql.DB, query string, params []interface{}, maxRows int) (Result, error) {
	rows, err := db.Query(query, params...)
	if err != nil {
		return Errorf(fmt.Sprintf("Error: %v", err)), nil
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return Errorf(fmt.Sprintf("Error reading columns: %v", err)), nil
	}

	var result []map[string]interface{}
	truncated := false
	for rows.Next() {
		if len(result) >= maxRows {
			truncated = true
			break
		}
		values := make([]interface{}, len(cols))
		ptrs := make([]interface{}, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return Errorf(fmt.Sprintf("Error scanning row: %v", err)), nil
		}
		row := make(map[string]interface{}, len(cols))
		for i, col := range cols {
			v := values[i]
			if b, ok := v.([]byte); ok {
				v = string(b)
			}
			row[col] = v
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return Errorf(fmt.Sprintf("Error iterating rows: %v", err)), nil
	}

	b, _ := json.Marshal(result)
	out := string(b)
	if truncated {
		out += fmt.Sprintf("\n[truncated at %d rows]", maxRows)
	}
	return Text(out), nil
}

func sqliteExec(db *sql.DB, query string, params []interface{}) (Result, error) {
	trimmed := strings.TrimSpace(strings.ToUpper(query))
	isDDL := strings.HasPrefix(trimmed, "CREATE") ||
		strings.HasPrefix(trimmed, "DROP") ||
		strings.HasPrefix(trimmed, "ALTER") ||
		strings.HasPrefix(trimmed, "PRAGMA")

	res, err := db.Exec(query, params...)
	if err != nil {
		return Errorf(fmt.Sprintf("Error: %v", err)), nil
	}
	if isDDL {
		return Text("OK"), nil
	}
	affected, _ := res.RowsAffected()
	return Text(fmt.Sprintf("%d rows affected", affected)), nil
}
