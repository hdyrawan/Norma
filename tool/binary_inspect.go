package tool

import (
	"bytes"
	"context"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/Autumn-27/norma/permission"
)

// NewBinaryInspect builds the BinaryInspect tool: detect file type via magic
// bytes and extract format-specific metadata for ELF, PE, Mach-O, ZIP, and PDF.
// Pure stdlib — no external binaries required.
func NewBinaryInspect() CoreTool {
	return Build(Spec{
		Name:        "BinaryInspect",
		Description: "Inspect a binary file: detect its type via magic bytes and extract format-specific metadata (architecture, sections, entry point for ELF/PE/Mach-O; file count for ZIP). Returns JSON.",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"file":     map[string]any{"type": "string", "description": "Absolute or relative path to the file to inspect."},
				"sections": map[string]any{"type": "boolean", "description": "Include section list for ELF/PE/Mach-O. Can be verbose for large binaries. Default false."},
			},
			"required": []any{"file"},
		},
		ReadOnly:   always,
		Concurrent: always,
		Permissions: func(_ context.Context, input json.RawMessage, _ permission.Context) permission.Decision {
			var in struct {
				File string `json:"file"`
			}
			_ = json.Unmarshal(input, &in)
			return permission.AskUser("inspect binary file: " + in.File)
		},
		Run: runBinaryInspect,
	})
}

func runBinaryInspect(_ context.Context, input json.RawMessage, tc *ToolContext) (Result, error) {
	var in struct {
		File     string `json:"file"`
		Sections bool   `json:"sections"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return Result{}, err
	}
	if in.File == "" {
		return Errorf("Error: file is required"), nil
	}

	resolved := resolvePath(tc, in.File)

	fi, err := os.Stat(resolved)
	if err != nil {
		return Errorf(fmt.Sprintf("Error: %v", err)), nil
	}

	f, err := os.Open(resolved)
	if err != nil {
		return Errorf(fmt.Sprintf("Error opening file: %v", err)), nil
	}
	defer f.Close()

	// Read first 512 bytes for magic detection (tolerate shorter files).
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	head = head[:n]

	mimeType := http.DetectContentType(head)
	format := detectBinaryFormat(head)

	result := map[string]any{
		"format":    format,
		"mime_type": mimeType,
		"file_size": fi.Size(),
	}

	switch format {
	case "ELF":
		inspectELF(resolved, in.Sections, result)
	case "PE":
		inspectPE(resolved, in.Sections, result)
	case "Mach-O":
		inspectMachO(resolved, f, in.Sections, result)
	case "ZIP":
		result["approx_file_count"] = countZIPEntries(resolved)
	}

	out, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return Errorf(fmt.Sprintf("Error marshaling result: %v", err)), nil
	}
	return Text(string(out)), nil
}

// detectFormat returns the format name based on magic bytes.
func detectBinaryFormat(head []byte) string {
	if len(head) >= 4 && bytes.Equal(head[:4], []byte{0x7f, 'E', 'L', 'F'}) {
		return "ELF"
	}
	if len(head) >= 2 && head[0] == 'M' && head[1] == 'Z' {
		return "PE"
	}
	if len(head) >= 4 {
		magic := binary.BigEndian.Uint32(head[:4])
		switch magic {
		case 0xfeedface, 0xfeedfacf, 0xcefaedfe, 0xcffaedfe, 0xcafebabe:
			return "Mach-O"
		}
	}
	if len(head) >= 4 && bytes.Equal(head[:4], []byte{'P', 'K', 0x03, 0x04}) {
		return "ZIP"
	}
	if len(head) >= 4 && bytes.Equal(head[:4], []byte{'%', 'P', 'D', 'F'}) {
		return "PDF"
	}
	return "unknown"
}

func inspectELF(path string, sections bool, result map[string]any) {
	f, err := elf.Open(path)
	if err != nil {
		result["error"] = err.Error()
		return
	}
	defer f.Close()

	result["class"] = f.Class.String()
	result["machine"] = f.Machine.String()
	result["type"] = f.Type.String()
	result["entry_point"] = fmt.Sprintf("0x%x", f.Entry)
	result["byte_order"] = f.ByteOrder.String()

	if sections {
		names := make([]string, 0, len(f.Sections))
		for _, s := range f.Sections {
			names = append(names, s.Name)
		}
		result["sections"] = names
	}
}

func inspectPE(path string, sections bool, result map[string]any) {
	f, err := pe.Open(path)
	if err != nil {
		result["error"] = err.Error()
		return
	}
	defer f.Close()

	var machineStr string
	switch f.Machine {
	case 0x014c:
		machineStr = "I386"
	case 0x8664:
		machineStr = "AMD64"
	case 0xaa64:
		machineStr = "ARM64"
	default:
		machineStr = fmt.Sprintf("0x%x", f.Machine)
	}
	result["machine"] = machineStr
	result["characteristics"] = fmt.Sprintf("0x%x", f.Characteristics)
	result["time_date_stamp"] = f.TimeDateStamp

	if sections {
		names := make([]string, 0, len(f.Sections))
		for _, s := range f.Sections {
			names = append(names, s.Name)
		}
		result["sections"] = names
	}
}

func inspectMachO(path string, osFile *os.File, sections bool, result map[string]any) {
	// Try fat binary first.
	fat, err := macho.NewFatFile(osFile)
	if err == nil {
		defer fat.Close()
		arches := make([]string, 0, len(fat.Arches))
		for _, a := range fat.Arches {
			arches = append(arches, a.Cpu.String())
		}
		result["arches"] = arches
		return
	}

	// Thin binary.
	f, err := macho.Open(path)
	if err != nil {
		result["error"] = err.Error()
		return
	}
	defer f.Close()

	result["cpu"] = f.Cpu.String()
	result["type"] = f.Type.String()

	if sections {
		names := make([]string, 0, len(f.Sections))
		for _, s := range f.Sections {
			names = append(names, s.Name)
		}
		result["sections"] = names
	}
}

func countZIPEntries(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()

	// Read up to 64KB and count PK local file header signatures.
	buf := make([]byte, 65536)
	n, _ := io.ReadFull(f, buf)
	buf = buf[:n]

	sig := []byte{'P', 'K', 0x03, 0x04}
	count := 0
	for i := 0; i+4 <= len(buf); i++ {
		if bytes.Equal(buf[i:i+4], sig) {
			count++
		}
	}
	return count
}
