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

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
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

type pendingProfileUpdateOutcome struct {
	projectID string
	profile   protocol.WorkspaceProfile
	err       string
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
	profileUpdate     *pendingProfileUpdateOutcome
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
	sidebarChanged := false
	shellChanged := false

	if len(batch.pickedFiles) > 0 {
		app.handleDroppedLocalFiles(batch.pickedFiles)
		composerChanged = true
	}

	if batch.stagingDoneCount > 0 {
		app.attachStagingInFlight = false
		composerChanged = true
	}
	for _, st := range batch.stagedAttachments {
		if st.err != "" {
			app.showToastError(st.err)
			continue
		}
		app.addComposerAttachment(st.att, st.info)
		app.showToast(app.msgs().ComposerAttachmentAddedToast(st.info.BaseName), false)
		composerChanged = true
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
			app.showToast(app.msgs().ArtifactsBackupRestoredToast(res.restoredPath), false)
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
				app.showToast(app.msgs().SettingsProjectMemoryDeletedToast(mm.key), false)
			} else {
				app.showToast(app.msgs().SettingsProjectMemorySavedToast(mm.key), false)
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

	if batch.profileUpdate != nil {
		pu := batch.profileUpdate
		if pu.err != "" {
			app.showToastError(pu.err)
		} else {
			if pg := app.projectByID(pu.projectID); pg != nil {
				pg.WorkspaceProfile = pu.profile
				if pg.EffectiveProfile() == protocol.WorkspaceProfileOffice && app.activeProject() == pg {
					app.rightTab = rightTabArtifacts
					app.ensureArtifactsLoaded(false)
				}
			}
			app.showToast(app.msgs().WorkspaceProfileUpdatedToast(app.localizedWorkspaceProfile(pu.profile)), false)
			sidebarChanged = true
			shellChanged = true
			officeChanged = true
			settingsChanged = true
		}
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
			app.showToast(app.msgs().MarkdownLinkSavedCopyToast(rfa.savedPath), false)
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
	if sidebarChanged {
		app.notifySidebar()
	}
	if shellChanged {
		app.notifyShell()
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
			app.notifyComposer()
			return
		}
	}
	app.composerAttachments = append(app.composerAttachments, att)
	app.composerAttachmentMeta[key] = info
	app.notifyComposer()
}

func (app *App) removeComposerAttachment(pathKey string) {
	pathKey = strings.TrimSpace(pathKey)
	if pathKey == "" || len(app.composerAttachments) == 0 {
		return
	}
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
	app.notifyComposer()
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
				app.showToast(app.msgs().MarkdownLinkSavedCopyToast(dest), false)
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
			app.addComposerAttachment(protocol.ContextAttachment{
				Kind:    protocol.ContextAttachmentFile,
				Path:    relKey,
				Content: dataURI,
			}, composerAttachmentInfo{
				Key:       relKey,
				BaseName:  base,
				RelPath:   relKey,
				Category:  protocol.ArtifactCategoryImage,
				SizeBytes: int64(len(data)),
				Summary:   formatHumanBytes(int64(len(data))),
				IsImage:   true,
			})
			app.showToast(m.ComposerAttachmentAddedToast(base), false)
			continue
		}

		// Local file already inside active workspace root on local host -> reference directly.
		if isLocal && rootPath != "" {
			if stripped, ok := stripWorkspaceRootPrefix(cleanSlashPath(localPath), rootPath); ok && stripped != "" {
				app.addComposerAttachment(protocol.ContextAttachment{
					Kind: protocol.ContextAttachmentFile,
					Path: stripped,
				}, composerAttachmentInfo{
					Key:       stripped,
					BaseName:  base,
					RelPath:   stripped,
					Category:  category,
					SizeBytes: info.Size(),
					Summary:   formatHumanBytes(info.Size()),
				})
				app.showToast(m.ComposerAttachmentAddedToast(base), false)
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
			app.attachStagingInFlight = true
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
		app.addComposerAttachment(protocol.ContextAttachment{
			Kind: protocol.ContextAttachmentFile,
			Path: cleanRel,
		}, composerAttachmentInfo{
			Key:       cleanRel,
			BaseName:  base,
			RelPath:   cleanRel,
			Category:  category,
			SizeBytes: info.Size(),
			Summary:   formatHumanBytes(info.Size()),
		})
		app.showToast(m.ComposerAttachmentAddedToast(base), false)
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

func (app *App) openComposerFilePicker() {
	app.closeAttachMenu()
	_, _, _, rootPath, isLocal := app.resolveWorkspaceScope()
	opts := mygo.OpenDialogOptions{
		Parent:   app.window(),
		Title:    app.msgs().ComposerAttachFiles(),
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

// pasteClipboardDataIntoComposer converts clipboard PNG image, HTML table, or
// Excel/WPS TSV data into a composer attachment or Markdown table snippet.
func (app *App) pasteClipboardDataIntoComposer(pngBytes []byte, htmlText, plainText string) bool {
	m := app.msgs()
	if len(pngBytes) > 0 {
		if len(pngBytes) > composerMaxAttachmentBytes {
			app.showToastError(m.ComposerAttachmentTooLargeErr("clipboard.png"))
			return false
		}
		name := fmt.Sprintf("screenshot-%s.png", app.clockNow().Format("150405"))
		dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
		app.addComposerAttachment(protocol.ContextAttachment{
			Kind:    protocol.ContextAttachmentFile,
			Path:    name,
			Content: dataURI,
		}, composerAttachmentInfo{
			Key:       name,
			BaseName:  name,
			RelPath:   name,
			Category:  protocol.ArtifactCategoryImage,
			SizeBytes: int64(len(pngBytes)),
			Summary:   formatHumanBytes(int64(len(pngBytes))),
			IsImage:   true,
		})
		app.showToast(m.ComposerClipboardImagePastedToast(), false)
		return true
	}

	if strings.TrimSpace(htmlText) != "" {
		if mdTable, ok := protocol.HTMLTableToMarkdown(htmlText); ok {
			app.insertTextIntoComposer(mdTable + "\n")
			app.showToast(m.ComposerClipboardTablePastedToast(), false)
			return true
		}
	}

	if strings.TrimSpace(plainText) != "" {
		if mdTable, ok := protocol.TSVToMarkdownTable(plainText); ok {
			app.insertTextIntoComposer(mdTable + "\n")
			app.showToast(m.ComposerClipboardTablePastedToast(), false)
			return true
		}
	}

	app.showToast(m.ComposerClipboardNoTableOrImageToast(), false)
	return false
}

func (app *App) pasteOfficeClipboardIntoComposer() {
	app.closeAttachMenu()
	app.uiCtxMu.Lock()
	c := app.uiCtx
	app.uiCtxMu.Unlock()

	var pngBytes []byte
	var htmlText string
	var plainText string

	if c != nil {
		cb := c.Clipboard()
		if data := cb.Data(transfer.PNG); len(data.Formats()) > 0 {
			if raw, err := data.Read(transfer.PNG); err == nil && len(raw) > 0 {
				pngBytes = raw
			}
		}
		if len(pngBytes) == 0 {
			if data := cb.Data(transfer.HTML); len(data.Formats()) > 0 {
				if raw, err := data.Read(transfer.HTML); err == nil && len(raw) > 0 {
					htmlText = string(raw)
				}
			}
		}
		plainText = cb.Text()
	}
	if plainText == "" && app.fallbackClipboard != "" {
		plainText = app.fallbackClipboard
	}
	app.pasteClipboardDataIntoComposer(pngBytes, htmlText, plainText)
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
		return len(app.composerAttachments) > 0 || app.attachStagingInFlight
	}, func() {
		ui.Dynamic(func() {
			app.composerRev.Get()
			app.themeRev.Get()
			spec := app.currentTheme()
			m := app.msgs()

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
						badge := artifactCategoryBadge(info.Category, baseName)
						tip := key
						if info.Summary != "" {
							tip += " · " + info.Summary
						}
						ui.Row().Key(fmt.Sprintf("composer-att-chip-%d-%s", i, baseName)).
							Tooltip(tip).
							Style(
								s.Align(s.Center),
								s.Gap(Space1),
								s.Padding(2, SpaceTight),
								s.Radius(RadiusMD),
								s.Background(spec.Tokens.TrayBg),
								s.BorderWidth(1),
								s.BorderColor(spec.Tokens.HairlineBorder),
								s.MaxWidth(260),
							).
							Children(func() {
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
								ui.Text(baseName).Style(
									s.FontSize(11.5),
									s.SingleLine(true),
									s.MinWidth(0),
									s.TextColor(s.Palette.Text),
								).TruncateMiddle()
								rmBtn := ui.ButtonBase().Key(fmt.Sprintf("composer-att-rm-%d", i)).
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
					if app.attachStagingInFlight {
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
