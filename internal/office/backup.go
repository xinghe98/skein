package office

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	// MaxBackupFileBytes skips automatic backups for files larger than 50 MiB.
	MaxBackupFileBytes = 50 << 20
	// MaxBackupsPerFile retains up to 10 snapshots per original workspace file.
	MaxBackupsPerFile = 10
	// BackupsRelDir is the workspace-relative directory storing automatic snapshots.
	BackupsRelDir = ".skein/backups"
)

var (
	// ErrBackupFileTooLarge indicates the target file exceeds MaxBackupFileBytes.
	ErrBackupFileTooLarge = errors.New("file exceeds 50 MiB backup limit")
	// ErrBackupNotFound indicates no backup snapshot matched the requested BackupID.
	ErrBackupNotFound = errors.New("backup snapshot not found")
)

var (
	backupSeqCounter atomic.Uint64
	backupIndexMu    sync.Mutex
)

type backupIndexFile struct {
	Entries []protocol.WorkspaceBackupEntry `json:"entries"`
}

// CreateBackup atomically snapshots relPath inside workspaceRoot into
// <workspaceRoot>/.skein/backups/<sha256prefix>/<unixms>_<basename>, appends to the
// backup metadata index, and prunes older snapshots beyond MaxBackupsPerFile.
func CreateBackup(workspaceRoot, relPath, reason string) (protocol.WorkspaceBackupEntry, error) {
	backupIndexMu.Lock()
	defer backupIndexMu.Unlock()
	return createBackupLocked(workspaceRoot, relPath, reason)
}

func createBackupLocked(workspaceRoot, relPath, reason string) (protocol.WorkspaceBackupEntry, error) {
	absTarget, relSlash, err := ResolveWorkspacePath(workspaceRoot, relPath)
	if err != nil {
		return protocol.WorkspaceBackupEntry{}, err
	}
	if relSlash == "" {
		return protocol.WorkspaceBackupEntry{}, fmt.Errorf("%w: cannot back up workspace root directory", ErrInvalidWorkspacePath)
	}

	info, err := os.Stat(absTarget)
	if err != nil {
		return protocol.WorkspaceBackupEntry{}, fmt.Errorf("stat backup target %q: %w", relSlash, err)
	}
	if !info.Mode().IsRegular() {
		return protocol.WorkspaceBackupEntry{}, fmt.Errorf("%w: %q is not a regular file", ErrInvalidWorkspacePath, relSlash)
	}
	if info.Size() > MaxBackupFileBytes {
		return protocol.WorkspaceBackupEntry{}, fmt.Errorf("%w: %q (%d bytes)", ErrBackupFileTooLarge, relSlash, info.Size())
	}

	sum := sha256.Sum256([]byte(relSlash))
	prefix := hex.EncodeToString(sum[:8])
	now := time.Now().UTC()
	seq := backupSeqCounter.Add(1)
	safeBase := SanitizeFileName(path.Base(relSlash))
	backupFileName := fmt.Sprintf("%d_%d_%s", now.UnixMilli(), seq, safeBase)
	backupRel := path.Join(BackupsRelDir, prefix, backupFileName)

	backupAbs, _, err := resolveWorkspacePathInternal(workspaceRoot, backupRel, true)
	if err != nil {
		return protocol.WorkspaceBackupEntry{}, err
	}
	copiedBytes, err := copyFileAtomic(absTarget, backupAbs, 0o644)
	if err != nil {
		return protocol.WorkspaceBackupEntry{}, fmt.Errorf("copy backup %q: %w", relSlash, err)
	}

	entry := protocol.WorkspaceBackupEntry{
		ID:           fmt.Sprintf("bak_%s_%d_%d", prefix, now.UnixMilli(), seq),
		OriginalPath: relSlash,
		BackupPath:   backupRel,
		SizeBytes:    copiedBytes,
		CreatedAt:    now,
		Reason:       strings.TrimSpace(reason),
	}

	idx, err := loadBackupIndexLocked(workspaceRoot)
	if err != nil {
		return protocol.WorkspaceBackupEntry{}, err
	}
	idx.Entries = append(idx.Entries, entry)
	idx.Entries = pruneBackupsForPathLocked(workspaceRoot, idx.Entries, relSlash, MaxBackupsPerFile)

	if err := saveBackupIndexLocked(workspaceRoot, idx); err != nil {
		return protocol.WorkspaceBackupEntry{}, err
	}
	return entry, nil
}

