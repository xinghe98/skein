package office

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	maxTrackerTextSnapshotBytes = 512 << 10 // 512 KiB max inline text snapshot for unified diffs
	maxTrackerFullTextHashBytes = 2 << 20   // 2 MiB max full-stream text hash before tail-sampled hashing
	maxTrackerHashBytes         = 64 << 20  // 64 MiB hard cap
	fastSampleChunkBytes        = 8192      // 8 KiB head/tail sample chunk for binary & large files
	maxTrackerVisitedFiles      = 8000      // hard cap on tracked regular files per plain-folder workspace
	defaultArtifactListLimit    = 200
)

type fileFingerprint struct {
	Size            int64
	ModTimeUnixNano int64
	SHA256          string
	Binary          bool
	HeadText        string
}

// FolderTracker tracks file-system snapshots and diffs for plain local folder workspaces
// (non-Git directories), emitting unified text diffs alongside rich binary office metadata.
type FolderTracker struct {
	mu        sync.Mutex
	baselines map[string]map[string]fileFingerprint
}

// NewFolderTracker constructs an empty thread-safe FolderTracker.
func NewFolderTracker() *FolderTracker {
	return &FolderTracker{
		baselines: make(map[string]map[string]fileFingerprint),
	}
}

// CaptureBaseline walks workspaceRoot and records/resets its baseline snapshot.
func (ft *FolderTracker) CaptureBaseline(ctx context.Context, workspaceRoot string) error {
	key, rootAbs, err := normalizeTrackerRoot(workspaceRoot)
	if err != nil {
		return err
	}
	snap, err := scanWorkspaceFingerprints(ctx, rootAbs, nil)
	if err != nil {
		return err
	}
	ft.mu.Lock()
	ft.baselines[key] = snap
	ft.mu.Unlock()
	return nil
}

// ComputeDiff compares the current filesystem state of workspaceRoot against its recorded
// baseline snapshot (capturing a baseline lazily on first scan). It emits unified text
// patches for added/modified/deleted text files and rich binary DiffFileStat entries for
// binary office deliverables.
func (ft *FolderTracker) ComputeDiff(ctx context.Context, workspaceRoot string) (protocol.DiffUpdatedPayload, error) {
	key, rootAbs, err := normalizeTrackerRoot(workspaceRoot)
	if err != nil {
		return protocol.DiffUpdatedPayload{}, err
	}

	ft.mu.Lock()
	base, hasBase := ft.baselines[key]
	if hasBase {
		// Copy map reference entries so scanning happens lock-free.
		baseCopy := make(map[string]fileFingerprint, len(base))
		for k, v := range base {
			baseCopy[k] = v
		}
		base = baseCopy
	}
	ft.mu.Unlock()

	if !hasBase {
		snap, err := scanWorkspaceFingerprints(ctx, rootAbs, nil)
		if err != nil {
			return protocol.DiffUpdatedPayload{}, err
		}
		ft.mu.Lock()
		if _, exists := ft.baselines[key]; !exists {
			ft.baselines[key] = snap
		}
		ft.mu.Unlock()
		return protocol.DiffUpdatedPayload{}, nil
	}

	current, err := scanWorkspaceFingerprints(ctx, rootAbs, base)
	if err != nil {
		return protocol.DiffUpdatedPayload{}, err
	}

	latestBackupByPath := latestBackupMap(workspaceRoot, nil)

	pathSet := make(map[string]struct{}, len(base)+len(current))
	for p := range base {
		pathSet[p] = struct{}{}
	}
	for p := range current {
		pathSet[p] = struct{}{}
	}
	allPaths := make([]string, 0, len(pathSet))
	for p := range pathSet {
		allPaths = append(allPaths, p)
	}
	sort.Strings(allPaths)

	var (
		files          []protocol.DiffFileStat
		patchBuf       strings.Builder
		totalAdditions int
		totalDeletions int
	)

	for _, relPath := range allPaths {
		oldFP, existed := base[relPath]
		newFP, existsNow := current[relPath]

		var status string
		switch {
		case !existed && existsNow:
			status = "A"
		case existed && !existsNow:
			status = "D"
		case existed && existsNow:
			if oldFP.Size == newFP.Size && oldFP.SHA256 == newFP.SHA256 {
				continue
			}
			status = "M"
		default:
			continue
		}

		isBin := (existsNow && newFP.Binary) || (existed && oldFP.Binary)
		stat := protocol.DiffFileStat{
			Path:     relPath,
			Status:   status,
			Binary:   isBin,
			MimeType: protocol.DetectMimeTypeByPath(relPath),
			Category: protocol.ClassifyArtifactCategory(relPath),
			BackupID: latestBackupByPath[relPath],
		}
		if existsNow {
			stat.SizeBytes = newFP.Size
			mt := time.Unix(0, newFP.ModTimeUnixNano).UTC()
			stat.ModifiedAt = &mt
		} else {
			stat.SizeBytes = oldFP.Size
			mt := time.Unix(0, oldFP.ModTimeUnixNano).UTC()
			stat.ModifiedAt = &mt
		}

		if isBin {
			patchBuf.WriteString(formatBinaryPatchHeader(relPath, status))
		} else {
			oldText := ""
			newText := ""
			if existed {
				oldText = oldFP.HeadText
			}
			if existsNow {
				newText = newFP.HeadText
			}
			section, adds, dels := buildUnifiedTextPatch(relPath, status, oldText, newText)
			stat.Additions = adds
			stat.Deletions = dels
			totalAdditions += adds
			totalDeletions += dels
			patchBuf.WriteString(section)
		}

		files = append(files, stat)
	}

	return protocol.DiffUpdatedPayload{
		Patch:          patchBuf.String(),
		Files:          files,
		TotalAdditions: totalAdditions,
		TotalDeletions: totalDeletions,
	}, nil
}

