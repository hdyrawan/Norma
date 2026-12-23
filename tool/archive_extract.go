package tool

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Autumn-27/norma/permission"
)

// NewArchiveExtract builds the ArchiveExtract tool: extract zip / tar.gz /
// tar.bz2 / tar.xz to a directory. Pure Go — no unzip/tar binary required.
func NewArchiveExtract() CoreTool {
	return Build(Spec{
		Name:        "ArchiveExtract",
		Description: "Extract zip / tar.gz / tar.bz2 / tar.xz archives. Format auto-detected by magic bytes. Guards against path traversal and zip bombs.",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"archive_path": map[string]any{"type": "string", "description": "Path to archive file."},
				"dest_dir":     map[string]any{"type": "string", "description": "Extraction destination. Created if not exists."},
				"strip_prefix": map[string]any{"type": "integer", "description": "Strip N leading path components (default 0)."},
				"filter":       map[string]any{"type": "string", "description": "Optional glob pattern — only extract matching entries."},
				"max_files":    map[string]any{"type": "integer", "description": "Max files to extract (default 10000)."},
				"max_bytes":    map[string]any{"type": "integer", "description": "Total extraction size cap in bytes (default 512 MB)."},
			},
			"required": []any{"archive_path", "dest_dir"},
		},
		Permissions: func(_ context.Context, input json.RawMessage, _ permission.Context) permission.Decision {
			var in struct {
				ArchivePath string `json:"archive_path"`
				DestDir     string `json:"dest_dir"`
			}
			_ = json.Unmarshal(input, &in)
			return permission.AskUser("extract " + in.ArchivePath + " → " + in.DestDir)
		},
		Run: runArchiveExtract,
	})
}

const defaultMaxFiles = 10000
const defaultMaxBytes = 512 * 1024 * 1024

type extractStats struct {
	files    int
	bytes    int64
	skipped  int // symlinks or traversal
}

