package gui

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	composerMaxAttachmentBytes = 20 * 1024 * 1024 // 20 MiB
)

type composerAttachmentInfo struct {
	Key       string
	BaseName  string
	RelPath   string
	Category  string
	SizeBytes int64
	Summary   string
	IsImage   bool
}

type clipboardPastePayload struct {
	Files     []string
	Images    [][]byte
	HTML      string
	PlainText string
}

func (app *App) isAttachStagingInFlight() bool {
	return app != nil && app.attachStagingCount > 0
}

type pendingStagedAttachmentOutcome struct {
	att  protocol.ContextAttachment
	info composerAttachmentInfo
	err  string
}

type pendingArtifactsOutcome struct {
	scopeKey  string
	artifacts []protocol.ArtifactInfo
	err       string
}

type pendingPreviewOutcome struct {
	path     string
	category string
	sheet    string
	offset   int
	table    *protocol.WorkspaceTablePreview
	img      ui.ImageSource
	err      string
}

type pendingBackupsOutcome struct {
	targetPath string
	backups    []protocol.WorkspaceBackupEntry
	err        string
}

type pendingBackupRestoreOutcome struct {
	backupID     string
	restoredPath string
	err          string
}

type pendingMemoriesListOutcome struct {
	projectID string
	records   []protocol.MemoryRecord
	err       string
}

type pendingMemoryMutateOutcome struct {
	projectID string
	key       string
	deleted   bool
	err       string
}

type pendingToolchainOutcome struct {
	hostID string
	report *protocol.OfficeToolchainReport
	err    string
}

type pendingRemoteFileActionOutcome struct {
	openPath  string
	savedPath string
	name      string
	err       string
}

type pendingOfficeBatch struct {
	pickedFiles       []string
	stagedAttachments []pendingStagedAttachmentOutcome
	stagingDoneCount  int
	artifacts         *pendingArtifactsOutcome
	preview           *pendingPreviewOutcome
	backups           *pendingBackupsOutcome
	backupRestore     *pendingBackupRestoreOutcome
	memoriesList      []pendingMemoriesListOutcome
	memoryMutate      []pendingMemoryMutateOutcome
	toolchain         *pendingToolchainOutcome
	pushStatus        *pendingPushStatusOutcome
	remoteFileActions []pendingRemoteFileActionOutcome
}

func (app *App) drainPendingOfficeResults() {
	app.officeMu.Lock()
	batch := app.pendingOffice
	app.pendingOffice = pendingOfficeBatch{}
	app.officeMu.Unlock()

	composerChanged := false
	officeChanged := false
	settingsChanged := false

	if len(batch.pickedFiles) > 0 {
		app.handleDroppedLocalFiles(batch.pickedFiles)
		composerChanged = true
	}

	if batch.stagingDoneCount > 0 {
		app.attachStagingCount -= batch.stagingDoneCount
		if app.attachStagingCount < 0 {
			app.attachStagingCount = 0
		}
		composerChanged = true
	}
	stagedAdded := 0
	lastStagedName := ""
	var stagedImageOrdinals []int
	for _, st := range batch.stagedAttachments {
		if st.err != "" {
			app.showToastError(st.err)
			continue
		}
		app.addComposerAttachment(st.att, st.info)
		if protocol.IsImageContextAttachment(st.att) {
			if ord := protocol.ImageAttachmentOrdinalByPath(app.composerAttachments, st.att.Path); ord > 0 {
				stagedImageOrdinals = append(stagedImageOrdinals, ord)
			}
		}
		stagedAdded++
		lastStagedName = st.info.BaseName
		composerChanged = true
	}
	if len(stagedImageOrdinals) > 0 {
		app.insertComposerImageMentions(stagedImageOrdinals)
	}
	if stagedAdded == 1 {
		app.showToastSuccess(app.msgs().ComposerAttachmentAddedToast(lastStagedName))
	} else if stagedAdded > 1 {
		app.showToastSuccess(app.msgs().ComposerAttachmentsAddedCountToast(stagedAdded))
	}

	if batch.artifacts != nil {
		res := batch.artifacts
		if res.scopeKey == "" || res.scopeKey == app.artifactsScopeKey {
			app.artifactsLoading = false
			app.artifactsErr = res.err
			if res.err == "" {
				app.artifactsList = res.artifacts
			}
			officeChanged = true
		}
	}

	if batch.preview != nil {
		res := batch.preview
		if res.path == app.previewPath {
			app.previewLoading = false
			app.previewErr = res.err
			if res.err == "" {
				app.previewTable = res.table
				if res.table != nil && res.table.ActiveSheet != "" {
					app.previewSheet = res.table.ActiveSheet
				}
				app.previewOffsetRow = res.offset
				app.previewImage = res.img
				app.previewMarkdownTable = nil
			}
			officeChanged = true
		}
	}

	if batch.backups != nil {
		res := batch.backups
		if res.targetPath == app.backupsTargetPath {
			app.backupsLoading = false
			app.backupsErr = res.err
			if res.err == "" {
				app.backupsList = res.backups
			}
			officeChanged = true
		}
	}

	if batch.backupRestore != nil {
		res := batch.backupRestore
		app.backupsRestoringID = ""
		if res.err != "" {
			app.showToastError(res.err)
		} else {
			app.showToastSuccess(app.msgs().ArtifactsBackupRestoredToast(res.restoredPath))
			app.ensureArtifactsLoaded(true)
			if app.previewOpen && app.previewPath != "" && strings.EqualFold(cleanSlashPath(app.previewPath), cleanSlashPath(res.restoredPath)) {
				app.openArtifactPreview(app.previewPath, app.previewCategory)
			}
		}
		officeChanged = true
	}

	for _, ml := range batch.memoriesList {
		if app.projectMemoriesLoading == nil {
			app.projectMemoriesLoading = make(map[string]bool)
		}
		if app.projectMemoriesErr == nil {
			app.projectMemoriesErr = make(map[string]string)
		}
		if app.projectMemories == nil {
			app.projectMemories = make(map[string][]protocol.MemoryRecord)
		}
		app.projectMemoriesLoading[ml.projectID] = false
		app.projectMemoriesErr[ml.projectID] = ml.err
		if ml.err == "" {
			app.projectMemories[ml.projectID] = ml.records
		}
		settingsChanged = true
	}

	for _, mm := range batch.memoryMutate {
		app.memorySaving = false
		if mm.err != "" {
			app.showToastError(mm.err)
		} else {
			if mm.deleted {
				app.showToastSuccess(app.msgs().SettingsProjectMemoryDeletedToast(mm.key))
			} else {
				app.showToastSuccess(app.msgs().SettingsProjectMemorySavedToast(mm.key))
				ensureString(&app.memoryKeyDraft).Set("")
				ensureString(&app.memoryContentDraft).Set("")
			}
			app.refreshProjectMemoriesAsync(mm.projectID, true)
		}
		settingsChanged = true
	}

	if batch.toolchain != nil {
		app.officeToolchainLoading = false
		app.officeToolchainErr = batch.toolchain.err
		app.officeToolchainHostID = batch.toolchain.hostID
		if batch.toolchain.err == "" {
			app.officeToolchain = batch.toolchain.report
		}
		settingsChanged = true
	}

	if batch.pushStatus != nil {
		app.pushStatusLoading = false
		app.pushStatusErr = batch.pushStatus.err
		app.pushStatusHostID = batch.pushStatus.hostID
		if batch.pushStatus.err == "" {
			app.pushStatus = batch.pushStatus.status
		}
		settingsChanged = true
	}

	for _, rfa := range batch.remoteFileActions {
		if rfa.err != "" {
			app.showToastError(app.msgs().MarkdownLinkSystemOpenFailed(rfa.name, rfa.err))
			continue
		}
		if rfa.openPath != "" {
			if err := app.openPathWithSystemApp(rfa.openPath); err != nil {
				app.showToastError(app.msgs().MarkdownLinkSystemOpenFailed(rfa.name, err.Error()))
			}
		} else if rfa.savedPath != "" {
			app.showToastSuccess(app.msgs().MarkdownLinkSavedCopyToast(rfa.savedPath))
		}
	}

	if composerChanged {
		app.notifyComposer()
	}
	if officeChanged {
		app.notifyOffice()
		app.notifyDiff()
	}
	if settingsChanged {
		app.notifySettings()
	}
}

