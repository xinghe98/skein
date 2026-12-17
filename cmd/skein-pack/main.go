// Command skein-pack creates deterministic, cross-platform update archives
// (.zip and .tar.gz) with guaranteed 0755 POSIX executable mode bits on every
// archived entry and atomic file replacement.
//
// Zero external dependencies (Go standard library only, CGO_ENABLED=0).
package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	formatZip   = "zip"
	formatTarGz = "tar.gz"

	executableEntryMode = 0o755
)

type packEntry struct {
	Name    string
	SrcPath string
}

type packOptions struct {
	Format  string
	OutPath string
	Entries []packEntry
}

type packSummary struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
}

type fileFlagList []string

func (f *fileFlagList) String() string {
	return strings.Join(*f, ",")
}

func (f *fileFlagList) Set(value string) error {
	*f = append(*f, value)
	return nil
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}

	opts, err := parseFlags(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	summary, err := packArchive(opts)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	raw, err := json.Marshal(summary)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: encode summary JSON: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintln(stdout, string(raw))
	return 0
}

func parseFlags(args []string, errOut io.Writer) (packOptions, error) {
	fs := flag.NewFlagSet("skein-pack", flag.ContinueOnError)
	fs.SetOutput(errOut)

	var (
		formatFlag string
		outFlag    string
		rawFiles   fileFlagList
	)
	fs.StringVar(&formatFlag, "format", "", "archive format: zip or tar.gz")
	fs.StringVar(&outFlag, "out", "", "output archive path (written atomically via <out>.tmp)")
	fs.Var(&rawFiles, "file", "file entry mapping <entryName>=<srcPath> (repeatable)")

	if err := fs.Parse(args); err != nil {
		return packOptions{}, err
	}
	if fs.NArg() > 0 {
		return packOptions{}, fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}

	normFormat, err := normalizeFormat(formatFlag)
	if err != nil {
		return packOptions{}, err
	}

	outPath := strings.TrimSpace(outFlag)
	if outPath == "" {
		return packOptions{}, errors.New("-out is required")
	}

	if len(rawFiles) == 0 {
		return packOptions{}, errors.New("at least one -file <name>=<srcPath> is required")
	}

	entries := make([]packEntry, 0, len(rawFiles))
	seen := make(map[string]struct{}, len(rawFiles))
	for _, spec := range rawFiles {
		idx := strings.IndexByte(spec, '=')
		if idx <= 0 || idx >= len(spec)-1 {
			return packOptions{}, fmt.Errorf("invalid -file %q (expected <name>=<srcPath>)", spec)
		}
		name := spec[:idx]
		srcPath := strings.TrimSpace(spec[idx+1:])
		if err := validateEntryName(name); err != nil {
			return packOptions{}, err
		}
		if srcPath == "" {
			return packOptions{}, fmt.Errorf("empty source path for entry %q", name)
		}
		folded := strings.ToLower(name)
		if _, dup := seen[folded]; dup {
			return packOptions{}, fmt.Errorf("duplicate archive entry name %q", name)
		}
		seen[folded] = struct{}{}
		entries = append(entries, packEntry{
			Name:    name,
			SrcPath: srcPath,
		})
	}

	// Deterministic entry order regardless of CLI argument order.
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name < entries[j].Name
	})

	return packOptions{
		Format:  normFormat,
		OutPath: outPath,
		Entries: entries,
	}, nil
}

func normalizeFormat(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case formatZip:
		return formatZip, nil
	case formatTarGz:
		return formatTarGz, nil
	default:
		return "", fmt.Errorf("unsupported -format %q (expected %q or %q)", raw, formatZip, formatTarGz)
	}
}

func validateEntryName(name string) error {
	if name == "" || strings.TrimSpace(name) != name {
		return fmt.Errorf("invalid archive entry name %q: must not be empty or have surrounding whitespace", name)
	}
	if name == "." || name == ".." {
		return fmt.Errorf("invalid archive entry name %q: relative traversal not allowed", name)
	}
	if strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("invalid archive entry name %q: path separators are not allowed", name)
	}
	if strings.Contains(name, "..") {
		return fmt.Errorf("invalid archive entry name %q: parent traversal '..' is not allowed", name)
	}
	for i := 0; i < len(name); i++ {
		ch := name[i]
		if ch < 0x20 || ch == 0x7f || strings.ContainsRune(`<>:"|?*`, rune(ch)) {
			return fmt.Errorf("invalid archive entry name %q: contains forbidden character", name)
		}
	}
	return nil
}

type resolvedEntry struct {
	Name    string
	SrcPath string
	Size    int64
	ModTime time.Time
}

