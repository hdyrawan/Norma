package tool

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildZip(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "test.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	for name, content := range files {
		fw, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		fw.Write([]byte(content))
	}
	w.Close()
	f.Close()
	return zipPath
}

func buildTarGz(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	tarPath := filepath.Join(dir, "test.tar.gz")
	f, err := os.Create(tarPath)
	if err != nil {
		t.Fatal(err)
	}
	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)
	for name, content := range files {
		tw.WriteHeader(&tar.Header{
			Name: name,
			Mode: 0o644,
			Size: int64(len(content)),
		})
		tw.Write([]byte(content))
	}
	tw.Close()
	gw.Close()
	f.Close()
	return tarPath
}

func TestArchiveExtract_ZIP(t *testing.T) {
	zipPath := buildZip(t, map[string]string{"hello.txt": "world"})
	dest := t.TempDir()
	tool := NewArchiveExtract()
	input, _ := json.Marshal(map[string]any{"archive_path": zipPath, "dest_dir": dest})
	res, err := tool.Call(context.Background(), input, &ToolContext{})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatal(res.Flatten())
	}
	got, err := os.ReadFile(filepath.Join(dest, "hello.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "world" {
		t.Errorf("unexpected content: %q", got)
	}
}

func TestArchiveExtract_TarGz(t *testing.T) {
	tarPath := buildTarGz(t, map[string]string{"file.txt": "content"})
	dest := t.TempDir()
	tool := NewArchiveExtract()
	input, _ := json.Marshal(map[string]any{"archive_path": tarPath, "dest_dir": dest})
	res, _ := tool.Call(context.Background(), input, &ToolContext{})
	if res.IsError {
		t.Fatal(res.Flatten())
	}
	got, _ := os.ReadFile(filepath.Join(dest, "file.txt"))
	if string(got) != "content" {
		t.Errorf("unexpected content: %q", got)
	}
}

func TestArchiveExtract_PathTraversalSkipped(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "evil.zip")
	f, _ := os.Create(zipPath)
	w := zip.NewWriter(f)
	fw, _ := w.Create("../evil.txt")
	fw.Write([]byte("pwned"))
	w.Close()
	f.Close()

	dest := t.TempDir()
	tool := NewArchiveExtract()
	input, _ := json.Marshal(map[string]any{"archive_path": zipPath, "dest_dir": dest})
	res, _ := tool.Call(context.Background(), input, &ToolContext{})
	// Should not error but should have skipped the traversal entry
	_ = res
	// Evil file must not exist outside dest
	if _, err := os.Stat(filepath.Join(filepath.Dir(dest), "evil.txt")); err == nil {
		t.Error("path traversal entry was extracted outside dest_dir")
	}
}

func TestArchiveExtract_MaxBytesGuard(t *testing.T) {
	// Build zip with a file that exceeds max_bytes
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "big.zip")
	f, _ := os.Create(zipPath)
	w := zip.NewWriter(f)
	fw, _ := w.Create("big.txt")
	fw.Write([]byte(strings.Repeat("x", 200)))
	w.Close()
	f.Close()

	dest := t.TempDir()
	tool := NewArchiveExtract()
	input, _ := json.Marshal(map[string]any{"archive_path": zipPath, "dest_dir": dest, "max_bytes": 10})
	res, _ := tool.Call(context.Background(), input, &ToolContext{})
	if !res.IsError {
		t.Error("expected error when max_bytes exceeded")
	}
}

func TestArchiveExtract_FilterGlob(t *testing.T) {
	zipPath := buildZip(t, map[string]string{"keep.go": "package main", "skip.txt": "nope"})
	dest := t.TempDir()
	tool := NewArchiveExtract()
	input, _ := json.Marshal(map[string]any{"archive_path": zipPath, "dest_dir": dest, "filter": "*.go"})
	res, _ := tool.Call(context.Background(), input, &ToolContext{})
	if res.IsError {
		t.Fatal(res.Flatten())
	}
	if _, err := os.Stat(filepath.Join(dest, "keep.go")); err != nil {
		t.Error("expected keep.go to be extracted")
	}
	if _, err := os.Stat(filepath.Join(dest, "skip.txt")); err == nil {
		t.Error("skip.txt should not have been extracted")
	}
}

func TestArchiveExtract_UnknownFormat(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "unknown.bin")
	os.WriteFile(path, []byte("UNKNOWN"), 0o644)
	dest := t.TempDir()
	tool := NewArchiveExtract()
	input, _ := json.Marshal(map[string]any{"archive_path": path, "dest_dir": dest})
	res, _ := tool.Call(context.Background(), input, &ToolContext{})
	if !res.IsError {
		t.Error("expected error for unknown format")
	}
}