func (app *App) allocateComposerAttachmentKey(candidate, content string) (string, bool) {
	candidate = strings.TrimSpace(candidate)
	if candidate == "" {
		return "", false
	}
	used := make(map[string]protocol.ContextAttachment, len(app.composerAttachments))
	for _, existing := range app.composerAttachments {
		if k := strings.TrimSpace(existing.Path); k != "" {
			used[k] = existing
		}
	}
	if existing, exists := used[candidate]; !exists {
		return candidate, false
	} else if existing.Content == content {
		return candidate, true
	}

	cleanSlash := strings.ReplaceAll(candidate, "\\", "/")
	dir := ""
	base := cleanSlash
	if idx := strings.LastIndex(cleanSlash, "/"); idx >= 0 {
		dir = cleanSlash[:idx+1]
		base = cleanSlash[idx+1:]
	}
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if stem == "" {
		stem = base
		ext = ""
	}
	for n := 2; ; n++ {
		next := fmt.Sprintf("%s%s-%d%s", dir, stem, n, ext)
		if existing, exists := used[next]; !exists {
			return next, false
		} else if existing.Content == content {
			return next, true
		}
	}
}

func (app *App) addComposerAttachment(att protocol.ContextAttachment, info composerAttachmentInfo) {
	key := strings.TrimSpace(att.Path)
	if key == "" {
		return
	}
	if app.composerAttachmentMeta == nil {
		app.composerAttachmentMeta = make(map[string]composerAttachmentInfo)
	}
	if info.Key == "" {
		info.Key = key
	}
	if info.BaseName == "" {
		info.BaseName = path.Base(strings.ReplaceAll(key, "\\", "/"))
	}
	if info.RelPath == "" {
		info.RelPath = key
	}
	if info.Category == "" {
		info.Category = protocol.ClassifyArtifactCategory(key)
	}
	for i, existing := range app.composerAttachments {
		if strings.TrimSpace(existing.Path) == key {
			app.composerAttachments[i] = att
			app.composerAttachmentMeta[key] = info
			app.syncCurrentComposerDraftInMemory()
			app.notifyComposer()
			return
		}
	}
	app.composerAttachments = append(app.composerAttachments, att)
	app.composerAttachmentMeta[key] = info
	app.syncCurrentComposerDraftInMemory()
	app.notifyComposer()
}

func (app *App) removeComposerAttachment(pathKey string) {
	pathKey = strings.TrimSpace(pathKey)
	if pathKey == "" || len(app.composerAttachments) == 0 {
		return
	}
	removedImageOrdinal := protocol.ImageAttachmentOrdinalByPath(app.composerAttachments, pathKey)
	filtered := app.composerAttachments[:0]
	for _, a := range app.composerAttachments {
		if strings.TrimSpace(a.Path) == pathKey {
			continue
		}
		filtered = append(filtered, a)
	}
	app.composerAttachments = filtered
	if app.composerAttachmentMeta != nil {
		delete(app.composerAttachmentMeta, pathKey)
	}
	if removedImageOrdinal > 0 {
		app.removeComposerImageMentionAndRenumber(removedImageOrdinal)
	}
	app.syncCurrentComposerDraftInMemory()
	app.notifyComposer()
	app.notifyOverlay()
}

func (app *App) clearComposerAttachments() {
	if len(app.composerAttachments) == 0 && len(app.composerAttachmentMeta) == 0 {
		return
	}
	app.composerAttachments = nil
	if app.composerAttachmentMeta != nil {
		clear(app.composerAttachmentMeta)
	}
	app.notifyComposer()
}

func (app *App) mergeComposerAttachments(th *threadItem, text string) []protocol.ContextAttachment {
	extracted := app.extractPromptAttachments(th, text)
	if len(app.composerAttachments) == 0 {
		return extracted
	}
	out := make([]protocol.ContextAttachment, 0, len(app.composerAttachments)+len(extracted))
	seen := make(map[string]bool, len(app.composerAttachments)+len(extracted))
	addUnique := func(a protocol.ContextAttachment) {
		k := strings.ToLower(strings.TrimSpace(a.Kind)) + "|" + strings.TrimSpace(a.Path)
		if strings.TrimSpace(a.Path) == "" || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, a)
	}
	for _, a := range app.composerAttachments {
		addUnique(a)
	}
	for _, a := range extracted {
		addUnique(a)
	}
	return out
}

// -----------------------------------------------------------------------------
// Cross-platform OS Open / Reveal / Save / File Picker Wrappers
// -----------------------------------------------------------------------------

func (app *App) openPathWithSystemApp(targetPath string) error {
	targetPath = strings.TrimSpace(targetPath)
	if targetPath == "" {
		return fmt.Errorf("empty path")
	}
	if app.systemOpenLauncher != nil {
		return app.systemOpenLauncher(targetPath)
	}
	if app.headless {
		return nil
	}
	return openPathWithSystemAppOS(targetPath)
}

func (app *App) revealPathInFileManager(targetPath string) error {
	targetPath = strings.TrimSpace(targetPath)
	if targetPath == "" {
		return fmt.Errorf("empty path")
	}
	if app.revealLauncher != nil {
		return app.revealLauncher(targetPath)
	}
	if app.headless {
		return nil
	}
	return revealPathInFileManagerOS(targetPath)
}

func (app *App) saveCopyViaDialog(srcPath, defaultName string) (string, error) {
	if app.saveCopyFunc != nil {
		return app.saveCopyFunc(srcPath, defaultName)
	}
	if app.headless {
		return "", nil
	}
	return mygo.Dialog.SaveCopy(srcPath, defaultName)
}

func (app *App) saveBytesViaDialog(defaultName string, data []byte) (string, error) {
	if app.saveBytesFunc != nil {
		return app.saveBytesFunc(defaultName, data)
	}
	if app.headless {
		return "", nil
	}
	dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      app.window(),
		DefaultPath: defaultName,
	})
	if err != nil || strings.TrimSpace(dest) == "" {
		return "", err
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		return "", err
	}
	return dest, nil
}

