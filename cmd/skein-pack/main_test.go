package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPackTarGzPreserves0755AndChecksum(t *testing.T) {
	tmpDir := t.TempDir()
	guiSrc := filepath.Join(tmpDir, "src-skein")
	daemonSrc := filepath.Join(tmpDir, "src-skeind")

	guiPayload := []byte("#!/bin/sh\necho skein-gui-binary\x00\x01\x02\x03")
	daemonPayload := []byte("#!/bin/sh\necho skein-daemon-binary\xff\xfe\xfd")

	if err := os.WriteFile(guiSrc, guiPayload, 0o644); err != nil {
		t.Fatalf("write guiSrc: %v", err)
	}
	if err := os.WriteFile(daemonSrc, daemonPayload, 0o600); err != nil {
		t.Fatalf("write daemonSrc: %v", err)
	}

	fixedTime := time.Date(2026, 6, 15, 12, 30, 44, 0, time.UTC)
	if err := os.Chtimes(guiSrc, fixedTime, fixedTime); err != nil {
		t.Fatalf("chtimes guiSrc: %v", err)
	}
	if err := os.Chtimes(daemonSrc, fixedTime, fixedTime); err != nil {
		t.Fatalf("chtimes daemonSrc: %v", err)
	}

	outPath := filepath.Join(tmpDir, "nested", "skein-desktop-linux-amd64.tar.gz")
	var stdout, stderr bytes.Buffer
	code := run([]string{
		"-format", "tar.gz",
		"-out", outPath,
		"-file", "skein=" + guiSrc,
		"-file", "skeind=" + daemonSrc,
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run() exited with %d, stderr=%s", code, stderr.String())
	}

	var summary packSummary
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &summary); err != nil {
		t.Fatalf("unmarshal stdout JSON %q: %v", stdout.String(), err)
	}

	rawArchive, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read archive: %v", err)
	}
	expectedSum := sha256.Sum256(rawArchive)
	expectedHex := hex.EncodeToString(expectedSum[:])

	if summary.Path != outPath {
		t.Fatalf("summary.Path = %q, want %q", summary.Path, outPath)
	}
	if summary.SizeBytes != int64(len(rawArchive)) {
		t.Fatalf("summary.SizeBytes = %d, want %d", summary.SizeBytes, len(rawArchive))
	}
	if summary.SHA256 != expectedHex {
		t.Fatalf("summary.SHA256 = %q, want %q", summary.SHA256, expectedHex)
	}
	if _, err := os.Stat(outPath + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("expected temporary file %q to be cleaned up", outPath+".tmp")
	}

	gz, err := gzip.NewReader(bytes.NewReader(rawArchive))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	got := make(map[string][]byte)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("tar.Next: %v", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			t.Fatalf("entry %q Typeflag = %v, want TypeReg", hdr.Name, hdr.Typeflag)
		}
		if hdr.Mode != 0o755 {
			t.Fatalf("entry %q Mode = %#o, want 0755", hdr.Name, hdr.Mode)
		}
		if hdr.FileInfo().Mode().Perm() != 0o755 {
			t.Fatalf("entry %q FileInfo perm = %#o, want 0755", hdr.Name, hdr.FileInfo().Mode().Perm())
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatalf("read tar entry %q: %v", hdr.Name, err)
		}
		got[hdr.Name] = data
	}

	if len(got) != 2 {
		t.Fatalf("archive entry count = %d, want 2", len(got))
	}
	if !bytes.Equal(got["skein"], guiPayload) {
		t.Fatalf("entry 'skein' payload mismatch")
	}
	if !bytes.Equal(got["skeind"], daemonPayload) {
		t.Fatalf("entry 'skeind' payload mismatch")
	}
}