// ListArtifacts enumerates files in workspaceRoot, enriches them with category, MIME,
// size, modified time, previewability, backup state, and diff status, filters by query
// and category, and ranks office deliverables and recently modified files first.
func (ft *FolderTracker) ListArtifacts(
	ctx context.Context,
	workspaceRoot, query, category string,
	limit int,
	backups []protocol.WorkspaceBackupEntry,
) (protocol.WorkspaceArtifactsResult, error) {
	key, rootAbs, err := normalizeTrackerRoot(workspaceRoot)
	if err != nil {
		return protocol.WorkspaceArtifactsResult{}, err
	}
	if limit <= 0 {
		limit = defaultArtifactListLimit
	}

	ft.mu.Lock()
	var base map[string]fileFingerprint
	if existing, ok := ft.baselines[key]; ok {
		base = make(map[string]fileFingerprint, len(existing))
		for k, v := range existing {
			base[k] = v
		}
	}
	ft.mu.Unlock()

	latestBackupByPath := latestBackupMap(workspaceRoot, backups)
	qLow := strings.ToLower(strings.TrimSpace(query))
	catLow := strings.ToLower(strings.TrimSpace(category))

	var matched []protocol.ArtifactInfo
	err = filepath.WalkDir(rootAbs, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		name := d.Name()
		if d.IsDir() {
			if p != rootAbs && shouldIgnoreTrackerDir(name) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if shouldIgnoreTrackerFile(name) {
			return nil
		}

		rel, relErr := filepath.Rel(rootAbs, p)
		if relErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		cat := protocol.ClassifyArtifactCategory(relSlash)
		if catLow != "" && !strings.EqualFold(cat, catLow) {
			return nil
		}
		if qLow != "" && !strings.Contains(strings.ToLower(relSlash), qLow) && !strings.Contains(strings.ToLower(name), qLow) {
			return nil
		}

		info, infoErr := d.Info()
		if infoErr != nil || !info.Mode().IsRegular() {
			return nil
		}

		status := ""
		if base != nil {
			oldFP, existed := base[relSlash]
			if !existed {
				status = "A"
			} else if oldFP.Size != info.Size() || oldFP.ModTimeUnixNano != info.ModTime().UnixNano() {
				if fp, fpErr := computeFileFingerprint(p, info); fpErr == nil && (fp.Size != oldFP.Size || fp.SHA256 != oldFP.SHA256) {
					status = "M"
				}
			}
		}

		latestBak := latestBackupByPath[relSlash]
		isBin := isLikelyBinaryFile(p, relSlash)
		previewable := protocol.IsPreviewableTableExt(relSlash) ||
			protocol.IsPreviewableDocExt(relSlash) ||
			protocol.IsPreviewableImageExt(relSlash)

		matched = append(matched, protocol.ArtifactInfo{
			Path:           relSlash,
			Name:           name,
			Category:       cat,
			MimeType:       protocol.DetectMimeTypeByPath(relSlash),
			SizeBytes:      info.Size(),
			Binary:         isBin,
			ModifiedAt:     info.ModTime().UTC(),
			Status:         status,
			HasBackup:      latestBak != "",
			LatestBackupID: latestBak,
			Previewable:    previewable,
		})
		return nil
	})
	if err != nil {
		return protocol.WorkspaceArtifactsResult{}, err
	}

	sort.Slice(matched, func(i, j int) bool {
		delivI := protocol.IsOfficeDeliverableExt(matched[i].Path)
		delivJ := protocol.IsOfficeDeliverableExt(matched[j].Path)
		if delivI != delivJ {
			return delivI
		}
		if !matched[i].ModifiedAt.Equal(matched[j].ModifiedAt) {
			return matched[i].ModifiedAt.After(matched[j].ModifiedAt)
		}
		return matched[i].Path < matched[j].Path
	})

	truncated := false
	if len(matched) > limit {
		matched = matched[:limit]
		truncated = true
	}

	return protocol.WorkspaceArtifactsResult{
		RootPath:  rootAbs,
		Artifacts: matched,
		Truncated: truncated,
	}, nil
}