func (app *App) pickFilesViaDialog(ctx context.Context, opts mygo.OpenDialogOptions) ([]string, error) {
	if app.filePickerFunc != nil {
		return app.filePickerFunc(ctx, opts)
	}
	if app.headless {
		return nil, nil
	}
	return mygo.Dialog.Open(opts)
}

func (app *App) resolveWorkspaceScope() (hostID, projectID, worktreeID, rootPath string, isLocal bool) {
	th := app.activeThread()
	pg := app.activeProject()

	if th != nil {
		hostID = strings.TrimSpace(th.HostID)
		projectID = strings.TrimSpace(th.ProjectID)
		worktreeID = strings.TrimSpace(th.WorktreeID)
		rootPath = strings.TrimSpace(th.WorktreePath)
		if rootPath == "" && th.SourceContext != nil {
			rootPath = strings.TrimSpace(th.SourceContext.WorktreePath)
			if rootPath == "" {
				rootPath = strings.TrimSpace(th.SourceContext.RepoRoot)
			}
		}
		if pg == nil && projectID != "" {
			pg = app.projectByID(projectID)
		}
	}
	if pg != nil {
		if hostID == "" {
			hostID = strings.TrimSpace(pg.HostID)
		}
		if projectID == "" {
			projectID = strings.TrimSpace(pg.ID)
		}
		if rootPath == "" {
			rootPath = strings.TrimSpace(pg.RootPath)
		}
	}

	if hs, ok := app.activeHostState(); ok {
		isLocal = isLocalHostState(hs)
	} else {
		isLocal = hostID == "" || hostID == "host-local" || (th != nil && strings.EqualFold(th.HostCapsule, "local")) || (pg != nil && strings.EqualFold(pg.HostCapsule, "local"))
	}
	return hostID, projectID, worktreeID, rootPath, isLocal
}

func (app *App) resolveWorkspaceLocalFilePath(relOrAbs string) (string, bool) {
	relOrAbs = strings.TrimSpace(relOrAbs)
	if relOrAbs == "" {
		return "", false
	}
	_, _, _, rootPath, isLocal := app.resolveWorkspaceScope()
	if !isLocal {
		return "", false
	}
	cleanSlash := cleanSlashPath(relOrAbs)
	if isSlashAbsPath(cleanSlash) {
		native := filepath.FromSlash(cleanSlash)
		return native, true
	}
	if strings.HasPrefix(cleanSlash, "../") || cleanSlash == ".." {
		return "", false
	}
	if rootPath == "" {
		return "", false
	}
	rootNative := filepath.Clean(filepath.FromSlash(rootPath))
	joined := filepath.Clean(filepath.Join(rootNative, filepath.FromSlash(strings.TrimPrefix(cleanSlash, "./"))))
	relCheck, err := filepath.Rel(rootNative, joined)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", false
	}
	return joined, true
}

func (app *App) openWorkspaceFileWithSystemApp(relPath string) {
	relPath = strings.TrimSpace(relPath)
	if relPath == "" {
		return
	}
	name := path.Base(strings.ReplaceAll(relPath, "\\", "/"))
	if localPath, ok := app.resolveWorkspaceLocalFilePath(relPath); ok {
		if err := app.openPathWithSystemApp(localPath); err != nil {
			app.showToastError(app.msgs().MarkdownLinkSystemOpenFailed(name, err.Error()))
		}
		return
	}
	if app.pool == nil {
		app.showToastError(app.msgs().MarkdownLinkSystemOpenFailed(name, "file not available locally"))
		return
	}
	hostID, projID, wtID, _, _ := app.resolveWorkspaceScope()
	if !app.hasLivePoolHost(hostID) {
		app.showToastError(app.msgs().RemoteHostDisconnectedErr())
		return
	}
	resolvedHost := app.resolvePoolHostID(hostID)
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 25*time.Second)
		defer cancel()
		data, _, err := app.pool.ReadWorkspaceFileAll(ctx, resolvedHost, projID, wtID, relPath, composerMaxAttachmentBytes)
		var out pendingRemoteFileActionOutcome
		out.name = name
		if err != nil {
			out.err = err.Error()
		} else {
			tmpDir := filepath.Join(os.TempDir(), "skein-preview")
			if mkErr := os.MkdirAll(tmpDir, 0o755); mkErr != nil {
				out.err = mkErr.Error()
			} else {
				dst := filepath.Join(tmpDir, name)
				if wErr := os.WriteFile(dst, data, 0o600); wErr != nil {
					out.err = wErr.Error()
				} else {
					out.openPath = dst
				}
			}
		}
		app.officeMu.Lock()
		app.pendingOffice.remoteFileActions = append(app.pendingOffice.remoteFileActions, out)
		app.officeMu.Unlock()
		app.invalidateUI()
	}()
}

func (app *App) revealWorkspaceFileInFolder(relPath string) {
	relPath = strings.TrimSpace(relPath)
	if relPath == "" {
		return
	}
	name := path.Base(strings.ReplaceAll(relPath, "\\", "/"))
	localPath, ok := app.resolveWorkspaceLocalFilePath(relPath)
	if !ok {
		app.showToastError(app.msgs().MarkdownLinkSystemOpenFailed(name, "reveal requires local host"))
		return
	}
	if err := app.revealPathInFileManager(localPath); err != nil {
		app.showToastError(app.msgs().MarkdownLinkSystemOpenFailed(name, err.Error()))
	}
}

func (app *App) saveWorkspaceFileCopy(relPath string) {
	relPath = strings.TrimSpace(relPath)
	if relPath == "" {
		return
	}
	name := path.Base(strings.ReplaceAll(relPath, "\\", "/"))
	if localPath, ok := app.resolveWorkspaceLocalFilePath(relPath); ok {
		if app.saveCopyFunc != nil || app.headless {
			dest, err := app.saveCopyViaDialog(localPath, name)
			if err != nil {
				app.showToastError(app.msgs().MarkdownLinkSystemOpenFailed(name, err.Error()))
			} else if dest != "" {
				app.showToastSuccess(app.msgs().MarkdownLinkSavedCopyToast(dest))
			}
			return
		}
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			dest, err := app.saveCopyViaDialog(localPath, name)
			var out pendingRemoteFileActionOutcome
			out.name = name
			if err != nil {
				out.err = err.Error()
			} else if dest != "" {
				out.savedPath = dest
			}
			if out.err != "" || out.savedPath != "" {
				app.officeMu.Lock()
				app.pendingOffice.remoteFileActions = append(app.pendingOffice.remoteFileActions, out)
				app.officeMu.Unlock()
				app.invalidateUI()
			}
		}()
		return
	}

	if app.pool == nil {
		return
	}
	hostID, projID, wtID, _, _ := app.resolveWorkspaceScope()
	if !app.hasLivePoolHost(hostID) {
		app.showToastError(app.msgs().RemoteHostDisconnectedErr())
		return
	}
	resolvedHost := app.resolvePoolHostID(hostID)
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 25*time.Second)
		defer cancel()
		data, _, err := app.pool.ReadWorkspaceFileAll(ctx, resolvedHost, projID, wtID, relPath, composerMaxAttachmentBytes)
		var out pendingRemoteFileActionOutcome
		out.name = name
		if err != nil {
			out.err = err.Error()
		} else {
			dest, saveErr := app.saveBytesViaDialog(name, data)
			if saveErr != nil {
				out.err = saveErr.Error()
			} else if dest != "" {
				out.savedPath = dest
			}
		}
		if out.err != "" || out.savedPath != "" {
			app.officeMu.Lock()
			app.pendingOffice.remoteFileActions = append(app.pendingOffice.remoteFileActions, out)
			app.officeMu.Unlock()
			app.invalidateUI()
		}
	}()
}

