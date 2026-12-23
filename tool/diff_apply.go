package tool

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Autumn-27/norma/permission"
)

// NewDiffApply builds the DiffApply tool: apply a unified diff to a file on
// disk. More robust than Edit for large files or multi-hunk changes — does not
// require exact string match, only ±3-line context matching.
func NewDiffApply() CoreTool {
	return Build(Spec{
		Name:        "DiffApply",
		Description: "Apply a unified diff (--- / +++ / @@ hunks) to a file. More robust than Edit for large files or multi-hunk patches. Aborts entirely if any hunk fails — no partial writes.",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":    map[string]any{"type": "string", "description": "File path to patch."},
				"diff":    map[string]any{"type": "string", "description": "Unified diff string."},
				"dry_run": map[string]any{"type": "boolean", "description": "Validate hunks without writing (default false)."},
			},
			"required": []any{"path", "diff"},
		},
		Permissions: func(_ context.Context, input json.RawMessage, _ permission.Context) permission.Decision {
			var in struct {
				Path   string `json:"path"`
				DryRun bool   `json:"dry_run"`
			}
			_ = json.Unmarshal(input, &in)
			if in.DryRun {
				return permission.AskUser("diff dry-run on " + in.Path)
			}
			return permission.AskUser("apply diff to " + in.Path)
		},
		Run: runDiffApply,
	})
}

type hunk struct {
	oldStart int
	oldCount int
	newStart int
	newCount int
	lines    []string // '+' add, '-' remove, ' ' context
}

func parseDiff(diff string) ([]hunk, error) {
	var hunks []hunk
	scanner := bufio.NewScanner(strings.NewReader(diff))
	var cur *hunk
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "@@") {
			if cur != nil {
				hunks = append(hunks, *cur)
			}
			h, err := parseHunkHeader(line)
			if err != nil {
				return nil, fmt.Errorf("bad hunk header %q: %w", line, err)
			}
			cur = &h
			continue
		}
		if cur == nil {
			continue // skip --- / +++ / index lines
		}
		if len(line) == 0 {
			cur.lines = append(cur.lines, " ")
			continue
		}
		switch line[0] {
		case '+', '-', ' ':
			cur.lines = append(cur.lines, line)
		case '\\':
			// "\ No newline at end of file" — ignore
		}
	}
	if cur != nil {
		hunks = append(hunks, *cur)
	}
	return hunks, scanner.Err()
}

func parseHunkHeader(s string) (hunk, error) {
	// @@ -a,b +c,d @@ optional text
	s = strings.TrimPrefix(s, "@@")
	end := strings.Index(s[1:], "@@")
	if end >= 0 {
		s = s[1 : end+1]
	}
	s = strings.TrimSpace(s)
	parts := strings.Fields(s)
	if len(parts) < 2 {
		return hunk{}, fmt.Errorf("too few fields")
	}
	oldStart, oldCount, err := parseRange(parts[0])
	if err != nil {
		return hunk{}, err
	}
	newStart, newCount, err := parseRange(parts[1])
	if err != nil {
		return hunk{}, err
	}
	return hunk{oldStart: oldStart, oldCount: oldCount, newStart: newStart, newCount: newCount}, nil
}

func parseRange(s string) (start, count int, err error) {
	s = strings.TrimPrefix(s, "+")
	s = strings.TrimPrefix(s, "-")
	if idx := strings.Index(s, ","); idx >= 0 {
		start, err = strconv.Atoi(s[:idx])
		if err != nil {
			return
		}
		count, err = strconv.Atoi(s[idx+1:])
		return
	}
	start, err = strconv.Atoi(s)
	count = 1
	return
}