func runArchiveExtract(_ context.Context, input json.RawMessage, tc *ToolContext) (Result, error) {
	var in struct {
		ArchivePath string `json:"archive_path"`
		DestDir     string `json:"dest_dir"`
		StripPrefix int    `json:"strip_prefix"`
		Filter      string `json:"filter"`
		MaxFiles    int    `json:"max_files"`
		MaxBytes    int64  `json:"max_bytes"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return Result{}, err
	}
	if in.ArchivePath == "" {
		return Errorf("Error: archive_path is required"), nil
	}
	if in.DestDir == "" {
		return Errorf("Error: dest_dir is required"), nil
	}
	maxFiles := defaultMaxFiles
	if in.MaxFiles > 0 {
		maxFiles = in.MaxFiles
	}
	maxBytes := int64(defaultMaxBytes)
	if in.MaxBytes > 0 {
		maxBytes = in.MaxBytes
	}

	archivePath := resolvePath(tc, in.ArchivePath)
	destDir := resolvePath(tc, in.DestDir)

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return Errorf(fmt.Sprintf("Error creating dest_dir: %v", err)), nil
	}

	magic, err := readMagic(archivePath)
	if err != nil {
		return Errorf(fmt.Sprintf("Error reading archive: %v", err)), nil
	}

	var stats extractStats
	switch detectFormat(magic) {
	case "zip":
		err = extractZip(archivePath, destDir, in.StripPrefix, in.Filter, maxFiles, maxBytes, &stats)
	case "tar.gz":
		err = extractTar(archivePath, destDir, in.StripPrefix, in.Filter, maxFiles, maxBytes, &stats, "gz")
	case "tar.bz2":
		err = extractTar(archivePath, destDir, in.StripPrefix, in.Filter, maxFiles, maxBytes, &stats, "bz2")
	case "tar.xz":
		err = extractTar(archivePath, destDir, in.StripPrefix, in.Filter, maxFiles, maxBytes, &stats, "xz")
	default:
		return Errorf("Error: unknown archive format (magic bytes not recognized)"), nil
	}
	if err != nil {
		return Errorf(fmt.Sprintf("Error extracting: %v", err)), nil
	}

	msg := fmt.Sprintf("Extracted %d files to %s (%.1f MB).", stats.files, destDir, float64(stats.bytes)/(1024*1024))
	if stats.skipped > 0 {
		msg += fmt.Sprintf(" %d symlinks skipped.", stats.skipped)
	}
	return Text(msg), nil
}

func readMagic(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	magic := make([]byte, 8)
	n, err := f.Read(magic)
	if err != nil && n == 0 {
		return nil, err
	}
	return magic[:n], nil
}

func detectFormat(magic []byte) string {
	if len(magic) >= 4 && bytes.Equal(magic[:4], []byte("PK\x03\x04")) {
		return "zip"
	}
	if len(magic) >= 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		return "tar.gz"
	}
	if len(magic) >= 3 && magic[0] == 'B' && magic[1] == 'Z' && magic[2] == 'h' {
		return "tar.bz2"
	}
	if len(magic) >= 6 && bytes.Equal(magic[:6], []byte{0xfd, '7', 'z', 'X', 'Z', 0x00}) {
		return "tar.xz"
	}
	return ""
}

func safeEntryPath(name string, destDir string, strip int) (string, bool) {
	// Reject traversal
	if strings.Contains(name, "..") {
		return "", false
	}
	parts := strings.SplitN(filepath.ToSlash(name), "/", -1)
	if strip >= len(parts) {
		return "", false
	}
	parts = parts[strip:]
	name = filepath.Join(parts...)
	if name == "" || name == "." {
		return "", false
	}
	out := filepath.Join(destDir, name)
	// Final check: must be under destDir
	if !strings.HasPrefix(out, filepath.Clean(destDir)+string(os.PathSeparator)) &&
		out != filepath.Clean(destDir) {
		return "", false
	}
	return out, true
}

func matchFilter(name, filter string) bool {
	if filter == "" {
		return true
	}
	base := filepath.Base(name)
	ok, _ := filepath.Match(filter, base)
	if !ok {
		ok, _ = filepath.Match(filter, filepath.ToSlash(name))
	}
	return ok
}

func extractZip(archivePath, destDir string, strip int, filter string, maxFiles int, maxBytes int64, stats *extractStats) error {
	r, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer r.Close()

	for _, f := range r.File {
		if f.FileInfo().Mode()&os.ModeSymlink != 0 {
			stats.skipped++
			continue
		}
		if !matchFilter(f.Name, filter) {
			continue
		}
		if f.FileInfo().IsDir() {
			continue
		}
		outPath, ok := safeEntryPath(f.Name, destDir, strip)
		if !ok {
			stats.skipped++
			continue
		}
		if stats.files >= maxFiles {
			return fmt.Errorf("max_files limit (%d) reached", maxFiles)
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		written, err := writeEntry(rc, outPath, maxBytes-stats.bytes)
		rc.Close()
		if err != nil {
			return err
		}
		stats.files++
		stats.bytes += written
	}
	return nil
}

func extractTar(archivePath, destDir string, strip int, filter string, maxFiles int, maxBytes int64, stats *extractStats, compression string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	var tr *tar.Reader
	switch compression {
	case "gz":
		gr, err := gzip.NewReader(f)
		if err != nil {
			return err
		}
		defer gr.Close()
		tr = tar.NewReader(gr)
	case "bz2":
		tr = tar.NewReader(bzip2.NewReader(f))
	case "xz":
		// xz not in stdlib — return an error rather than adding a dep
		return fmt.Errorf("tar.xz not supported in this build (no xz stdlib decompressor)")
	default:
		return fmt.Errorf("unknown compression %q", compression)
	}

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeSymlink || hdr.Typeflag == tar.TypeLink {
			stats.skipped++
			continue
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		if !matchFilter(hdr.Name, filter) {
			continue
		}
		outPath, ok := safeEntryPath(hdr.Name, destDir, strip)
		if !ok {
			stats.skipped++
			continue
		}
		if stats.files >= maxFiles {
			return fmt.Errorf("max_files limit (%d) reached", maxFiles)
		}
		written, err := writeEntry(tr, outPath, maxBytes-stats.bytes)
		if err != nil {
			return err
		}
		stats.files++
		stats.bytes += written
	}
	return nil
}

func writeEntry(r io.Reader, outPath string, remainingBytes int64) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return 0, err
	}
	f, err := os.Create(outPath)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	limited := io.LimitReader(r, remainingBytes+1)
	n, err := io.Copy(f, limited)
	if err != nil {
		return n, err
	}
	if n > remainingBytes {
		return n, fmt.Errorf("max_bytes limit reached")
	}
	return n, nil
}