func normalizeTrackerRoot(workspaceRoot string) (key, absRoot string, err error) {
	trimmed := strings.TrimSpace(workspaceRoot)
	if trimmed == "" {
		return "", "", fmt.Errorf("%w: empty workspace root", ErrInvalidWorkspacePath)
	}
	absRoot, err = filepath.Abs(trimmed)
	if err != nil {
		return "", "", err
	}
	resolved, err := evalSymlinksNearest(absRoot)
	if err == nil {
		absRoot = resolved
	}
	key = filepath.Clean(absRoot)
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	return key, absRoot, nil
}

func shouldIgnoreTrackerDir(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case ".git", ".skein", "node_modules", "vendor",
		".next", ".nuxt", ".svelte-kit", ".turbo",
		"dist", "build", "out", "target",
		".gradle", ".kotlin",
		".venv", "venv", "__pycache__", ".pytest_cache", ".mypy_cache", ".tox",
		".cache", "coverage",
		".idea", ".vscode",
		"pods", "deriveddata", "cmakefiles", ".externalnativebuild", ".cxx":
		return true
	default:
		return false
	}
}

func shouldIgnoreTrackerFile(name string) bool {
	low := strings.ToLower(name)
	if strings.HasPrefix(name, "~$") || strings.HasPrefix(low, ".~lock.") {
		return true
	}
	switch low {
	case ".ds_store", "thumbs.db", "desktop.ini":
		return true
	default:
		return false
	}
}

func scanWorkspaceFingerprints(ctx context.Context, rootAbs string, reuse map[string]fileFingerprint) (map[string]fileFingerprint, error) {
	snap := make(map[string]fileFingerprint)
	queue := []string{rootAbs}
	visited := 0

	for len(queue) > 0 && visited < maxTrackerVisitedFiles {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		curDir := queue[0]
		queue = queue[1:]

		entries, readErr := os.ReadDir(curDir)
		if readErr != nil {
			if curDir == rootAbs {
				return nil, readErr
			}
			continue
		}

		for _, d := range entries {
			if ctx != nil && ctx.Err() != nil {
				return nil, ctx.Err()
			}
			name := d.Name()
			fullPath := filepath.Join(curDir, name)
			if d.IsDir() {
				if !shouldIgnoreTrackerDir(name) {
					queue = append(queue, fullPath)
				}
				continue
			}
			if d.Type()&os.ModeSymlink != 0 {
				continue
			}
			if shouldIgnoreTrackerFile(name) {
				continue
			}
			rel, err := filepath.Rel(rootAbs, fullPath)
			if err != nil {
				continue
			}
			relSlash := filepath.ToSlash(rel)
			info, err := d.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			visited++
			if reuse != nil {
				if prev, ok := reuse[relSlash]; ok && prev.Size == info.Size() && prev.ModTimeUnixNano == info.ModTime().UnixNano() {
					snap[relSlash] = prev
					if visited >= maxTrackerVisitedFiles {
						break
					}
					continue
				}
			}
			fp, err := computeFileFingerprint(fullPath, info)
			if err != nil {
				continue
			}
			snap[relSlash] = fp
			if visited >= maxTrackerVisitedFiles {
				break
			}
		}
	}
	return snap, nil
}