func TestPackZipPreserves0755AndChecksum(t *testing.T) {
	tmpDir := t.TempDir()
	guiSrc := filepath.Join(tmpDir, "gui.exe")
	daemonSrc := filepath.Join(tmpDir, "daemon.exe")

	guiPayload := []byte("MZ-skein-windows-gui-payload")
	daemonPayload := []byte("MZ-skein-windows-daemon-payload")

	if err := os.WriteFile(guiSrc, guiPayload, 0o644); err != nil {
		t.Fatalf("write guiSrc: %v", err)
	}
	if err := os.WriteFile(daemonSrc, daemonPayload, 0o644); err != nil {
		t.Fatalf("write daemonSrc: %v", err)
	}

	outPath := filepath.Join(tmpDir, "skein-desktop-windows-amd64.zip")
	var stdout, stderr bytes.Buffer
	code := run([]string{
		"-format", "zip",
		"-out", outPath,
		"-file", "skein.exe=" + guiSrc,
		"-file", "skeind.exe=" + daemonSrc,
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run() exited with %d, stderr=%s", code, stderr.String())
	}

	var summary packSummary
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &summary); err != nil {
		t.Fatalf("unmarshal stdout JSON %q: %v", stdout.String(), err)
	}

	rawArchive, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read zip archive: %v", err)
	}
	expectedSum := sha256.Sum256(rawArchive)
	expectedHex := hex.EncodeToString(expectedSum[:])

	if summary.SizeBytes != int64(len(rawArchive)) {
		t.Fatalf("summary.SizeBytes = %d, want %d", summary.SizeBytes, len(rawArchive))
	}
	if summary.SHA256 != expectedHex {
		t.Fatalf("summary.SHA256 = %q, want %q", summary.SHA256, expectedHex)
	}
	if _, err := os.Stat(outPath + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("expected temporary file %q to be cleaned up", outPath+".tmp")
	}

	zr, err := zip.OpenReader(outPath)
	if err != nil {
		t.Fatalf("zip.OpenReader: %v", err)
	}
	defer zr.Close()

	got := make(map[string][]byte)
	for _, f := range zr.File {
		if f.Method != zip.Deflate {
			t.Fatalf("zip entry %q Method = %d, want Deflate", f.Name, f.Method)
		}
		if f.Mode().Perm() != 0o755 {
			t.Fatalf("zip entry %q Mode().Perm() = %#o, want 0755", f.Name, f.Mode().Perm())
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open zip entry %q: %v", f.Name, err)
		}
		data, readErr := io.ReadAll(rc)
		_ = rc.Close()
		if readErr != nil {
			t.Fatalf("read zip entry %q: %v", f.Name, readErr)
		}
		got[f.Name] = data
	}

	if len(got) != 2 {
		t.Fatalf("zip entry count = %d, want 2", len(got))
	}
	if !bytes.Equal(got["skein.exe"], guiPayload) {
		t.Fatalf("entry 'skein.exe' payload mismatch")
	}
	if !bytes.Equal(got["skeind.exe"], daemonPayload) {
		t.Fatalf("entry 'skeind.exe' payload mismatch")
	}
}

func TestPackDeterminismAcrossInputOrder(t *testing.T) {
	tmpDir := t.TempDir()
	aPath := filepath.Join(tmpDir, "a.bin")
	bPath := filepath.Join(tmpDir, "b.bin")
	if err := os.WriteFile(aPath, []byte("alpha-binary-content"), 0o644); err != nil {
		t.Fatalf("write a: %v", err)
	}
	if err := os.WriteFile(bPath, []byte("beta-binary-content"), 0o644); err != nil {
		t.Fatalf("write b: %v", err)
	}
	fixed := time.Date(2026, 5, 1, 8, 0, 0, 0, time.UTC)
	_ = os.Chtimes(aPath, fixed, fixed)
	_ = os.Chtimes(bPath, fixed, fixed)

	for _, format := range []string{"zip", "tar.gz"} {
		out1 := filepath.Join(tmpDir, "one."+format)
		out2 := filepath.Join(tmpDir, "two."+format)

		var s1, s2, e1, e2 bytes.Buffer
		if code := run([]string{"-format", format, "-out", out1, "-file", "skein=" + aPath, "-file", "skeind=" + bPath}, &s1, &e1); code != 0 {
			t.Fatalf("format=%s first run failed: %s", format, e1.String())
		}
		if code := run([]string{"-format", format, "-out", out2, "-file", "skeind=" + bPath, "-file", "skein=" + aPath}, &s2, &e2); code != 0 {
			t.Fatalf("format=%s second run failed: %s", format, e2.String())
		}

		b1, err := os.ReadFile(out1)
		if err != nil {
			t.Fatalf("read out1: %v", err)
		}
		b2, err := os.ReadFile(out2)
		if err != nil {
			t.Fatalf("read out2: %v", err)
		}
		if !bytes.Equal(b1, b2) {
			t.Fatalf("format=%s produced non-deterministic bytes across input orders", format)
		}
	}
}