// applyHunk applies a single hunk to lines in place, using context matching.
// Returns the modified lines or an error if context cannot be found.
func applyHunk(fileLines []string, h hunk, hunkIdx int) ([]string, error) {
	// Extract context (space) and remove (-) lines from the hunk
	var contextLines []string
	for _, hl := range h.lines {
		if len(hl) > 0 && (hl[0] == ' ' || hl[0] == '-') {
			contextLines = append(contextLines, hl[1:])
		}
	}

	// Find the best match for the context near the expected line
	startHint := h.oldStart - 1
	if startHint < 0 {
		startHint = 0
	}
	matchAt := -1
	for offset := 0; offset <= len(fileLines); offset++ {
		for _, sign := range []int{0, -offset, offset} {
			if offset == 0 && sign != 0 {
				continue
			}
			pos := startHint + sign
			if pos < 0 || pos+len(contextLines) > len(fileLines) {
				continue
			}
			match := true
			for i, cl := range contextLines {
				if fileLines[pos+i] != cl {
					match = false
					break
				}
			}
			if match {
				matchAt = pos
				goto found
			}
		}
	}
found:
	if matchAt < 0 {
		return nil, fmt.Errorf("hunk %d/%d failed: context not found near line %d", hunkIdx, 0, h.oldStart)
	}

	// Build result: lines before match + hunk output + lines after
	var result []string
	result = append(result, fileLines[:matchAt]...)
	for _, hl := range h.lines {
		if len(hl) == 0 {
			result = append(result, "")
			continue
		}
		switch hl[0] {
		case ' ':
			result = append(result, hl[1:])
		case '+':
			result = append(result, hl[1:])
		case '-':
			// skip
		}
	}
	result = append(result, fileLines[matchAt+len(contextLines):]...)
	return result, nil
}

func runDiffApply(_ context.Context, input json.RawMessage, tc *ToolContext) (Result, error) {
	var in struct {
		Path   string `json:"path"`
		Diff   string `json:"diff"`
		DryRun bool   `json:"dry_run"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return Result{}, err
	}
	if in.Path == "" {
		return Errorf("Error: path is required"), nil
	}
	if in.Diff == "" {
		return Errorf("Error: diff is required"), nil
	}

	path := resolvePath(tc, in.Path)
	data, err := os.ReadFile(path)
	if err != nil {
		return Errorf(fmt.Sprintf("Error reading %s: %v", in.Path, err)), nil
	}

	hunks, err := parseDiff(in.Diff)
	if err != nil {
		return Errorf(fmt.Sprintf("Error parsing diff: %v", err)), nil
	}
	if len(hunks) == 0 {
		return Errorf("Error: no hunks found in diff"), nil
	}

	fileLines := strings.Split(string(data), "\n")
	// Remove trailing empty string from final newline split
	if len(fileLines) > 0 && fileLines[len(fileLines)-1] == "" {
		fileLines = fileLines[:len(fileLines)-1]
	}

	totalChanged := 0
	for i, h := range hunks {
		newLines, herr := applyHunk(fileLines, h, i+1)
		if herr != nil {
			return Errorf(fmt.Sprintf("Hunk %d/%d failed: context not found near line %d", i+1, len(hunks), h.oldStart)), nil
		}
		added := 0
		removed := 0
		for _, hl := range h.lines {
			if len(hl) > 0 {
				if hl[0] == '+' {
					added++
				} else if hl[0] == '-' {
					removed++
				}
			}
		}
		totalChanged += added + removed
		fileLines = newLines
	}

	if in.DryRun {
		return Text(fmt.Sprintf("Dry run: %d hunks valid, %d lines would change", len(hunks), totalChanged)), nil
	}

	// Atomic write: temp file + rename
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".diff_apply_*")
	if err != nil {
		return Errorf(fmt.Sprintf("Error creating temp file: %v", err)), nil
	}
	tmpName := tmp.Name()
	content := strings.Join(fileLines, "\n") + "\n"
	_, werr := tmp.WriteString(content)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmpName)
		return Errorf("Error writing temp file"), nil
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return Errorf(fmt.Sprintf("Error replacing file: %v", err)), nil
	}

	return Text(fmt.Sprintf("Applied %d hunks to %s (%d lines changed)", len(hunks), filepath.Base(path), totalChanged)), nil
}