// -----------------------------------------------------------------------------
// OS File Drop, File Picker, and Clipboard Image / Table Paste
// -----------------------------------------------------------------------------

func (app *App) handleDroppedLocalFiles(files []string) {
	if len(files) == 0 {
		return
	}
	hostID, projID, wtID, rootPath, isLocal := app.resolveWorkspaceScope()
	m := app.msgs()
	addedCount := 0
	lastAddedName := ""
	var insertedImageOrdinals []int

	for _, rawPath := range files {
		localPath := strings.TrimSpace(rawPath)
		if localPath == "" {
			continue
		}
		base := filepath.Base(localPath)
		info, err := os.Stat(localPath)
		if err != nil {
			app.showToastError(m.MarkdownLinkSystemOpenFailed(base, err.Error()))
			continue
		}
		if info.IsDir() {
			continue
		}
		if info.Size() > composerMaxAttachmentBytes {
			app.showToastError(m.ComposerAttachmentTooLargeErr(base))
			continue
		}

		mimeType := protocol.DetectMimeTypeByPath(localPath)
		category := protocol.ClassifyArtifactCategory(localPath)
		isImage := isMultimodalImageExt(localPath)

		// Multimodal image attachment (PNG/JPG/WebP/GIF) -> embed data URI directly.
		if isImage {
			data, rErr := os.ReadFile(localPath)
			if rErr != nil {
				app.showToastError(m.MarkdownLinkSystemOpenFailed(base, rErr.Error()))
				continue
			}
			relKey := base
			if isLocal && rootPath != "" {
				if stripped, ok := stripWorkspaceRootPrefix(cleanSlashPath(localPath), rootPath); ok && stripped != "" {
					relKey = stripped
				}
			}
			dataURI := "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data)
			key, alreadyExact := app.allocateComposerAttachmentKey(relKey, dataURI)
			chipBase := path.Base(strings.ReplaceAll(key, "\\", "/"))
			if !alreadyExact {
				app.addComposerAttachment(protocol.ContextAttachment{
					Kind:    protocol.ContextAttachmentFile,
					Path:    key,
					Content: dataURI,
				}, composerAttachmentInfo{
					Key:       key,
					BaseName:  chipBase,
					RelPath:   key,
					Category:  protocol.ArtifactCategoryImage,
					SizeBytes: int64(len(data)),
					Summary:   formatHumanBytes(int64(len(data))),
					IsImage:   true,
				})
				addedCount++
				lastAddedName = chipBase
			}
			if ord := protocol.ImageAttachmentOrdinalByPath(app.composerAttachments, key); ord > 0 {
				insertedImageOrdinals = append(insertedImageOrdinals, ord)
			}
			continue
		}

		// Local file already inside active workspace root on local host -> reference directly.
		if isLocal && rootPath != "" {
			if stripped, ok := stripWorkspaceRootPrefix(cleanSlashPath(localPath), rootPath); ok && stripped != "" {
				key, alreadyExact := app.allocateComposerAttachmentKey(stripped, "")
				chipBase := path.Base(strings.ReplaceAll(key, "\\", "/"))
				att := protocol.ContextAttachment{
					Kind: protocol.ContextAttachmentFile,
					Path: key,
				}
				if !alreadyExact {
					app.addComposerAttachment(att, composerAttachmentInfo{
						Key:       key,
						BaseName:  chipBase,
						RelPath:   key,
						Category:  category,
						SizeBytes: info.Size(),
						Summary:   formatHumanBytes(info.Size()),
						IsImage:   protocol.IsImageContextAttachment(att),
					})
					addedCount++
					lastAddedName = chipBase
				}
				if protocol.IsImageContextAttachment(att) {
					if ord := protocol.ImageAttachmentOrdinalByPath(app.composerAttachments, key); ord > 0 {
						insertedImageOrdinals = append(insertedImageOrdinals, ord)
					}
				}
				continue
			}
		}

		// External or remote file: stage into .skein/inbox via live pool RPC.
		if app.pool != nil && app.hasLivePoolHost(hostID) {
			data, rErr := os.ReadFile(localPath)
			if rErr != nil {
				app.showToastError(m.MarkdownLinkSystemOpenFailed(base, rErr.Error()))
				continue
			}
			resolvedHost := app.resolvePoolHostID(hostID)
			b64 := base64.StdEncoding.EncodeToString(data)
			app.attachStagingCount++
			app.notifyComposer()
			app.bgWG.Add(1)
			go func(fName, fMime, fB64 string, fSize int64, fCat string) {
				defer app.bgWG.Done()
				ctx, cancel := context.WithTimeout(app.bgCtx, 25*time.Second)
				defer cancel()
				res, stageErr := app.pool.StageWorkspaceAttachment(ctx, resolvedHost, protocol.WorkspaceStageAttachmentParams{
					ProjectID:  projID,
					WorktreeID: wtID,
					FileName:   fName,
					MimeType:   fMime,
					DataBase64: fB64,
				})
				var out pendingStagedAttachmentOutcome
				if stageErr != nil {
					out.err = stageErr.Error()
				} else {
					rel := strings.TrimSpace(res.RelativePath)
					if rel == "" {
						rel = strings.TrimSpace(res.Path)
					}
					if rel == "" {
						rel = fName
					}
					cat := strings.TrimSpace(res.Category)
					if cat == "" {
						cat = fCat
					}
					out.att = protocol.ContextAttachment{
						Kind:    protocol.ContextAttachmentFile,
						Path:    rel,
						Content: strings.TrimSpace(res.Summary),
					}
					out.info = composerAttachmentInfo{
						Key:       rel,
						BaseName:  fName,
						RelPath:   rel,
						Category:  cat,
						SizeBytes: res.SizeBytes,
						Summary:   strings.TrimSpace(res.Summary),
					}
				}
				app.officeMu.Lock()
				app.pendingOffice.stagedAttachments = append(app.pendingOffice.stagedAttachments, out)
				app.pendingOffice.stagingDoneCount++
				app.officeMu.Unlock()
				app.invalidateUI()
			}(base, mimeType, b64, info.Size(), category)
			continue
		}

		// Offline / headless fallback without live pool: attach directly with metadata.
		cleanRel := cleanSlashPath(localPath)
		key, alreadyExact := app.allocateComposerAttachmentKey(cleanRel, "")
		chipBase := path.Base(strings.ReplaceAll(key, "\\", "/"))
		att := protocol.ContextAttachment{
			Kind: protocol.ContextAttachmentFile,
			Path: key,
		}
		if !alreadyExact {
			app.addComposerAttachment(att, composerAttachmentInfo{
				Key:       key,
				BaseName:  chipBase,
				RelPath:   key,
				Category:  category,
				SizeBytes: info.Size(),
				Summary:   formatHumanBytes(info.Size()),
				IsImage:   protocol.IsImageContextAttachment(att),
			})
			addedCount++
			lastAddedName = chipBase
		}
		if protocol.IsImageContextAttachment(att) {
			if ord := protocol.ImageAttachmentOrdinalByPath(app.composerAttachments, key); ord > 0 {
				insertedImageOrdinals = append(insertedImageOrdinals, ord)
			}
		}
	}

	if len(insertedImageOrdinals) > 0 {
		app.insertComposerImageMentions(insertedImageOrdinals)
	}

	if addedCount == 1 {
		app.showToastSuccess(m.ComposerAttachmentAddedToast(lastAddedName))
	} else if addedCount > 1 {
		app.showToastSuccess(m.ComposerAttachmentsAddedCountToast(addedCount))
	}
}