func computeFileFingerprint(absPath string, info os.FileInfo) (fileFingerprint, error) {
	f, err := os.Open(absPath)
	if err != nil {
		return fileFingerprint{}, err
	}
	defer f.Close()

	size := info.Size()
	knownBin := isKnownBinaryExt(absPath)

	// Probe first 8 KiB to detect binary payloads without streaming hundreds of megabytes.
	var probe [fastSampleChunkBytes]byte
	probeN, probeErr := io.ReadFull(f, probe[:])
	if probeErr != nil && probeErr != io.EOF && probeErr != io.ErrUnexpectedEOF {
		return fileFingerprint{}, probeErr
	}
	headSlice := probe[:probeN]
	isBin := knownBin || bytesLookBinary(headSlice)

	// Fast sampled fingerprint for binary files (e.g. .apk, .xlsx, .pdf, .zip) and large (>2 MiB) text files:
	// hashes exact file length + head sample + tail 8 KiB sample (and captures 512 KiB head snapshot for large text).
	if isBin || size > maxTrackerFullTextHashBytes {
		h := sha256.New()
		fmt.Fprintf(h, "sz:%d\n", size)
		_, _ = h.Write(headSlice)

		headText := ""
		if !isBin {
			var head bytes.Buffer
			head.Write(headSlice)
			if head.Len() < maxTrackerTextSnapshotBytes {
				remain := maxTrackerTextSnapshotBytes - head.Len()
				extra := make([]byte, remain)
				n, rErr := io.ReadFull(f, extra)
				if rErr != nil && rErr != io.EOF && rErr != io.ErrUnexpectedEOF {
					return fileFingerprint{}, rErr
				}
				if n > 0 {
					head.Write(extra[:n])
					_, _ = h.Write(extra[:n])
				}
			}
			headText = head.String()
		}

		if size > int64(probeN) {
			tailOffset := size - fastSampleChunkBytes
			if tailOffset < int64(probeN) {
				tailOffset = int64(probeN)
			}
			var tail [fastSampleChunkBytes]byte
			if tn, tErr := f.ReadAt(tail[:], tailOffset); tn > 0 && (tErr == nil || tErr == io.EOF) {
				_, _ = h.Write(tail[:tn])
			}
		}

		return fileFingerprint{
			Size:            size,
			ModTimeUnixNano: info.ModTime().UnixNano(),
			SHA256:          hex.EncodeToString(h.Sum(nil)),
			Binary:          isBin,
			HeadText:        headText,
		}, nil
	}

	h := sha256.New()
	var head bytes.Buffer
	if probeN > 0 {
		_, _ = h.Write(headSlice)
		head.Write(headSlice)
	}
	total := int64(probeN)
	buf := make([]byte, 32*1024)

	for total < maxTrackerHashBytes {
		n, readErr := f.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			_, _ = h.Write(chunk)
			if head.Len() < maxTrackerTextSnapshotBytes {
				remain := maxTrackerTextSnapshotBytes - head.Len()
				if len(chunk) > remain {
					head.Write(chunk[:remain])
				} else {
					head.Write(chunk)
				}
			}
			total += int64(n)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return fileFingerprint{}, readErr
		}
	}

	return fileFingerprint{
		Size:            size,
		ModTimeUnixNano: info.ModTime().UnixNano(),
		SHA256:          hex.EncodeToString(h.Sum(nil)),
		Binary:          false,
		HeadText:        head.String(),
	}, nil
}

func isLikelyBinaryFile(absPath, relSlash string) bool {
	if isKnownBinaryExt(relSlash) {
		return true
	}
	f, err := os.Open(absPath)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 8192)
	n, _ := f.Read(buf)
	return bytesLookBinary(buf[:n])
}