func TestPackRejectsUnsafeEntryNames(t *testing.T) {
	tmpDir := t.TempDir()
	src := filepath.Join(tmpDir, "bin")
	if err := os.WriteFile(src, []byte("payload"), 0o644); err != nil {
		t.Fatalf("write src: %v", err)
	}

	badNames := []string{
		"../evil",
		"sub/file",
		`sub\file`,
		"..",
		".",
		"foo..bar",
		" leading",
		"trailing ",
		"C:skein.exe",
		"bad|name",
		"bad\x00name",
	}

	for _, bad := range badNames {
		outPath := filepath.Join(tmpDir, "should-not-exist.tar.gz")
		var stdout, stderr bytes.Buffer
		code := run([]string{
			"-format", "tar.gz",
			"-out", outPath,
			"-file", bad + "=" + src,
		}, &stdout, &stderr)
		if code == 0 {
			t.Fatalf("expected failure for unsafe entry name %q, but succeeded", bad)
		}
		if _, err := os.Stat(outPath); !os.IsNotExist(err) {
			t.Fatalf("output archive %q should not exist after rejecting %q", outPath, bad)
		}
		if _, err := os.Stat(outPath + ".tmp"); !os.IsNotExist(err) {
			t.Fatalf("temp archive %q should not exist after rejecting %q", outPath+".tmp", bad)
		}
	}
}

func TestPackValidationAndAtomicOverwrite(t *testing.T) {
	tmpDir := t.TempDir()
	src := filepath.Join(tmpDir, "bin")
	if err := os.WriteFile(src, []byte("v1"), 0o644); err != nil {
		t.Fatalf("write src: %v", err)
	}

	t.Run("duplicate entry names case-insensitive", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run([]string{
			"-format", "zip",
			"-out", filepath.Join(tmpDir, "dup.zip"),
			"-file", "skein=" + src,
			"-file", "Skein=" + src,
		}, &stdout, &stderr)
		if code == 0 {
			t.Fatalf("expected duplicate entry name error")
		}
		if !strings.Contains(stderr.String(), "duplicate") {
			t.Fatalf("stderr = %q, want mention of duplicate", stderr.String())
		}
	})

	t.Run("unsupported format", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run([]string{
			"-format", "7z",
			"-out", filepath.Join(tmpDir, "bad.7z"),
			"-file", "skein=" + src,
		}, &stdout, &stderr)
		if code == 0 {
			t.Fatalf("expected unsupported format error")
		}
	})

	t.Run("missing file mapping or directory source", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run([]string{
			"-format", "tar.gz",
			"-out", filepath.Join(tmpDir, "dir.tar.gz"),
			"-file", "skein=" + tmpDir,
		}, &stdout, &stderr)
		if code == 0 {
			t.Fatalf("expected error when packing a directory as source file")
		}
	})

	t.Run("atomic overwrite existing archive", func(t *testing.T) {
		outPath := filepath.Join(tmpDir, "overwrite.zip")
		if err := os.WriteFile(outPath, []byte("stale-content"), 0o644); err != nil {
			t.Fatalf("seed stale file: %v", err)
		}
		var stdout, stderr bytes.Buffer
		code := run([]string{
			"-format", "zip",
			"-out", outPath,
			"-file", "skein.exe=" + src,
		}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("overwrite run failed: %s", stderr.String())
		}
		var summary packSummary
		if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &summary); err != nil {
			t.Fatalf("unmarshal summary: %v", err)
		}
		if summary.SizeBytes <= 0 || len(summary.SHA256) != 64 {
			t.Fatalf("unexpected summary: %+v", summary)
		}
	})
}