func isMultimodalImageExt(filePath string) bool {
	switch strings.ToLower(path.Ext(strings.ReplaceAll(strings.TrimSpace(filePath), "\\", "/"))) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return true
	default:
		return false
	}
}

func (app *App) openComposerImagePicker() {
	m := app.msgs()
	app.openComposerPickerWithOptions(m.ComposerAttachImages(), []mygo.FileFilter{
		{
			Name:       m.ArtifactsFilterImages(),
			Extensions: []string{"png", "jpg", "jpeg", "webp", "gif"},
			MIMETypes:  []string{"image/png", "image/jpeg", "image/webp", "image/gif"},
		},
	})
}

func (app *App) openComposerFilePicker() {
	app.openComposerPickerWithOptions(app.msgs().ComposerAttachFiles(), nil)
}

func (app *App) openComposerPickerWithOptions(title string, filters []mygo.FileFilter) {
	app.closeAttachMenu()
	_, _, _, rootPath, isLocal := app.resolveWorkspaceScope()
	opts := mygo.OpenDialogOptions{
		Parent:   app.window(),
		Title:    title,
		Filters:  filters,
		Multiple: true,
	}
	if isLocal && rootPath != "" {
		opts.DefaultPath = rootPath
	}

	if app.filePickerFunc != nil {
		files, err := app.pickFilesViaDialog(app.bgCtx, opts)
		if err != nil {
			app.showToastError(err.Error())
			return
		}
		if len(files) > 0 {
			app.handleDroppedLocalFiles(files)
		}
		return
	}
	if app.headless {
		return
	}

	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		files, err := app.pickFilesViaDialog(app.bgCtx, opts)
		if err != nil || len(files) == 0 {
			return
		}
		app.officeMu.Lock()
		app.pendingOffice.pickedFiles = append(app.pendingOffice.pickedFiles, files...)
		app.officeMu.Unlock()
		app.invalidateUI()
	}()
}

func filterRegularLocalFiles(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	var out []string
	for _, raw := range paths {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		info, err := os.Stat(p)
		if err != nil || info.IsDir() {
			continue
		}
		out = append(out, p)
	}
	return out
}

func filterNonEmptyBlobs(blobs [][]byte) [][]byte {
	if len(blobs) == 0 {
		return nil
	}
	var out [][]byte
	for _, b := range blobs {
		if len(b) > 0 {
			out = append(out, b)
		}
	}
	return out
}

func (app *App) readClipboardPastePayload(includeText bool) clipboardPastePayload {
	if app == nil {
		return clipboardPastePayload{}
	}
	if app.clipboardPasteReader != nil {
		p := app.clipboardPasteReader()
		if !includeText {
			p.PlainText = ""
		}
		return p
	}
	var out clipboardPastePayload
	app.uiCtxMu.Lock()
	c := app.uiCtx
	app.uiCtxMu.Unlock()
	if c != nil {
		cb := c.Clipboard()
		if data := cb.Data(transfer.FileList, transfer.URIList); len(data.Formats()) > 0 {
			if files, err := data.Files(); err == nil && len(files) > 0 {
				out.Files = files
			}
		}
		if data := cb.Data(transfer.PNG); len(data.Formats()) > 0 {
			for _, item := range data.Items() {
				if raw, err := item.Read(transfer.PNG); err == nil && len(raw) > 0 {
					out.Images = append(out.Images, raw)
				}
			}
			if len(out.Images) == 0 {
				if raw, err := data.Read(transfer.PNG); err == nil && len(raw) > 0 {
					out.Images = append(out.Images, raw)
				}
			}
		}
		if data := cb.Data(transfer.HTML); len(data.Formats()) > 0 {
			if raw, err := data.Read(transfer.HTML); err == nil && len(raw) > 0 {
				out.HTML = string(raw)
			}
		}
		if includeText {
			out.PlainText = cb.Text()
		}
	}
	if includeText && out.PlainText == "" && app.fallbackClipboard != "" {
		out.PlainText = app.fallbackClipboard
	}
	return out
}

func (app *App) attachClipboardImages(images [][]byte) int {
	if app == nil || len(images) == 0 {
		return 0
	}
	m := app.msgs()
	stamp := app.clockNow().Format("150405")
	attached := 0
	var insertedImageOrdinals []int
	for _, raw := range images {
		if len(raw) == 0 {
			continue
		}
		if len(raw) > composerMaxAttachmentBytes {
			app.showToastError(m.ComposerAttachmentTooLargeErr("clipboard.png"))
			continue
		}
		candidate := fmt.Sprintf("screenshot-%s.png", stamp)
		dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
		name, alreadyExact := app.allocateComposerAttachmentKey(candidate, dataURI)
		if !alreadyExact {
			app.addComposerAttachment(protocol.ContextAttachment{
				Kind:    protocol.ContextAttachmentFile,
				Path:    name,
				Content: dataURI,
			}, composerAttachmentInfo{
				Key:       name,
				BaseName:  name,
				RelPath:   name,
				Category:  protocol.ArtifactCategoryImage,
				SizeBytes: int64(len(raw)),
				Summary:   formatHumanBytes(int64(len(raw))),
				IsImage:   true,
			})
			attached++
		}
		if ord := protocol.ImageAttachmentOrdinalByPath(app.composerAttachments, name); ord > 0 {
			insertedImageOrdinals = append(insertedImageOrdinals, ord)
		}
	}
	if len(insertedImageOrdinals) > 0 {
		app.insertComposerImageMentions(insertedImageOrdinals)
	}
	if attached == 1 {
		app.showToastSuccess(m.ComposerClipboardImagePastedToast())
	} else if attached > 1 {
		app.showToastSuccess(m.ComposerClipboardImagesPastedCountToast(attached))
	}
	return attached
}