func isKnownBinaryExt(filePath string) bool {
	if protocol.IsSystemOpenPreferredExt(filePath) {
		return true
	}
	ext := strings.ToLower(path.Ext(strings.ReplaceAll(filePath, `\`, "/")))
	switch ext {
	case ".xlsb", ".docm", ".pptm", ".sqlite", ".sqlite3", ".db", ".parquet",
		".exe", ".dll", ".so", ".dylib", ".bin", ".tar", ".gz", ".xz", ".bz2", ".zst",
		".zip", ".7z", ".rar", ".apk", ".aab", ".ap_", ".dex", ".ipa", ".jar", ".war", ".ear", ".class",
		".iso", ".dmg", ".pkg", ".msi", ".whl", ".pyc", ".pyo", ".o", ".a", ".lib", ".obj", ".pdb", ".wasm":
		return true
	default:
		return false
	}
}

func bytesLookBinary(sample []byte) bool {
	if len(sample) == 0 {
		return false
	}
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	if bytes.IndexByte(sample, 0) >= 0 {
		return true
	}
	// Trim up to 3 trailing bytes in case sample sliced mid UTF-8 rune.
	check := sample
	for trim := 0; trim < 4 && len(check) > 0; trim++ {
		if utf8.Valid(check) {
			return false
		}
		check = check[:len(check)-1]
	}
	return true
}

func latestBackupMap(workspaceRoot string, preloaded []protocol.WorkspaceBackupEntry) map[string]string {
	entries := preloaded
	if entries == nil {
		loaded, err := ListBackups(workspaceRoot, "")
		if err == nil {
			entries = loaded
		}
	}
	out := make(map[string]string, len(entries))
	// Entries from ListBackups are newest-first; if caller passed arbitrary order, sort newest-first.
	sorted := append([]protocol.WorkspaceBackupEntry(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool {
		if !sorted[i].CreatedAt.Equal(sorted[j].CreatedAt) {
			return sorted[i].CreatedAt.After(sorted[j].CreatedAt)
		}
		return sorted[i].ID > sorted[j].ID
	})
	for _, e := range sorted {
		if _, exists := out[e.OriginalPath]; !exists {
			out[e.OriginalPath] = e.ID
		}
	}
	return out
}

func formatBinaryPatchHeader(relPath, status string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\n", relPath, relPath)
	switch status {
	case "A":
		b.WriteString("new file mode 100644\n")
		fmt.Fprintf(&b, "Binary files /dev/null and b/%s differ\n", relPath)
	case "D":
		b.WriteString("deleted file mode 100644\n")
		fmt.Fprintf(&b, "Binary files a/%s and /dev/null differ\n", relPath)
	default:
		fmt.Fprintf(&b, "Binary files a/%s and b/%s differ\n", relPath, relPath)
	}
	return b.String()
}

func splitDiffLines(text string) []string {
	if text == "" {
		return nil
	}
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	norm = strings.TrimSuffix(norm, "\n")
	if norm == "" {
		return []string{""}
	}
	return strings.Split(norm, "\n")
}

func buildUnifiedTextPatch(relPath, status, oldText, newText string) (patch string, additions, deletions int) {
	oldLines := splitDiffLines(oldText)
	newLines := splitDiffLines(newText)

	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\n", relPath, relPath)
	switch status {
	case "A":
		b.WriteString("new file mode 100644\n")
		b.WriteString("--- /dev/null\n")
		fmt.Fprintf(&b, "+++ b/%s\n", relPath)
		if len(newLines) > 0 {
			fmt.Fprintf(&b, "@@ -0,0 +1,%d @@\n", len(newLines))
			for _, line := range newLines {
				b.WriteByte('+')
				b.WriteString(line)
				b.WriteByte('\n')
			}
			additions = len(newLines)
		}
		return b.String(), additions, 0

	case "D":
		b.WriteString("deleted file mode 100644\n")
		fmt.Fprintf(&b, "--- a/%s\n", relPath)
		b.WriteString("+++ /dev/null\n")
		if len(oldLines) > 0 {
			fmt.Fprintf(&b, "@@ -1,%d +0,0 @@\n", len(oldLines))
			for _, line := range oldLines {
				b.WriteByte('-')
				b.WriteString(line)
				b.WriteByte('\n')
			}
			deletions = len(oldLines)
		}
		return b.String(), 0, deletions

	default:
		fmt.Fprintf(&b, "--- a/%s\n", relPath)
		fmt.Fprintf(&b, "+++ b/%s\n", relPath)
		ops := diffLineOps(oldLines, newLines)
		for _, op := range ops {
			switch op.kind {
			case '+':
				additions++
			case '-':
				deletions++
			}
		}
		if additions == 0 && deletions == 0 {
			return b.String(), 0, 0
		}
		writeUnifiedHunks(&b, ops, 3)
		return b.String(), additions, deletions
	}
}

type lineDiffOp struct {
	kind byte // ' ', '-', '+'
	text string
}

func diffLineOps(a, b []string) []lineDiffOp {
	// Trim common prefix and suffix to keep the DP matrix tiny and fast.
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}

	midA := a[prefix : len(a)-suffix]
	midB := b[prefix : len(b)-suffix]

	var ops []lineDiffOp
	for i := 0; i < prefix; i++ {
		ops = append(ops, lineDiffOp{kind: ' ', text: a[i]})
	}

	// Guard DP memory for huge diffs (> 1500x1500 middle region): emit whole replace block.
	if len(midA)*len(midB) > 1_500_000 {
		for _, l := range midA {
			ops = append(ops, lineDiffOp{kind: '-', text: l})
		}
		for _, l := range midB {
			ops = append(ops, lineDiffOp{kind: '+', text: l})
		}
	} else {
		m, n := len(midA), len(midB)
		dp := make([][]int, m+1)
		for i := range dp {
			dp[i] = make([]int, n+1)
		}
		for i := m - 1; i >= 0; i-- {
			for j := n - 1; j >= 0; j-- {
				if midA[i] == midB[j] {
					dp[i][j] = dp[i+1][j+1] + 1
				} else if dp[i+1][j] >= dp[i][j+1] {
					dp[i][j] = dp[i+1][j]
				} else {
					dp[i][j] = dp[i][j+1]
				}
			}
		}
		i, j := 0, 0
		for i < m && j < n {
			if midA[i] == midB[j] {
				ops = append(ops, lineDiffOp{kind: ' ', text: midA[i]})
				i++
				j++
			} else if dp[i+1][j] >= dp[i][j+1] {
				ops = append(ops, lineDiffOp{kind: '-', text: midA[i]})
				i++
			} else {
				ops = append(ops, lineDiffOp{kind: '+', text: midB[j]})
				j++
			}
		}
		for ; i < m; i++ {
			ops = append(ops, lineDiffOp{kind: '-', text: midA[i]})
		}
		for ; j < n; j++ {
			ops = append(ops, lineDiffOp{kind: '+', text: midB[j]})
		}
	}

	for i := len(a) - suffix; i < len(a); i++ {
		ops = append(ops, lineDiffOp{kind: ' ', text: a[i]})
	}
	return ops
}

func writeUnifiedHunks(b *strings.Builder, ops []lineDiffOp, context int) {
	// Precompute 1-based old/new line numbers before each op.
	oldPos := make([]int, len(ops)+1)
	newPos := make([]int, len(ops)+1)
	o, n := 1, 1
	for i, op := range ops {
		oldPos[i] = o
		newPos[i] = n
		switch op.kind {
		case ' ':
			o++
			n++
		case '-':
			o++
		case '+':
			n++
		}
	}
	oldPos[len(ops)] = o
	newPos[len(ops)] = n

	i := 0
	for i < len(ops) {
		for i < len(ops) && ops[i].kind == ' ' {
			i++
		}
		if i >= len(ops) {
			break
		}
		start := max(0, i-context)
		end := i
		for end < len(ops) {
			if ops[end].kind != ' ' {
				end++
				continue
			}
			// Count consecutive context lines; merge hunks if gap <= 2*context.
			ctxRun := 0
			for end+ctxRun < len(ops) && ops[end+ctxRun].kind == ' ' {
				ctxRun++
			}
			if end+ctxRun >= len(ops) || ctxRun > 2*context {
				end = min(len(ops), end+context)
				break
			}
			end += ctxRun
		}

		oldCount, newCount := 0, 0
		for k := start; k < end; k++ {
			switch ops[k].kind {
			case ' ':
				oldCount++
				newCount++
			case '-':
				oldCount++
			case '+':
				newCount++
			}
		}
		oldStart := oldPos[start]
		newStart := newPos[start]
		if oldCount == 0 {
			oldStart = max(0, oldStart-1)
		}
		if newCount == 0 {
			newStart = max(0, newStart-1)
		}

		fmt.Fprintf(b, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
		for k := start; k < end; k++ {
			b.WriteByte(ops[k].kind)
			b.WriteString(ops[k].text)
			b.WriteByte('\n')
		}
		i = end
	}
}
