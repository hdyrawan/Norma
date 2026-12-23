package tool

import (
	"archive/zip"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBinaryInspectELF(t *testing.T) {
	elfPath := "/bin/ls"
	if _, err := os.Stat(elfPath); err != nil {
		t.Skip("/bin/ls not present, skipping ELF test")
	}

	tool := NewBinaryInspect()
	out := runToolJSON(t, tool, map[string]any{"file": elfPath})

	var result map[string]any
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("result is not JSON: %v\noutput: %s", err, out)
	}
	if result["format"] != "ELF" {
		t.Errorf("expected format=ELF, got %v", result["format"])
	}
	if result["machine"] == "" || result["machine"] == nil {
		t.Errorf("expected non-empty machine field, got %v", result["machine"])
	}
	if _, hasErr := result["error"]; hasErr {
		t.Errorf("unexpected error field: %v", result["error"])
	}
}

func TestBinaryInspectPE(t *testing.T) {
	// Build a minimal valid PE stub: DOS header (MZ) + PE sig at offset 0x3c.
	buf := make([]byte, 0x48)
	buf[0] = 'M'
	buf[1] = 'Z'
	// PE header offset stored at 0x3c as little-endian uint32.
	binary.LittleEndian.PutUint32(buf[0x3c:], 0x40)
	// PE signature at offset 0x40.
	buf[0x40] = 'P'
	buf[0x41] = 'E'
	buf[0x42] = 0
	buf[0x43] = 0

	tmp := filepath.Join(t.TempDir(), "test.exe")
	if err := os.WriteFile(tmp, buf, 0o600); err != nil {
		t.Fatal(err)
	}

	tool := NewBinaryInspect()
	out := runToolJSON(t, tool, map[string]any{"file": tmp})

	var result map[string]any
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("result is not JSON: %v\noutput: %s", err, out)
	}
	if result["format"] != "PE" {
		t.Errorf("expected format=PE, got %v", result["format"])
	}
}

func TestBinaryInspectZIP(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "test.zip")
	zf, err := os.Create(tmp)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(zf)
	fw, _ := w.Create("hello.txt")
	fw.Write([]byte("hello"))
	w.Close()
	zf.Close()

	tool := NewBinaryInspect()
	out := runToolJSON(t, tool, map[string]any{"file": tmp})

	var result map[string]any
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("result is not JSON: %v\noutput: %s", err, out)
	}
	if result["format"] != "ZIP" {
		t.Errorf("expected format=ZIP, got %v", result["format"])
	}
}

func TestBinaryInspectPDF(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "test.pdf")
	os.WriteFile(tmp, []byte("%PDF-1.4\n%%EOF\n"), 0o600)

	tool := NewBinaryInspect()
	out := runToolJSON(t, tool, map[string]any{"file": tmp})

	var result map[string]any
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("result is not JSON: %v\noutput: %s", err, out)
	}
	if result["format"] != "PDF" {
		t.Errorf("expected format=PDF, got %v", result["format"])
	}
}

func TestBinaryInspectUnknown(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "test.txt")
	os.WriteFile(tmp, []byte("hello world, this is plain text\n"), 0o600)

	tool := NewBinaryInspect()
	out := runToolJSON(t, tool, map[string]any{"file": tmp})

	var result map[string]any
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("result is not JSON: %v\noutput: %s", err, out)
	}
	if result["format"] != "unknown" {
		t.Errorf("expected format=unknown, got %v", result["format"])
	}
}

func TestBinaryInspectFileNotFound(t *testing.T) {
	tool := NewBinaryInspect()
	out := runToolJSON(t, tool, map[string]any{"file": "/nonexistent/path/file.bin"})

	if !strings.HasPrefix(out, "Error") {
		t.Errorf("expected result starting with 'Error', got: %s", out)
	}
}

func TestBinaryInspectSections(t *testing.T) {
	elfPath := "/bin/ls"
	if _, err := os.Stat(elfPath); err != nil {
		t.Skip("/bin/ls not present, skipping sections test")
	}

	tool := NewBinaryInspect()
	out := runToolJSON(t, tool, map[string]any{"file": elfPath, "sections": true})

	var result map[string]any
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("result is not JSON: %v\noutput: %s", err, out)
	}
	if _, ok := result["sections"]; !ok {
		t.Errorf("expected sections field in result, got: %v", result)
	}
}

// runToolJSON invokes a tool and returns its flat text output.
func runToolJSON(t *testing.T, ct CoreTool, input map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	res, err := ct.Call(t.Context(), raw, nil)
	if err != nil {
		t.Fatalf("tool returned error: %v", err)
	}
	return res.Flatten()
}