// tryDirectPasteAttachmentsIntoComposer inspects the clipboard on Ctrl+V / Cmd+V
// or right-click Paste and directly attaches copied files or bitmap image(s)
// (converting Excel/WPS HTML tables to Markdown instead of blurry preview bitmaps).
// Returns false silently when the clipboard only carries plain text so native
// editor text paste proceeds untouched.
func (app *App) tryDirectPasteAttachmentsIntoComposer() bool {
	if app == nil || app.isComposerInputBlocked() || !app.hasAvailableComposerWorkspace() {
		return false
	}
	payload := app.readClipboardPastePayload(false)
	if regularFiles := filterRegularLocalFiles(payload.Files); len(regularFiles) > 0 {
		app.handleDroppedLocalFiles(regularFiles)
		return true
	}
	if images := filterNonEmptyBlobs(payload.Images); len(images) > 0 {
		if strings.TrimSpace(payload.HTML) != "" {
			if mdTable, ok := protocol.HTMLTableToMarkdown(payload.HTML); ok {
				app.insertTextIntoComposer(mdTable + "\n")
				app.showToastSuccess(app.msgs().ComposerClipboardTablePastedToast())
				return true
			}
		}
		app.attachClipboardImages(images)
		return true
	}
	return false
}

// pasteClipboardDataIntoComposer converts clipboard PNG image, HTML table, or
// Excel/WPS TSV data into a composer attachment or Markdown table snippet.
func (app *App) pasteClipboardDataIntoComposer(pngBytes []byte, htmlText, plainText string) bool {
	m := app.msgs()
	if len(pngBytes) > 0 {
		return app.attachClipboardImages([][]byte{pngBytes}) > 0
	}

	if strings.TrimSpace(htmlText) != "" {
		if mdTable, ok := protocol.HTMLTableToMarkdown(htmlText); ok {
			app.insertTextIntoComposer(mdTable + "\n")
			app.showToastSuccess(m.ComposerClipboardTablePastedToast())
			return true
		}
	}

	if strings.TrimSpace(plainText) != "" {
		if mdTable, ok := protocol.TSVToMarkdownTable(plainText); ok {
			app.insertTextIntoComposer(mdTable + "\n")
			app.showToastSuccess(m.ComposerClipboardTablePastedToast())
			return true
		}
	}

	app.showToastWarning(m.ComposerClipboardNoTableOrImageToast())
	return false
}

func (app *App) pasteOfficeClipboardIntoComposer() {
	app.closeAttachMenu()
	payload := app.readClipboardPastePayload(true)
	if regularFiles := filterRegularLocalFiles(payload.Files); len(regularFiles) > 0 {
		app.handleDroppedLocalFiles(regularFiles)
		return
	}
	if images := filterNonEmptyBlobs(payload.Images); len(images) > 0 {
		if strings.TrimSpace(payload.HTML) != "" {
			if mdTable, ok := protocol.HTMLTableToMarkdown(payload.HTML); ok {
				app.insertTextIntoComposer(mdTable + "\n")
				app.showToastSuccess(app.msgs().ComposerClipboardTablePastedToast())
				return
			}
		}
		app.attachClipboardImages(images)
		return
	}
	app.pasteClipboardDataIntoComposer(nil, payload.HTML, payload.PlainText)
}

func clampComposerUTF8(s string, pos int) int {
	if pos <= 0 {
		return 0
	}
	if pos >= len(s) {
		return len(s)
	}
	for pos > 0 && !utf8.RuneStart(s[pos]) {
		pos--
	}
	return pos
}

func (app *App) insertComposerImageMentions(ordinals []int) {
	if app == nil || len(ordinals) == 0 {
		return
	}
	if app.composerCtrl == nil || app.composerCtrl.buf == nil {
		nextText, _ := protocol.InsertImageMentionsAtRange(app.composerDraft, len(app.composerDraft), len(app.composerDraft), ordinals)
		if nextText == app.composerDraft {
			return
		}
		app.composerPromptHistory.Reset()
		app.composerDraft = nextText
		app.syncCurrentComposerDraftInMemory()
		app.notifyComposer()
		app.notifyOverlay()
		return
	}

	ctrl := app.composerCtrl
	ctrl.syncExternalDraft()
	inLiveEditor := !app.vimEnabled || (app.vim.Context() == vim.CtxComposer && app.vim.Mode() == vim.ModeInsert)
	if inLiveEditor {
		ctrl.syncFromEditorInInsert()
	}

	curText := ctrl.buf.Text()
	var selStart, selEnd int
	if inLiveEditor {
		sel := ui.Untrack(ctrl.state.Selection)
		selStart, selEnd = sel.Anchor, sel.Head
	} else if vStart, vEnd, active := ctrl.buf.VisualSelectionRange(); active {
		selStart, selEnd = vStart, vEnd
	} else {
		pos := ctrl.buf.Cursor()
		selStart, selEnd = pos, pos
	}

	lo := clampComposerUTF8(curText, selStart)
	hi := clampComposerUTF8(curText, selEnd)
	if lo > hi {
		lo, hi = hi, lo
	}

	nextText, nextCursor := protocol.InsertImageMentionsAtRange(curText, lo, hi, ordinals)
	if nextText == curText {
		return
	}
	insertion := nextText[lo : len(nextText)-(len(curText)-hi)]
	ctrl.buf.ReplaceRange(lo, hi, insertion)
	if ctrl.buf.Cursor() != nextCursor {
		ctrl.buf.SetSelection(nextCursor, nextCursor)
	}

	app.composerPromptHistory.Reset()
	app.composerDraft = ctrl.buf.Text()
	ctrl.lastSyncedDraft = app.composerDraft
	if app.vimEnabled && app.vim.Mode() == vim.ModeInsert {
		app.vim.SetTokenPrefix(ctrl.buf.TokenPrefixAtCursor())
	}
	ctrl.syncVimToEditorState()
	ctrl.state.Refresh()
	app.syncCurrentComposerDraftInMemory()
	app.syncComposerAutocompleteState()
	app.notifyComposer()
	app.notifyOverlay()
}

func (app *App) removeComposerImageMentionAndRenumber(removedOrdinal int) {
	if app == nil || removedOrdinal <= 0 {
		return
	}
	if app.composerCtrl == nil || app.composerCtrl.buf == nil {
		nextText, _ := protocol.RemoveImageMentionAndRenumber(app.composerDraft, len(app.composerDraft), removedOrdinal)
		if nextText == app.composerDraft {
			return
		}
		app.composerPromptHistory.Reset()
		app.composerDraft = nextText
		return
	}

	ctrl := app.composerCtrl
	ctrl.syncExternalDraft()
	inLiveEditor := !app.vimEnabled || (app.vim.Context() == vim.CtxComposer && app.vim.Mode() == vim.ModeInsert)
	if inLiveEditor {
		ctrl.syncFromEditorInInsert()
	}

	curText := ctrl.buf.Text()
	curPos := ctrl.buf.Cursor()
	if inLiveEditor {
		curPos = ctrl.state.Cursor()
	}
	nextText, nextCursor := protocol.RemoveImageMentionAndRenumber(curText, curPos, removedOrdinal)
	if nextText == curText {
		return
	}

	ctrl.buf.ReplaceRange(0, len(curText), nextText)
	ctrl.buf.SetSelection(nextCursor, nextCursor)

	app.composerPromptHistory.Reset()
	app.composerDraft = ctrl.buf.Text()
	ctrl.lastSyncedDraft = app.composerDraft
	if app.vimEnabled && app.vim.Mode() == vim.ModeInsert {
		app.vim.SetTokenPrefix(ctrl.buf.TokenPrefixAtCursor())
	}
	ctrl.syncVimToEditorState()
	ctrl.state.Refresh()
	app.syncComposerAutocompleteState()
}