// ListBackups returns recorded backups inside workspaceRoot sorted newest first,
// optionally filtered to filterRelPath.
func ListBackups(workspaceRoot, filterRelPath string) ([]protocol.WorkspaceBackupEntry, error) {
	backupIndexMu.Lock()
	defer backupIndexMu.Unlock()

	idx, err := loadBackupIndexLocked(workspaceRoot)
	if err != nil {
		return nil, err
	}

	normFilter := ""
	if strings.TrimSpace(filterRelPath) != "" {
		_, relSlash, err := ResolveWorkspacePath(workspaceRoot, filterRelPath)
		if err != nil {
			return nil, err
		}
		normFilter = relSlash
	}

	out := make([]protocol.WorkspaceBackupEntry, 0, len(idx.Entries))
	for _, entry := range idx.Entries {
		if normFilter != "" && entry.OriginalPath != normFilter {
			continue
		}
		backupAbs, _, err := resolveWorkspacePathInternal(workspaceRoot, entry.BackupPath, true)
		if err != nil {
			continue
		}
		if _, err := os.Stat(backupAbs); err != nil {
			continue
		}
		out = append(out, entry)
	}

	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

// RestoreBackup atomically restores the workspace file captured by backupID,
// taking a safety "pre_restore" backup of the current file first if it exists.
func RestoreBackup(workspaceRoot, backupID string) (protocol.WorkspaceRestoreBackupResult, error) {
	id := strings.TrimSpace(backupID)
	if id == "" {
		return protocol.WorkspaceRestoreBackupResult{}, fmt.Errorf("%w: empty backup_id", ErrInvalidWorkspacePath)
	}

	backupIndexMu.Lock()
	defer backupIndexMu.Unlock()

	idx, err := loadBackupIndexLocked(workspaceRoot)
	if err != nil {
		return protocol.WorkspaceRestoreBackupResult{}, err
	}

	var matched *protocol.WorkspaceBackupEntry
	for i := range idx.Entries {
		if idx.Entries[i].ID == id {
			e := idx.Entries[i]
			matched = &e
			break
		}
	}
	if matched == nil {
		return protocol.WorkspaceRestoreBackupResult{}, fmt.Errorf("%w: %s", ErrBackupNotFound, id)
	}

	targetAbs, targetRel, err := ResolveWorkspacePath(workspaceRoot, matched.OriginalPath)
	if err != nil {
		return protocol.WorkspaceRestoreBackupResult{}, err
	}
	backupAbs, backupRel, err := resolveWorkspacePathInternal(workspaceRoot, matched.BackupPath, true)
	if err != nil {
		return protocol.WorkspaceRestoreBackupResult{}, err
	}
	if !strings.HasPrefix(strings.ToLower(backupRel), strings.ToLower(BackupsRelDir)+"/") {
		return protocol.WorkspaceRestoreBackupResult{}, fmt.Errorf("%w: backup path outside backups dir", ErrRestrictedWorkspacePath)
	}
	if _, err := os.Stat(backupAbs); err != nil {
		return protocol.WorkspaceRestoreBackupResult{}, fmt.Errorf("%w: snapshot file missing (%v)", ErrBackupNotFound, err)
	}

	// Capture a safety snapshot of the existing file before overwriting it.
	if info, statErr := os.Stat(targetAbs); statErr == nil && info.Mode().IsRegular() && info.Size() <= MaxBackupFileBytes {
		_, _ = createBackupLocked(workspaceRoot, targetRel, "pre_restore")
	}

	if _, err := copyFileAtomic(backupAbs, targetAbs, 0o644); err != nil {
		return protocol.WorkspaceRestoreBackupResult{}, fmt.Errorf("restore backup %q -> %q: %w", id, targetRel, err)
	}

	return protocol.WorkspaceRestoreBackupResult{
		RestoredPath: targetRel,
		BackupID:     matched.ID,
	}, nil
}

func backupIndexPath(workspaceRoot string) (string, error) {
	absPath, _, err := resolveWorkspacePathInternal(workspaceRoot, path.Join(BackupsRelDir, "index.json"), true)
	return absPath, err
}

func loadBackupIndexLocked(workspaceRoot string) (backupIndexFile, error) {
	idxPath, err := backupIndexPath(workspaceRoot)
	if err != nil {
		return backupIndexFile{}, err
	}
	raw, err := os.ReadFile(idxPath)
	if errors.Is(err, os.ErrNotExist) {
		return backupIndexFile{}, nil
	}
	if err != nil {
		return backupIndexFile{}, fmt.Errorf("read backup index: %w", err)
	}
	var idx backupIndexFile
	if len(strings.TrimSpace(string(raw))) == 0 {
		return idx, nil
	}
	if err := json.Unmarshal(raw, &idx); err != nil {
		return backupIndexFile{}, fmt.Errorf("decode backup index: %w", err)
	}
	return idx, nil
}

func saveBackupIndexLocked(workspaceRoot string, idx backupIndexFile) error {
	idxPath, err := backupIndexPath(workspaceRoot)
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return fmt.Errorf("encode backup index: %w", err)
	}
	return writeFileAtomic(idxPath, raw, 0o644)
}

func pruneBackupsForPathLocked(
	workspaceRoot string,
	entries []protocol.WorkspaceBackupEntry,
	origPath string,
	maxKeep int,
) []protocol.WorkspaceBackupEntry {
	var matching []protocol.WorkspaceBackupEntry
	var others []protocol.WorkspaceBackupEntry
	for _, e := range entries {
		if e.OriginalPath == origPath {
			matching = append(matching, e)
		} else {
			others = append(others, e)
		}
	}
	if len(matching) <= maxKeep {
		return entries
	}

	sort.Slice(matching, func(i, j int) bool {
		if !matching[i].CreatedAt.Equal(matching[j].CreatedAt) {
			return matching[i].CreatedAt.After(matching[j].CreatedAt)
		}
		return matching[i].ID > matching[j].ID
	})

	kept := matching[:maxKeep]
	pruned := matching[maxKeep:]
	for _, old := range pruned {
		if oldAbs, _, err := resolveWorkspacePathInternal(workspaceRoot, old.BackupPath, true); err == nil {
			_ = os.Remove(oldAbs)
		}
	}
	return append(others, kept...)
}

func copyFileAtomic(srcPath, dstPath string, perm os.FileMode) (int64, error) {
	src, err := os.Open(srcPath)
	if err != nil {
		return 0, err
	}
	defer src.Close()

	dir := filepath.Dir(dstPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	tmp, err := os.CreateTemp(dir, ".skein-bak-*")
	if err != nil {
		return 0, err
	}
	tmpName := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpName)
		}
	}()

	n, err := io.Copy(tmp, src)
	if err != nil {
		_ = tmp.Close()
		return 0, err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return 0, err
	}
	if err := tmp.Close(); err != nil {
		return 0, err
	}
	if err := os.Rename(tmpName, dstPath); err != nil {
		return 0, err
	}
	success = true
	return n, nil
}