func packArchive(opts packOptions) (packSummary, error) {
	normFormat, err := normalizeFormat(opts.Format)
	if err != nil {
		return packSummary{}, err
	}
	outPath := strings.TrimSpace(opts.OutPath)
	if outPath == "" {
		return packSummary{}, errors.New("output path must not be empty")
	}
	if len(opts.Entries) == 0 {
		return packSummary{}, errors.New("no entries to pack")
	}

	resolved := make([]resolvedEntry, 0, len(opts.Entries))
	seen := make(map[string]struct{}, len(opts.Entries))
	for _, entry := range opts.Entries {
		if err := validateEntryName(entry.Name); err != nil {
			return packSummary{}, err
		}
		folded := strings.ToLower(entry.Name)
		if _, dup := seen[folded]; dup {
			return packSummary{}, fmt.Errorf("duplicate archive entry name %q", entry.Name)
		}
		seen[folded] = struct{}{}

		info, statErr := os.Stat(entry.SrcPath)
		if statErr != nil {
			return packSummary{}, fmt.Errorf("stat source file for %q (%s): %w", entry.Name, entry.SrcPath, statErr)
		}
		if !info.Mode().IsRegular() {
			return packSummary{}, fmt.Errorf("source path for %q (%s) is not a regular file", entry.Name, entry.SrcPath)
		}

		// Deterministic UTC timestamp truncated to 2-second boundary so both
		// .zip (DOS timestamp granularity) and .tar.gz stay reproducible.
		mtime := info.ModTime().UTC().Truncate(2 * time.Second)
		if mtime.IsZero() {
			mtime = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
		}

		resolved = append(resolved, resolvedEntry{
			Name:    entry.Name,
			SrcPath: entry.SrcPath,
			Size:    info.Size(),
			ModTime: mtime,
		})
	}
	sort.Slice(resolved, func(i, j int) bool {
		return resolved[i].Name < resolved[j].Name
	})

	cleanOut := filepath.Clean(outPath)
	if absOut, absErr := filepath.Abs(cleanOut); absErr == nil {
		cleanOut = absOut
	}
	parentDir := filepath.Dir(cleanOut)
	if parentDir != "" && parentDir != "." {
		if mkErr := os.MkdirAll(parentDir, 0o755); mkErr != nil {
			return packSummary{}, fmt.Errorf("create output directory %q: %w", parentDir, mkErr)
		}
	}

	tmpPath := cleanOut + ".tmp"
	tmpFile, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return packSummary{}, fmt.Errorf("create temporary archive %q: %w", tmpPath, err)
	}

	renamed := false
	closed := false
	defer func() {
		if !closed {
			_ = tmpFile.Close()
		}
		if !renamed {
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	counter := &countingWriter{w: io.MultiWriter(tmpFile, hasher)}

	switch normFormat {
	case formatZip:
		err = writeZipArchive(counter, resolved)
	case formatTarGz:
		err = writeTarGzArchive(counter, resolved)
	default:
		err = fmt.Errorf("unsupported format %q", normFormat)
	}
	if err != nil {
		return packSummary{}, err
	}

	if syncErr := tmpFile.Sync(); syncErr != nil {
		return packSummary{}, fmt.Errorf("sync temporary archive %q: %w", tmpPath, syncErr)
	}
	closed = true
	if closeErr := tmpFile.Close(); closeErr != nil {
		return packSummary{}, fmt.Errorf("close temporary archive %q: %w", tmpPath, closeErr)
	}

	if renameErr := os.Rename(tmpPath, cleanOut); renameErr != nil {
		return packSummary{}, fmt.Errorf("atomically move %q to %q: %w", tmpPath, cleanOut, renameErr)
	}
	renamed = true

	return packSummary{
		Path:      cleanOut,
		SizeBytes: counter.n,
		SHA256:    hex.EncodeToString(hasher.Sum(nil)),
	}, nil
}

func writeZipArchive(dst io.Writer, entries []resolvedEntry) error {
	zw := zip.NewWriter(dst)
	for _, entry := range entries {
		hdr := &zip.FileHeader{
			Name:     entry.Name,
			Method:   zip.Deflate,
			Modified: entry.ModTime,
		}
		hdr.SetMode(os.FileMode(executableEntryMode))

		entryWriter, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			return fmt.Errorf("create zip entry %q: %w", entry.Name, err)
		}
		if err := copyRegularFile(entryWriter, entry.SrcPath, entry.Size); err != nil {
			_ = zw.Close()
			return fmt.Errorf("write zip entry %q: %w", entry.Name, err)
		}
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("finalize zip archive: %w", err)
	}
	return nil
}

func writeTarGzArchive(dst io.Writer, entries []resolvedEntry) error {
	gz, err := gzip.NewWriterLevel(dst, gzip.DefaultCompression)
	if err != nil {
		return fmt.Errorf("create gzip writer: %w", err)
	}

	// Use deterministic gzip header metadata (latest entry UTC mtime, Unix OS byte).
	var maxMtime time.Time
	for _, entry := range entries {
		if entry.ModTime.After(maxMtime) {
			maxMtime = entry.ModTime
		}
	}
	gz.ModTime = maxMtime
	gz.OS = 3 // Unix

	tw := tar.NewWriter(gz)
	for _, entry := range entries {
		hdr := &tar.Header{
			Typeflag: tar.TypeReg,
			Name:     entry.Name,
			Size:     entry.Size,
			Mode:     executableEntryMode,
			ModTime:  entry.ModTime,
			Uid:      0,
			Gid:      0,
			Uname:    "",
			Gname:    "",
		}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = tw.Close()
			_ = gz.Close()
			return fmt.Errorf("write tar header %q: %w", entry.Name, err)
		}
		if err := copyRegularFile(tw, entry.SrcPath, entry.Size); err != nil {
			_ = tw.Close()
			_ = gz.Close()
			return fmt.Errorf("write tar entry %q: %w", entry.Name, err)
		}
	}

	if err := tw.Close(); err != nil {
		_ = gz.Close()
		return fmt.Errorf("finalize tar stream: %w", err)
	}
	if err := gz.Close(); err != nil {
		return fmt.Errorf("finalize gzip stream: %w", err)
	}
	return nil
}

func copyRegularFile(dst io.Writer, srcPath string, expectedSize int64) error {
	f, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer f.Close()

	n, err := io.Copy(dst, f)
	if err != nil {
		return err
	}
	if n != expectedSize {
		return fmt.Errorf("source file size changed while packing (expected %d bytes, copied %d bytes)", expectedSize, n)
	}
	return nil
}