func (app *App) insertTextIntoComposer(snippet string) {
	if snippet == "" {
		return
	}
	app.enterComposerInsert("i")
	if app.composerCtrl == nil || app.composerCtrl.buf == nil {
		app.composerDraft += snippet
		app.notifyComposer()
		return
	}
	ctrl := app.composerCtrl
	ctrl.syncFromEditorInInsert()
	cur := ctrl.buf.Text()
	pos := ctrl.buf.Cursor()
	if pos < 0 || pos > len(cur) {
		pos = len(cur)
	}
	prefix := cur[:pos]
	if prefix != "" && !strings.HasSuffix(prefix, "\n") && strings.Contains(snippet, "\n") {
		snippet = "\n" + snippet
	}
	ctrl.buf.ReplaceRange(pos, pos, snippet)
	app.composerDraft = ctrl.buf.Text()
	ctrl.lastSyncedDraft = app.composerDraft
	ctrl.syncVimToEditorState()
	ctrl.state.Refresh()
	app.syncComposerAutocompleteState()
	app.notifyComposer()
	app.notifyOverlay()
}

func (app *App) insertComposerTriggerText(trigger string) {
	app.closeAttachMenu()
	app.enterComposerInsert("i")
	if app.composerCtrl == nil || app.composerCtrl.buf == nil {
		app.composerDraft += trigger
		app.notifyComposer()
		return
	}
	ctrl := app.composerCtrl
	ctrl.syncFromEditorInInsert()
	cur := ctrl.buf.Text()
	pos := ctrl.buf.Cursor()
	if pos < 0 || pos > len(cur) {
		pos = len(cur)
	}
	prefix := cur[:pos]
	sep := ""
	if prefix != "" && !strings.HasSuffix(prefix, " ") && !strings.HasSuffix(prefix, "\n") && !strings.HasSuffix(prefix, "\t") {
		sep = " "
	}
	ins := sep + trigger
	ctrl.buf.ReplaceRange(pos, pos, ins)
	app.composerDraft = ctrl.buf.Text()
	ctrl.lastSyncedDraft = app.composerDraft
	app.composerACDismissed = false
	ctrl.syncVimToEditorState()
	ctrl.state.Refresh()
	app.syncComposerAutocompleteState()
	app.notifyComposer()
	app.notifyOverlay()
}

func (app *App) closeAttachMenu() {
	if !ensureBool(&app.attachMenuOpen).Peek() {
		return
	}
	ensureBool(&app.attachMenuOpen).Set(false)
	app.notifyOverlay()
	app.notifyComposer()
}

func (app *App) toggleAttachMenu() {
	open := ensureBool(&app.attachMenuOpen)
	if open.Peek() {
		app.closeAttachMenu()
		return
	}
	app.dismissAllTransientOverlays(true)
	open.Set(true)
	app.notifyOverlay()
	app.notifyComposer()
}

// -----------------------------------------------------------------------------
// Composer Office UI Widgets (Drop Banner, Attachment Chips, '+' Attach Menu)
// -----------------------------------------------------------------------------

func (app *App) renderComposerDropBanner() {
	ui.Show(func() bool {
		return ensureBool(&app.composerFileDragOver).Get()
	}, func() {
		ui.Row().Key("composer-drop-banner").
			Role(ui.RoleStatus).
			Style(
				s.Width(s.Fill),
				s.Padding(Space1, Space2),
				s.Radius(RadiusMD),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Background(s.Palette.Accent.Alpha(0.14)),
				s.BorderWidth(1),
				s.BorderColor(s.Palette.Accent),
			).
			Children(func() {
				ui.Text(func() string {
					app.themeRev.Get()
					return app.msgs().ComposerDropHint()
				}).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Accent))
			})
	})
}

func (app *App) renderComposerAttachmentChips() {
	ui.Show(func() bool {
		app.composerRev.Get()
		return len(app.composerAttachments) > 0 || app.isAttachStagingInFlight()
	}, func() {
		ui.Dynamic(func() {
			app.composerRev.Get()
			app.themeRev.Get()
			spec := app.currentTheme()
			m := app.msgs()

			imgOrdinals := protocol.ImageAttachmentOrdinals(app.composerAttachments)
			ui.Row().Key("composer-attachment-chips").
				Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(Space1)).
				Children(func() {
					for i, att := range app.composerAttachments {
						att := att
						key := strings.TrimSpace(att.Path)
						info := app.composerAttachmentMeta[key]
						baseName := info.BaseName
						if baseName == "" {
							baseName = path.Base(strings.ReplaceAll(key, "\\", "/"))
						}
						imgOrd := 0
						if i < len(imgOrdinals) {
							imgOrd = imgOrdinals[i]
						}
						badge := artifactCategoryBadge(info.Category, baseName)
						tip := key
						if info.Summary != "" {
							tip += " · " + info.Summary
						}
						chipBorder := spec.Tokens.HairlineBorder
						if imgOrd > 0 {
							tip = fmt.Sprintf("#%d · %s", imgOrd, tip)
							chipBorder = mentionColorForKind(spec, protocol.MentionKindImage).Alpha(mentionPillBorderAlpha)
						}
						ui.Row().Key(fmt.Sprintf("composer-att-chip-%d-%s", i, key)).
							Tooltip(tip).
							Style(
								s.Align(s.Center),
								s.Gap(Space1),
								s.Padding(2, SpaceTight),
								s.Radius(RadiusMD),
								s.Background(spec.Tokens.TrayBg),
								s.BorderWidth(1),
								s.BorderColor(chipBorder),
								s.MaxWidth(260),
							).
							Children(func() {
								if imgOrd > 0 {
									imgCol := mentionColorForKind(spec, protocol.MentionKindImage)
									ui.Text(fmt.Sprintf("#%d", imgOrd)).Style(
										s.FontSize(9.5),
										s.FontWeight(s.Bold),
										s.SingleLine(true),
										s.NoShrink(true),
										s.TextColor(imgCol),
										s.Background(imgCol.Alpha(mentionPillBgAlpha)),
										s.Padding(1, 4),
										s.Radius(RadiusSM),
									)
									ui.Text(badge).Style(
										s.FontSize(9.5),
										s.FontWeight(s.Bold),
										s.SingleLine(true),
										s.NoShrink(true),
										s.TextColor(s.Palette.TextMuted),
									)
								} else {
									ui.Text(badge).Style(
										s.FontSize(9.5),
										s.FontWeight(s.Bold),
										s.SingleLine(true),
										s.NoShrink(true),
										s.TextColor(s.Palette.Accent),
										s.Background(s.Palette.Accent.Alpha(0.14)),
										s.Padding(1, 4),
										s.Radius(RadiusSM),
									)
								}
								ui.Text(baseName).Style(
									s.FontSize(11.5),
									s.SingleLine(true),
									s.MinWidth(0),
									s.TextColor(s.Palette.Text),
								).TruncateMiddle()
								rmBtn := ui.ButtonBase().Key(fmt.Sprintf("composer-att-rm-%d-%s", i, key)).
									Role(ui.RoleButton).
									Label(m.ComposerAttachmentRemove(baseName)).
									KeepFocus().
									TabStop(false).
									Style(
										s.Padding(0, 3),
										s.Radius(RadiusSM),
										s.Cursor(s.CursorPointer),
										s.Hover(s.Background(s.Palette.SurfaceHover)),
									)
								rmBtn.Children(func() {
									ui.Text("✕").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
								})
								rmBtn.OnClick(func() {
									app.removeComposerAttachment(key)
								})
							})
					}
					if app.isAttachStagingInFlight() {
						ui.Text(m.ComposerAttachmentStaging()).Key("composer-att-staging").
							Role(ui.RoleStatus).
							Style(
								s.FontSize(11),
								s.TextColor(s.Palette.Accent),
								s.Padding(2, SpaceTight),
							)
					}
				})
		})
	})
}

