package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeTempFile(t *testing.T, content string) (string, *ToolContext) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path, &ToolContext{}
}

func TestDiffApply_SingleHunk(t *testing.T) {
	content := "line1\nline2\nline3\n"
	diff := `--- a/file.txt
+++ b/file.txt
@@ -1,3 +1,3 @@
 line1
-line2
+line2-modified
 line3
`
	path, tc := writeTempFile(t, content)
	tool := NewDiffApply()
	input, _ := json.Marshal(map[string]any{"path": path, "diff": diff})
	res, err := tool.Call(context.Background(), input, tc)
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.Flatten())
	}
	got, _ := os.ReadFile(path)
	if string(got) != "line1\nline2-modified\nline3\n" {
		t.Errorf("unexpected content:\n%s", got)
	}
}

func TestDiffApply_MultiHunk(t *testing.T) {
	content := "a\nb\nc\nd\ne\nf\n"
	diff := `--- a/file.txt
+++ b/file.txt
@@ -1,2 +1,2 @@
-a
+A
 b
@@ -5,2 +5,2 @@
 e
-f
+F
`
	path, tc := writeTempFile(t, content)
	tool := NewDiffApply()
	input, _ := json.Marshal(map[string]any{"path": path, "diff": diff})
	res, _ := tool.Call(context.Background(), input, tc)
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.Flatten())
	}
	got, _ := os.ReadFile(path)
	if string(got) != "A\nb\nc\nd\ne\nF\n" {
		t.Errorf("unexpected content:\n%s", got)
	}
}

func TestDiffApply_ContextMismatch_FileUnchanged(t *testing.T) {
	content := "line1\nline2\nline3\n"
	// context says "WRONG" but file has "line2"
	diff := `--- a/file.txt
+++ b/file.txt
@@ -1,3 +1,3 @@
 line1
-WRONG
+replaced
 line3
`
	path, tc := writeTempFile(t, content)
	original := content
	tool := NewDiffApply()
	input, _ := json.Marshal(map[string]any{"path": path, "diff": diff})
	res, _ := tool.Call(context.Background(), input, tc)
	if !res.IsError {
		t.Error("expected error on context mismatch")
	}
	got, _ := os.ReadFile(path)
	if string(got) != original {
		t.Errorf("file was modified on failed patch: %q", got)
	}
}

func TestDiffApply_DryRun(t *testing.T) {
	content := "line1\nline2\nline3\n"
	diff := `--- a/file.txt
+++ b/file.txt
@@ -1,3 +1,3 @@
 line1
-line2
+line2-modified
 line3
`
	path, tc := writeTempFile(t, content)
	tool := NewDiffApply()
	input, _ := json.Marshal(map[string]any{"path": path, "diff": diff, "dry_run": true})
	res, _ := tool.Call(context.Background(), input, tc)
	if res.IsError {
		t.Fatalf("dry_run should not error: %s", res.Flatten())
	}
	// File should be unchanged
	got, _ := os.ReadFile(path)
	if string(got) != content {
		t.Errorf("dry_run modified the file")
	}
}