func (app *App) renderComposerAttachButtonAndMenu() {
	open := ensureBool(&app.attachMenuOpen)
	onSignalFall(open, func() {
		app.notifyOverlay()
		app.notifyComposer()
	})

	btn := ui.ButtonBase().Key("btn-composer-attach").
		Role(ui.RoleButton).
		Label(func() string {
			app.themeRev.Get()
			return app.msgs().ComposerAttachButton()
		}).
		Tooltip(func() string {
			app.themeRev.Get()
			return app.msgs().ComposerAttachButton()
		}).
		KeepFocus().
		Style(
			s.Width(28),
			s.Height(28),
			s.NoShrink(true),
			s.Radius(RadiusPill),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Cursor(s.CursorPointer),
			s.BorderWidth(1),
			transitionInteractiveColors().attr(),
			s.Dynamic(func() s.Attr {
				app.themeRev.Get()
				spec := app.currentTheme()
				return s.Of(
					s.Background(spec.Transparent),
					s.BorderColor(spec.Tokens.HairlineBorder),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
					s.Pressed(s.Background(spec.Tokens.MenuSelectedBg)),
				)
			}),
			s.When(open, s.Background(s.Palette.SurfaceHover)),
		)
	btn.Children(func() {
		ui.Text("+").Style(s.FontSize(15), s.FontWeight(s.Medium), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
	})
	btn.OnClick(func() {
		app.toggleAttachMenu()
	})

	ui.PopoverBase(btn, open, func(panel ui.Element) {
		panel.Key("composer-attach-popover").
			Label(func() string {
				app.themeRev.Get()
				return app.msgs().ComposerAttachButton()
			}).
			Style(
				transitionPopover().attr(),
				s.Radius(RadiusXL),
				s.BorderWidth(1),
				s.Dynamic(func() s.Attr {
					app.themeRev.Get()
					spec := app.currentTheme()
					return s.Of(
						s.Background(spec.Tokens.PopoverBg),
						s.BorderColor(spec.Tokens.HairlineBorder),
						s.Shadow(s.BoxShadow{X: 0, Y: 10, Blur: 28, Spread: 0, Color: spec.Tokens.ModalShadow}),
					)
				}),
			)
		panel.OverlayShortcut(0, ui.KeyEscape, func() {
			app.closeAttachMenu()
		})

		padV, padH := EvenInset(Space2)
		itemRadius := NestedRadius(RadiusXL, Space2)
		ui.Column().Style(s.Width(250), s.Padding(padV, padH), s.Gap(SpaceHair)).Children(func() {
			renderItem := func(key, glyph string, labelFn func() string, onClick func()) {
				row := ui.Row().Key(key).
					Role(ui.RoleButton).
					Label(labelFn).
					Focusable().
					KeepFocus().
					Style(
						s.Width(s.Fill),
						s.Height(popoverListRowH),
						s.Padding(0, Space2),
						s.Gap(Space2),
						s.Radius(itemRadius),
						s.Align(s.Center),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
						s.Pressed(s.Background(s.Palette.SurfaceHover)),
					)
				row.Children(func() {
					ui.Text(glyph).Style(s.FontSize(12), s.Width(16), s.TextAlign(s.Center), s.TextColor(s.Palette.Accent))
					ui.Text(labelFn).Style(s.FontSize(12), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.Text))
				})
				row.OnClick(onClick)
			}

			renderItem("attach-menu-images", "▣", func() string {
				app.themeRev.Get()
				return app.msgs().ComposerAttachImages()
			}, func() {
				app.openComposerImagePicker()
			})
			renderItem("attach-menu-files", "⊕", func() string {
				app.themeRev.Get()
				return app.msgs().ComposerAttachFiles()
			}, func() {
				app.openComposerFilePicker()
			})
			renderItem("attach-menu-clipboard", "⊞", func() string {
				app.themeRev.Get()
				return app.msgs().ComposerAttachPasteClipboard()
			}, func() {
				app.pasteOfficeClipboardIntoComposer()
			})
			renderItem("attach-menu-mention", "@", func() string {
				app.themeRev.Get()
				return app.msgs().ComposerAttachMentionFile()
			}, func() {
				app.insertComposerTriggerText("@")
			})
			renderItem("attach-menu-slash", "/", func() string {
				app.themeRev.Get()
				return app.msgs().ComposerAttachSlashCommand()
			}, func() {
				app.insertComposerTriggerText("/")
			})
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: SpaceTight, EdgeMargin: Space2})
}

func artifactCategoryBadge(category, fileName string) string {
	ext := strings.ToUpper(strings.TrimPrefix(path.Ext(fileName), "."))
	switch ext {
	case "XLSX", "XLS", "XLSM", "CSV", "TSV", "DOCX", "DOC", "PDF", "PPTX", "PPT", "MD", "TXT", "PNG", "JPG", "JPEG", "WEBP", "GIF", "SVG", "JSON":
		return ext
	}
	switch category {
	case protocol.ArtifactCategorySpreadsheet:
		return "SHEET"
	case protocol.ArtifactCategoryDocument:
		return "DOC"
	case protocol.ArtifactCategoryPresentation:
		return "DECK"
	case protocol.ArtifactCategoryPDF:
		return "PDF"
	case protocol.ArtifactCategoryImage:
		return "IMG"
	case protocol.ArtifactCategoryData:
		return "DATA"
	case protocol.ArtifactCategoryCode:
		return "CODE"
	default:
		if ext != "" && len(ext) <= 5 {
			return ext
		}
		return "FILE"
	}
}

func formatHumanBytes(n int64) string {
	switch {
	case n < 0:
		return "0 B"
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024.0)
	case n < 1024*1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024.0*1024.0))
	default:
		return fmt.Sprintf("%.2f GB", float64(n)/(1024.0*1024.0*1024.0))
	}
}
