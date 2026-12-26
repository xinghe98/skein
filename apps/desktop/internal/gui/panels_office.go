package gui

import (
	"context"
	"encoding/csv"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/office"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	previewTablePageSize = 100
	previewTableMaxCols  = 40
)

func (app *App) resetOfficePanelForSwitch() {
	app.previewOpen = false
	app.previewPath = ""
	app.previewName = ""
	app.previewCategory = ""
	app.previewLoading = false
	app.previewErr = ""
	app.previewTable = nil
	app.previewSheet = ""
	app.previewOffsetRow = 0
	app.previewImage = nil
	app.previewImageZoom = false
	app.previewMarkdownTable = nil

	app.backupsTargetPath = ""
	app.backupsList = nil
	app.backupsLoading = false
	app.backupsRestoringID = ""
	app.backupsErr = ""

	app.artifactsScopeKey = ""
	app.artifactsErr = ""
	app.outlineTargetMsgID = 0
	if app.activeMarkdownViews != nil {
		clear(app.activeMarkdownViews)
	}
	if app.activeMarkdownChunkViews != nil {
		clear(app.activeMarkdownChunkViews)
	}
}

func (app *App) ensureArtifactsLoaded(force bool) {
	hostID, projID, wtID, rootPath, isLocal := app.resolveWorkspaceScope()
	query := strings.TrimSpace(ensureString(&app.artifactsQuery).Peek())
	cat := strings.TrimSpace(app.artifactsCategory)
	scopeKey := strings.Join([]string{hostID, projID, wtID, rootPath, cat, query}, "|")

	if !force && app.artifactsScopeKey == scopeKey && (app.artifactsLoading || len(app.artifactsList) > 0) {
		return
	}
	app.artifactsScopeKey = scopeKey

	if app.pool != nil && app.hasLivePoolHost(hostID) {
		resolvedHost := app.resolvePoolHostID(hostID)
		app.artifactsLoading = true
		app.artifactsErr = ""
		app.notifyOffice()
		app.bgWG.Add(1)
		go func(sk string) {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 12*time.Second)
			defer cancel()
			res, err := app.pool.ListWorkspaceArtifacts(ctx, resolvedHost, protocol.WorkspaceArtifactsParams{
				ProjectID:  projID,
				WorktreeID: wtID,
				Query:      query,
				Category:   cat,
				Limit:      200,
			})
			out := &pendingArtifactsOutcome{
				scopeKey:  sk,
				artifacts: res.Artifacts,
			}
			if err != nil {
				out.err = err.Error()
			}
			app.officeMu.Lock()
			app.pendingOffice.artifacts = out
			app.officeMu.Unlock()
			app.invalidateUI()
		}(scopeKey)
		return
	}

	// Offline local folder scan fallback.
	if isLocal && strings.TrimSpace(rootPath) != "" {
		app.artifactsList = scanLocalWorkspaceArtifacts(rootPath, query, cat, 200)
		app.artifactsLoading = false
		app.artifactsErr = ""
		app.notifyOffice()
	}
}

func scanLocalWorkspaceArtifacts(rootPath, query, category string, limit int) []protocol.ArtifactInfo {
	rootNative := filepath.Clean(filepath.FromSlash(rootPath))
	fi, err := os.Stat(rootNative)
	if err != nil || !fi.IsDir() {
		return nil
	}
	if limit <= 0 {
		limit = 200
	}
	qLower := strings.ToLower(strings.TrimSpace(query))
	catLower := strings.ToLower(strings.TrimSpace(category))

	var items []protocol.ArtifactInfo
	_ = filepath.WalkDir(rootNative, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != rootNative && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || name == "dist" || name == "build") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") {
			return nil
		}
		rel, rErr := filepath.Rel(rootNative, p)
		if rErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		cat := protocol.ClassifyArtifactCategory(relSlash)
		if catLower != "" && catLower != "all" && !strings.EqualFold(cat, catLower) {
			return nil
		}
		if qLower != "" && !strings.Contains(strings.ToLower(relSlash), qLower) {
			return nil
		}
		info, sErr := d.Info()
		if sErr != nil {
			return nil
		}
		previewable := protocol.IsPreviewableTableExt(relSlash) ||
			isDesktopPreviewableDocExt(relSlash) ||
			protocol.IsPreviewableOrVectorImageExt(relSlash)
		items = append(items, protocol.ArtifactInfo{
			Path:        relSlash,
			Name:        name,
			Category:    cat,
			MimeType:    protocol.DetectMimeTypeByPath(relSlash),
			SizeBytes:   info.Size(),
			Binary:      protocol.IsSystemOpenPreferredExt(relSlash),
			ModifiedAt:  info.ModTime().UTC(),
			Previewable: previewable,
		})
		if len(items) >= limit*2 {
			return fs.SkipAll
		}
		return nil
	})

	sort.Slice(items, func(i, j int) bool {
		di := protocol.IsOfficeDeliverableExt(items[i].Path)
		dj := protocol.IsOfficeDeliverableExt(items[j].Path)
		if di != dj {
			return di
		}
		if !items[i].ModifiedAt.Equal(items[j].ModifiedAt) {
			return items[i].ModifiedAt.After(items[j].ModifiedAt)
		}
		return items[i].Path < items[j].Path
	})
	if len(items) > limit {
		items = items[:limit]
	}
	return items
}

func (app *App) openMarkdownTablePreview(tbl protocol.MarkdownTable) {
	app.rightPanelOpen = true
	app.rightTab = rightTabArtifacts
	app.previewOpen = true
	app.previewPath = ""
	app.previewName = app.msgs().MarkdownTableHeader(len(tbl.Rows), len(tbl.Headers))
	app.previewCategory = protocol.ArtifactCategorySpreadsheet
	app.previewLoading = false
	app.previewErr = ""
	app.previewImage = nil
	app.previewImageZoom = false
	tblCopy := tbl
	app.previewMarkdownTable = &tblCopy
	app.previewTable = &protocol.WorkspaceTablePreview{
		Format:    "markdown",
		TotalRows: len(tbl.Rows),
		TotalCols: len(tbl.Headers),
		Headers:   tbl.Headers,
		Rows:      tbl.Rows,
	}
	app.previewSheet = ""
	app.previewOffsetRow = 0
	app.notifyShell()
	app.notifyDiff()
	app.notifyOffice()
}

func (app *App) openArtifactPreview(relPath, category string) {
	relPath = strings.TrimSpace(relPath)
	if relPath == "" {
		return
	}
	isDataURI := isSupportedInlineDataImageURI(relPath)
	if category == "" {
		if isDataURI {
			category = protocol.ArtifactCategoryImage
		} else {
			category = protocol.ClassifyArtifactCategory(relPath)
		}
	}
	app.rightPanelOpen = true
	app.rightTab = rightTabArtifacts
	app.previewOpen = true
	app.previewPath = relPath
	if isDataURI {
		app.previewName = "inline-image"
	} else {
		app.previewName = path.Base(strings.ReplaceAll(relPath, "\\", "/"))
	}
	app.previewCategory = category
	app.previewSheet = ""
	app.previewOffsetRow = 0
	app.previewTable = nil
	app.previewImage = nil
	app.previewImageZoom = false
	app.previewMarkdownTable = nil
	app.previewErr = ""
	app.captureMarkdownImageScopeSnapshotWithBaseDir(previewMarkdownBaseDir(relPath))
	app.notifyShell()
	app.notifyDiff()
	app.loadArtifactPreview(relPath, "", 0)
}

func (app *App) closeArtifactPreview() {
	app.previewOpen = false
	app.previewLoading = false
	app.previewErr = ""
	app.captureMarkdownImageScopeSnapshot()
	app.notifyOffice()
}

func (app *App) loadArtifactPreview(relPath, sheet string, offsetRow int) {
	if offsetRow < 0 {
		offsetRow = 0
	}
	app.previewPath = relPath
	app.previewSheet = sheet
	app.previewOffsetRow = offsetRow
	app.previewErr = ""

	if isSupportedInlineDataImageURI(relPath) {
		extHint, data, err := parseInlineDataImageURI(relPath)
		if err != nil {
			app.previewErr = err.Error()
		} else if img, dErr := decodeMarkdownImageBytes(data, "inline"+extHint); dErr != nil {
			app.previewErr = dErr.Error()
		} else {
			app.previewImage = img
		}
		app.previewLoading = false
		app.notifyOffice()
		return
	}

	hostID, projID, wtID, rootPath, isLocal := app.resolveWorkspaceScope()
	isImg := protocol.IsPreviewableOrVectorImageExt(relPath)

	if app.pool != nil && app.hasLivePoolHost(hostID) {
		resolvedHost := app.resolvePoolHostID(hostID)
		app.previewLoading = true
		app.notifyOffice()
		app.bgWG.Add(1)
		go func(p, sh string, off int, imgMode bool) {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 15*time.Second)
			defer cancel()
			out := &pendingPreviewOutcome{
				path:   p,
				sheet:  sh,
				offset: off,
			}
			if imgMode {
				data, _, err := app.pool.ReadWorkspaceFileAll(ctx, resolvedHost, projID, wtID, p, markdownMaxImageBytes)
				if err != nil {
					out.err = err.Error()
				} else {
					img, dErr := decodeMarkdownImageBytes(data, p)
					if dErr != nil {
						out.err = dErr.Error()
					} else {
						out.img = img
					}
				}
			} else {
				res, err := app.pool.PreviewWorkspaceTable(ctx, resolvedHost, protocol.WorkspacePreviewTableParams{
					ProjectID:  projID,
					WorktreeID: wtID,
					Path:       p,
					Sheet:      sh,
					OffsetRow:  off,
					MaxRows:    previewTablePageSize,
					MaxCols:    previewTableMaxCols,
				})
				if err != nil {
					out.err = err.Error()
				} else {
					resCopy := res
					out.table = &resCopy
				}
			}
			app.officeMu.Lock()
			app.pendingOffice.preview = out
			app.officeMu.Unlock()
			app.invalidateUI()
		}(relPath, sheet, offsetRow, isImg)
		return
	}

	// Offline / local fallback preview for CSV, TSV, MD, MDX, TXT, and Images (including
	// SVG and allowed local agent brain artifacts).
	localPath, ok := app.resolveLocalArtifactPreviewPath(relPath, rootPath, isLocal, isImg)
	if !ok {
		app.previewLoading = false
		app.previewErr = "Preview requires a local file or live daemon host."
		app.notifyOffice()
		return
	}
	if isImg {
		data, err := os.ReadFile(localPath)
		if err != nil {
			app.previewErr = err.Error()
		} else if img, dErr := decodeMarkdownImageBytes(data, localPath); dErr != nil {
			app.previewErr = dErr.Error()
		} else {
			app.previewImage = img
		}
		app.previewLoading = false
		app.notifyOffice()
		return
	}

	preview, err := previewLocalFileFallback(localPath, relPath, offsetRow, previewTablePageSize, previewTableMaxCols)
	if err != nil {
		app.previewErr = err.Error()
	} else {
		app.previewTable = preview
	}
	app.previewLoading = false
	app.notifyOffice()
}

func (app *App) resolveLocalArtifactPreviewPath(relPath, scopeRoot string, isLocal, isImg bool) (string, bool) {
	wtRoot, projRoot, _, _ := app.markdownLinkContext()
	if wtRoot == "" {
		wtRoot = scopeRoot
	}
	roots := make([]string, 0, 3)
	addRoot := func(r string) {
		r = strings.TrimSpace(r)
		if r == "" {
			return
		}
		cr := cleanSlashPath(r)
		for _, prev := range roots {
			if strings.EqualFold(cleanSlashPath(prev), cr) {
				return
			}
		}
		roots = append(roots, r)
	}
	addRoot(wtRoot)
	addRoot(scopeRoot)
	addRoot(projRoot)

	tryResolve := func(root string) (string, bool, bool) {
		var (
			absPath string
			err     error
		)
		if isImg {
			absPath, _, _, err = office.ResolveReadableImagePath(root, relPath)
		} else {
			absPath, _, _, err = office.ResolveReadablePreviewPath(root, relPath, true)
		}
		if err != nil {
			return "", false, false
		}
		if fi, sErr := os.Stat(absPath); sErr == nil && !fi.IsDir() {
			return absPath, true, true
		}
		return absPath, false, true
	}

	var fallback string
	if len(roots) == 0 {
		if absPath, exists, ok := tryResolve(""); ok {
			if exists {
				return absPath, true
			}
			fallback = absPath
		}
	} else {
		for _, r := range roots {
			if absPath, exists, ok := tryResolve(r); ok {
				if exists {
					return absPath, true
				}
				if fallback == "" {
					fallback = absPath
				}
			}
		}
	}
	if fallback != "" {
		return fallback, true
	}
	if isLocal {
		return app.resolveWorkspaceLocalFilePath(relPath)
	}
	return "", false
}

func previewLocalFileFallback(localPath, relPath string, offsetRow, maxRows, maxCols int) (*protocol.WorkspaceTablePreview, error) {
	ext := strings.ToLower(path.Ext(relPath))
	data, err := os.ReadFile(localPath)
	if err != nil {
		return nil, err
	}
	if ext == ".csv" || ext == ".tsv" {
		content := strings.TrimPrefix(string(data), "\xEF\xBB\xBF")
		r := csv.NewReader(strings.NewReader(content))
		r.FieldsPerRecord = -1
		if ext == ".tsv" {
			r.Comma = '\t'
		}
		records, err := r.ReadAll()
		if err != nil {
			return nil, err
		}
		var headers []string
		var dataRows [][]string
		if len(records) > 0 {
			headers = records[0]
			if len(headers) > maxCols {
				headers = headers[:maxCols]
			}
			dataRows = records[1:]
		}
		totalRows := len(dataRows)
		totalCols := len(headers)
		start := min(max(0, offsetRow), totalRows)
		end := min(start+maxRows, totalRows)
		pageRows := make([][]string, 0, end-start)
		for _, row := range dataRows[start:end] {
			if len(row) > maxCols {
				row = row[:maxCols]
			}
			if len(row) > totalCols {
				totalCols = len(row)
			}
			pageRows = append(pageRows, row)
		}
		return &protocol.WorkspaceTablePreview{
			Path:      relPath,
			Format:    strings.TrimPrefix(ext, "."),
			TotalRows: totalRows,
			TotalCols: totalCols,
			OffsetRow: start,
			Headers:   headers,
			Rows:      pageRows,
			Truncated: end < totalRows,
		}, nil
	}

	const maxTextBytes = 256 * 1024
	truncated := false
	if len(data) > maxTextBytes {
		data = data[:maxTextBytes]
		truncated = true
	}
	return &protocol.WorkspaceTablePreview{
		Path:        relPath,
		Format:      strings.TrimPrefix(ext, "."),
		TextPreview: string(data),
		Truncated:   truncated,
	}, nil
}

func (app *App) openArtifactBackups(relPath string) {
	relPath = strings.TrimSpace(relPath)
	if relPath == "" {
		return
	}
	if app.backupsTargetPath == relPath {
		app.backupsTargetPath = ""
		app.backupsList = nil
		app.backupsErr = ""
		app.notifyOffice()
		return
	}
	app.backupsTargetPath = relPath
	app.backupsList = nil
	app.backupsErr = ""

	hostID, projID, wtID, _, _ := app.resolveWorkspaceScope()
	if app.pool == nil || !app.hasLivePoolHost(hostID) {
		app.backupsLoading = false
		app.notifyOffice()
		return
	}
	resolvedHost := app.resolvePoolHostID(hostID)
	app.backupsLoading = true
	app.notifyOffice()
	app.bgWG.Add(1)
	go func(p string) {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 10*time.Second)
		defer cancel()
		res, err := app.pool.ListWorkspaceBackups(ctx, resolvedHost, protocol.WorkspaceBackupsParams{
			ProjectID:  projID,
			WorktreeID: wtID,
			Path:       p,
		})
		out := &pendingBackupsOutcome{
			targetPath: p,
			backups:    res.Backups,
		}
		if err != nil {
			out.err = err.Error()
		}
		app.officeMu.Lock()
		app.pendingOffice.backups = out
		app.officeMu.Unlock()
		app.invalidateUI()
	}(relPath)
}

func (app *App) restoreArtifactBackup(backupID string) {
	backupID = strings.TrimSpace(backupID)
	if backupID == "" || app.backupsRestoringID != "" {
		return
	}
	hostID, projID, wtID, _, _ := app.resolveWorkspaceScope()
	if app.pool == nil || !app.hasLivePoolHost(hostID) {
		app.showToastError(app.msgs().RemoteHostDisconnectedErr())
		return
	}
	resolvedHost := app.resolvePoolHostID(hostID)
	app.backupsRestoringID = backupID
	app.notifyOffice()
	app.bgWG.Add(1)
	go func(id string) {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 15*time.Second)
		defer cancel()
		res, err := app.pool.RestoreWorkspaceBackup(ctx, resolvedHost, protocol.WorkspaceRestoreBackupParams{
			ProjectID:  projID,
			WorktreeID: wtID,
			BackupID:   id,
		})
		out := &pendingBackupRestoreOutcome{
			backupID:     id,
			restoredPath: res.RestoredPath,
		}
		if err != nil {
			out.err = err.Error()
		}
		app.officeMu.Lock()
		app.pendingOffice.backupRestore = out
		app.officeMu.Unlock()
		app.invalidateUI()
	}(backupID)
}

// -----------------------------------------------------------------------------
// Right Panel: Artifacts Tab & Native Previewer
// -----------------------------------------------------------------------------

func (app *App) renderArtifactsTab() {
	ui.DynamicOn(func() bool {
		app.officeRev.Get()
		return app.previewOpen
	}, func(inPreview bool) {
		if inPreview {
			app.renderArtifactPreview()
			return
		}
		app.renderArtifactsBrowser()
	})
}

func (app *App) renderArtifactsBrowser() {
	querySig := ensureString(&app.artifactsQuery)

	ui.Column().Key("artifacts-browser").
		Style(s.Width(s.Fill), s.Height(s.Fill)).
		Children(func() {
			// Search & Category filter bar
			ui.Column().
				Style(
					s.Width(s.Fill),
					s.Padding(Space2, SpaceSnug),
					s.Gap(Space1),
					s.BorderWidth(0, 0, 1, 0),
					s.BorderColor(s.Palette.Border),
				).
				Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(Space1), s.Align(s.Center)).Children(func() {
						ui.TextInput(querySig).
							Placeholder(func() string {
								app.themeRev.Get()
								return app.msgs().ArtifactsSearchPlaceholder()
							}).
							Key("artifacts-search-input").
							Style(s.Grow(1), s.MinWidth(0), s.Height(28), s.FontSize(12), s.Padding(0, Space2)).
							OnChange(func() {
								app.ensureArtifactsLoaded(true)
							})

						ui.Button(func() string {
							app.themeRev.Get()
							return app.msgs().ArtifactsRefresh()
						}).Key("btn-artifacts-refresh").
							KeepFocus().
							Style(s.Padding(4, Space2), s.NoShrink(true)).
							OnClick(func() {
								app.ensureArtifactsLoaded(true)
							})
					})

					ui.Row().Style(s.Width(s.Fill), s.Gap(Space1), s.Wrap(true)).Children(func() {
						cats := []struct {
							id      string
							labelFn func() string
						}{
							{"", func() string { return app.msgs().ArtifactsFilterAll() }},
							{protocol.ArtifactCategorySpreadsheet, func() string { return app.msgs().ArtifactsFilterSheets() }},
							{protocol.ArtifactCategoryDocument, func() string { return app.msgs().ArtifactsFilterDocs() }},
							{protocol.ArtifactCategoryPDF, func() string { return app.msgs().ArtifactsFilterPDF() }},
							{protocol.ArtifactCategoryImage, func() string { return app.msgs().ArtifactsFilterImages() }},
						}
						for _, cat := range cats {
							cat := cat
							keyID := cat.id
							if keyID == "" {
								keyID = "all"
							}
							activeFn := func() bool {
								app.officeRev.Get()
								return app.artifactsCategory == cat.id
							}
							btn := ui.ButtonBase().Key("artifacts-cat-"+keyID).
								Role(ui.RoleRadio).
								Checked(activeFn).
								Label(func() string {
									app.themeRev.Get()
									return cat.labelFn()
								}).
								KeepFocus().
								Style(
									s.Padding(2, SpaceTight),
									s.Radius(RadiusPill),
									s.BorderWidth(1),
									s.Cursor(s.CursorPointer),
									s.Dynamic(func() s.Attr {
										app.themeRev.Get()
										spec := app.currentTheme()
										if activeFn() {
											return s.Of(
												s.Background(s.Palette.Accent.Alpha(0.14)),
												s.BorderColor(s.Palette.Accent.Alpha(0.50)),
											)
										}
										return s.Of(
											s.Background(spec.Transparent),
											s.BorderColor(spec.Tokens.HairlineBorder),
											s.Hover(s.Background(s.Palette.SurfaceHover)),
										)
									}),
								)
							btn.Children(func() {
								ui.Text(func() string {
									app.themeRev.Get()
									return cat.labelFn()
								}).Style(
									s.FontSize(11),
									s.SingleLine(true),
									s.TextColor(func() s.Color {
										if activeFn() {
											return s.Palette.Accent
										}
										return s.Palette.TextMuted
									}),
								)
							})
							btn.OnClick(func() {
								if app.artifactsCategory != cat.id {
									app.artifactsCategory = cat.id
									app.ensureArtifactsLoaded(true)
								}
							})
						}
					})
				})

			// Artifacts list
			ui.ScrollView().Key("artifacts-list-scroll").
				TrackScroll(app.artifactsScroll).
				Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).
				Children(func() {
					ui.Dynamic(func() {
						app.officeRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						spec := app.currentTheme()
						m := app.msgs()
						_, _, _, _, isLocal := app.resolveWorkspaceScope()

						if app.artifactsLoading && len(app.artifactsList) == 0 {
							ui.Column().Style(s.Width(s.Fill), s.Padding(24, 16), s.Align(s.Center)).Children(func() {
								ui.Text(m.ArtifactsLoading()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
							})
							return
						}
						if app.artifactsErr != "" {
							ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(Space1)).Children(func() {
								ui.Text(app.artifactsErr).Role(ui.RoleAlert).Style(s.FontSize(12), s.TextColor(spec.BadgeDeletion))
							})
							return
						}

						qLower := strings.ToLower(strings.TrimSpace(querySig.Get()))
						var visible []protocol.ArtifactInfo
						for _, art := range app.artifactsList {
							if app.artifactsCategory != "" && !strings.EqualFold(art.Category, app.artifactsCategory) {
								continue
							}
							if qLower != "" && !strings.Contains(strings.ToLower(art.Path), qLower) && !strings.Contains(strings.ToLower(art.Name), qLower) {
								continue
							}
							visible = append(visible, art)
						}

						if len(visible) == 0 {
							ui.Column().Style(s.Width(s.Fill), s.Padding(Space5, Space4), s.Align(s.Center), s.Gap(Space3)).Children(func() {
								renderMascotIfRoom(mascotEmpty, mascotPanelHeightDp, mascotPanelMinHeightDp)
								ui.Text(m.ArtifactsEmpty()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
							})
							return
						}

						ui.Column().Style(s.Width(s.Fill), s.Padding(Space2, SpaceSnug), s.Gap(SpaceTight)).Children(func() {
							for i, art := range visible {
								art := art
								idx := i
								badge := artifactCategoryBadge(art.Category, art.Name)
								canPreview := art.Previewable ||
									protocol.IsPreviewableTableExt(art.Path) ||
									isDesktopPreviewableDocExt(art.Path) ||
									protocol.IsPreviewableOrVectorImageExt(art.Path)

								metaParts := make([]string, 0, 3)
								if dir := path.Dir(strings.ReplaceAll(art.Path, "\\", "/")); dir != "." && dir != "" {
									metaParts = append(metaParts, dir)
								}
								if art.SizeBytes > 0 {
									metaParts = append(metaParts, formatHumanBytes(art.SizeBytes))
								}
								if age := formatRelativeAge(art.ModifiedAt); age != "" {
									metaParts = append(metaParts, age)
								}

								ui.Column().Key(fmt.Sprintf("artifact-card-%d-%s", idx, art.Path)).
									Style(
										s.Width(s.Fill),
										s.Padding(Space2, SpaceSnug),
										s.Gap(Space1),
										s.Radius(RadiusMD),
										s.Background(spec.Tokens.CardBg),
										s.BorderWidth(1),
										s.BorderColor(spec.Tokens.HairlineBorder),
									).
									Children(func() {
										ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space1)).Children(func() {
											ui.Text(badge).Style(
												s.FontSize(9.5),
												s.FontWeight(s.Bold),
												s.SingleLine(true),
												s.NoShrink(true),
												s.TextColor(s.Palette.Accent),
												s.Background(s.Palette.Accent.Alpha(0.14)),
												s.Padding(1, 5),
												s.Radius(RadiusSM),
											)
											ui.Text(art.Name).
												Style(s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.Text)).
												TruncateMiddle().
												Tooltip(art.Path)
											if art.HasBackup {
												ui.Text(m.ArtifactsBackupBadge()).Style(
													s.FontSize(9.5),
													s.FontWeight(s.Bold),
													s.SingleLine(true),
													s.NoShrink(true),
													s.TextColor(spec.BadgeSuccess),
													s.Background(spec.BadgeSuccess.Alpha(0.14)),
													s.Padding(1, 5),
													s.Radius(RadiusSM),
												)
											}
										})

										if len(metaParts) > 0 {
											ui.Text(strings.Join(metaParts, " · ")).
												Style(s.FontSize(10.5), s.FontFeatures("tnum"), s.SingleLine(true), s.TextColor(s.Palette.TextMuted)).
												TruncateMiddle()
										}

										ui.Row().Style(s.Width(s.Fill), s.Gap(Space1), s.Wrap(true)).Children(func() {
											renderAct := func(btnKey, label string, primary bool, onClick func()) {
												btn := ui.ButtonBase().Key(btnKey).
													Role(ui.RoleButton).
													Label(label).
													KeepFocus().
													Style(
														s.Padding(2, SpaceTight),
														s.Radius(RadiusSM),
														s.BorderWidth(1),
														s.Cursor(s.CursorPointer),
														s.Dynamic(func() s.Attr {
															app.themeRev.Get()
															curSpec := app.currentTheme()
															if primary {
																return s.Of(
																	s.Background(s.Palette.Accent.Alpha(0.14)),
																	s.BorderColor(s.Palette.Accent.Alpha(0.40)),
																	s.Hover(s.Background(s.Palette.Accent.Alpha(0.22))),
																)
															}
															return s.Of(
																s.Background(curSpec.Transparent),
																s.BorderColor(curSpec.Tokens.HairlineBorder),
																s.Hover(s.Background(s.Palette.SurfaceHover)),
															)
														}),
													)
												btn.Children(func() {
													col := s.Palette.TextMuted
													if primary {
														col = s.Palette.Accent
													}
													ui.Text(label).Style(s.FontSize(11), s.SingleLine(true), s.TextColor(col))
												})
												btn.OnClick(onClick)
											}

											if canPreview {
												renderAct(fmt.Sprintf("btn-artifact-preview-%d", idx), m.ArtifactsActionPreview(), true, func() {
													app.openArtifactPreview(art.Path, art.Category)
												})
											}
											if !isBlockedSystemOpenExecutable(art.Path) {
												renderAct(fmt.Sprintf("btn-artifact-open-%d", idx), m.ArtifactsActionOpen(), false, func() {
													app.openWorkspaceFileWithSystemApp(art.Path)
												})
											}
											if isLocal {
												renderAct(fmt.Sprintf("btn-artifact-reveal-%d", idx), m.ArtifactsActionReveal(), false, func() {
													app.revealWorkspaceFileInFolder(art.Path)
												})
											}
											renderAct(fmt.Sprintf("btn-artifact-save-%d", idx), m.ArtifactsActionSaveAs(), false, func() {
												app.saveWorkspaceFileCopy(art.Path)
											})
											if art.HasBackup || app.pool != nil {
												renderAct(fmt.Sprintf("btn-artifact-backups-%d", idx), m.ArtifactsActionBackups(), false, func() {
													app.openArtifactBackups(art.Path)
												})
											}
										})

										if app.backupsTargetPath == art.Path {
											app.renderArtifactBackupsDrawer(spec, art.Path)
										}
									})
							}
						})
					})
				})
		})
}

func (app *App) renderArtifactBackupsDrawer(spec ThemeSpec, relPath string) {
	m := app.msgs()
	ui.Column().Key("artifact-backups-drawer-"+relPath).
		Style(
			s.Width(s.Fill),
			s.Padding(Space2),
			s.Gap(Space1),
			s.Radius(RadiusSM),
			s.Background(spec.Tokens.TrayBg),
			s.BorderWidth(1),
			s.BorderColor(spec.Tokens.HairlineBorder),
		).
		Children(func() {
			ui.Text(m.ArtifactsBackupsTitle()).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			if app.backupsLoading {
				ui.Text(m.PreviewLoading()).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				return
			}
			if app.backupsErr != "" {
				ui.Text(app.backupsErr).Role(ui.RoleAlert).Style(s.FontSize(11), s.TextColor(spec.BadgeDeletion))
				return
			}
			if len(app.backupsList) == 0 {
				ui.Text(m.ArtifactsBackupsEmpty()).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				return
			}
			for _, bk := range app.backupsList {
				bk := bk
				restoring := app.backupsRestoringID == bk.ID
				label := m.ArtifactsBackupRestoreBtn()
				if restoring {
					label = m.ArtifactsBackupRestoringBtn()
				}
				meta := formatRelativeAge(bk.CreatedAt) + " · " + formatHumanBytes(bk.SizeBytes)
				if bk.Reason != "" {
					meta += " · " + bk.Reason
				}
				ui.Row().Key("backup-row-"+bk.ID).Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space1)).Children(func() {
					ui.Text(meta).Style(s.FontSize(10.5), s.FontFeatures("tnum"), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.TextMuted)).TruncateMiddle()
					ui.Button(label).Key("btn-backup-restore-"+bk.ID).
						Disabled(app.backupsRestoringID != "").
						KeepFocus().
						Style(s.Padding(2, Space2), s.NoShrink(true)).
						OnClick(func() {
							app.restoreArtifactBackup(bk.ID)
						})
				})
			}
		})
}

func (app *App) renderArtifactPreview() {
	ui.Dynamic(func() {
		app.officeRev.Get()
		app.themeRev.Get()
		spec := app.currentTheme()
		m := app.msgs()
		tbl := app.previewTable
		hasGrid := tbl != nil && (len(tbl.Headers) > 0 || len(tbl.Rows) > 0)
		hasDoc := tbl != nil && strings.TrimSpace(tbl.TextPreview) != ""
		hasImg := app.previewImage != nil

		ui.Column().Key("artifact-preview-pane").
			Style(s.Width(s.Fill), s.Height(s.Fill)).
			Children(func() {
				// Preview header toolbar
				ui.Column().
					Style(
						s.Width(s.Fill),
						s.Padding(Space2, SpaceSnug),
						s.Gap(Space1),
						s.Background(s.Palette.Surface),
						s.BorderWidth(0, 0, 1, 0),
						s.BorderColor(s.Palette.Border),
					).
					Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space1)).Children(func() {
							ui.Button("← "+m.PreviewBackBtn()).Key("btn-preview-back").
								KeepFocus().
								Style(s.Padding(3, Space2), s.NoShrink(true)).
								OnClick(func() {
									app.closeArtifactPreview()
								})
							ui.Text(app.previewName).
								Style(s.FontSize(12), s.FontWeight(s.Bold), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.Text)).
								TruncateMiddle().
								Tooltip(app.previewPath)
						})

						// Action buttons row
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space1), s.Wrap(true)).Children(func() {
							if hasGrid {
								mdTbl := protocol.MarkdownTable{
									Headers: tbl.Headers,
									Rows:    tbl.Rows,
								}
								ui.Button(m.PreviewCopyExcel()).Key("btn-preview-copy-excel").
									KeepFocus().
									Style(s.Padding(3, Space2)).
									OnClick(func() {
										app.writeClipboardText(client.FormatMarkdownTableTSV(mdTbl))
										app.showToastSuccess(app.msgs().PreviewCopiedTSVToast())
									})
								ui.Button(m.PreviewExportCSV()).Key("btn-preview-export-csv").
									KeepFocus().
									Style(s.Padding(3, Space2)).
									OnClick(func() {
										csvName := strings.TrimSuffix(app.previewName, path.Ext(app.previewName)) + ".csv"
										if csvName == ".csv" {
											csvName = "export.csv"
										}
										app.exportMarkdownTableCSV(mdTbl, csvName)
									})
							}
							if hasDoc {
								textCopy := tbl.TextPreview
								ui.Button(m.PreviewCopyText()).Key("btn-preview-copy-text").
									KeepFocus().
									Style(s.Padding(3, Space2)).
									OnClick(func() {
										app.writeClipboardText(textCopy)
										app.showToastSuccess(app.msgs().AssistantExportCopiedTextToast())
									})
							}
							if hasImg {
								zoomLabel := m.PreviewZoomActual()
								if app.previewImageZoom {
									zoomLabel = m.PreviewZoomFit()
								}
								ui.Button(zoomLabel).Key("btn-preview-zoom").
									KeepFocus().
									Style(s.Padding(3, Space2)).
									OnClick(func() {
										app.previewImageZoom = !app.previewImageZoom
										app.notifyOffice()
									})
							}
							if app.previewPath != "" && !isSupportedInlineDataImageURI(app.previewPath) {
								p := app.previewPath
								if !isBlockedSystemOpenExecutable(p) {
									ui.Button(m.PreviewOpenInApp()).Key("btn-preview-open-app").
										KeepFocus().
										Style(s.Padding(3, Space2)).
										OnClick(func() {
											app.openWorkspaceFileWithSystemApp(p)
										})
								}
								ui.Button(m.ArtifactsActionSaveAs()).Key("btn-preview-save-as").
									KeepFocus().
									Style(s.Padding(3, Space2)).
									OnClick(func() {
										app.saveWorkspaceFileCopy(p)
									})
							}
						})

						// Multi-sheet switcher bar for workbooks
						if tbl != nil && len(tbl.Sheets) > 1 {
							ui.Row().Key("preview-sheet-bar").Style(s.Width(s.Fill), s.Gap(Space1), s.Wrap(true)).Children(func() {
								for si, sh := range tbl.Sheets {
									sh := sh
									isActive := sh == tbl.ActiveSheet || (tbl.ActiveSheet == "" && si == 0)
									btn := ui.ButtonBase().Key(fmt.Sprintf("btn-preview-sheet-%d", si)).
										Role(ui.RoleTab).
										Checked(isActive).
										Label(sh).
										KeepFocus().
										Style(
											s.Padding(2, Space2),
											s.Radius(RadiusSM),
											s.BorderWidth(1),
											s.Cursor(s.CursorPointer),
											s.Dynamic(func() s.Attr {
												app.themeRev.Get()
												curSpec := app.currentTheme()
												if isActive {
													return s.Of(
														s.Background(s.Palette.Accent.Alpha(0.14)),
														s.BorderColor(s.Palette.Accent.Alpha(0.55)),
													)
												}
												return s.Of(
													s.Background(curSpec.Transparent),
													s.BorderColor(curSpec.Tokens.HairlineBorder),
													s.Hover(s.Background(s.Palette.SurfaceHover)),
												)
											}),
										)
									btn.Children(func() {
										col := s.Palette.TextMuted
										if isActive {
											col = s.Palette.Accent
										}
										ui.Text(sh).Style(s.FontSize(11), s.SingleLine(true), s.TextColor(col))
									})
									btn.OnClick(func() {
										if !isActive && app.previewPath != "" {
											app.loadArtifactPreview(app.previewPath, sh, 0)
										}
									})
								}
							})
						}

						// Dimensions + pagination controls
						if hasGrid {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2)).Children(func() {
								ui.Text(m.PreviewDimensions(tbl.TotalRows, tbl.TotalCols)).
									Style(s.FontSize(11), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted))
								if tbl.Truncated || tbl.OffsetRow > 0 {
									ui.Text(m.PreviewTruncatedBanner(len(tbl.Rows), tbl.TotalRows)).
										Style(s.FontSize(10.5), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted))
								}
								ui.Spacer()
								if app.previewPath != "" && tbl.OffsetRow > 0 {
									ui.Button(m.PreviewPrevPage()).Key("btn-preview-prev-page").
										KeepFocus().
										Style(s.Padding(2, SpaceTight)).
										OnClick(func() {
											prev := max(0, tbl.OffsetRow-previewTablePageSize)
											app.loadArtifactPreview(app.previewPath, app.previewSheet, prev)
										})
								}
								if app.previewPath != "" && tbl.Truncated {
									ui.Button(m.PreviewNextPage()).Key("btn-preview-next-page").
										KeepFocus().
										Style(s.Padding(2, SpaceTight)).
										OnClick(func() {
											next := tbl.OffsetRow + len(tbl.Rows)
											app.loadArtifactPreview(app.previewPath, app.previewSheet, next)
										})
								}
							})
						}
					})

				// Preview body
				if app.previewLoading {
					ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(24)).Children(func() {
						ui.Text(m.PreviewLoading()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					})
					return
				}
				if app.previewErr != "" {
					ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Padding(16)).Children(func() {
						ui.Text(app.previewErr).Role(ui.RoleAlert).Style(s.FontSize(12), s.TextColor(spec.BadgeDeletion))
					})
					return
				}

				if hasImg {
					ui.ScrollView().Key("preview-image-scroll").
						TrackScroll(app.previewScroll).
						Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).
						Children(func() {
							ui.Box().Style(s.Width(s.Fill), s.Padding(Space3), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
								imgSrc := app.previewImage
								imgEl := ui.Image(func() ui.ImageSource { return imgSrc })
								if !app.previewImageZoom {
									imgEl = imgEl.Fit(ui.Contain)
								}
								el := imgEl.Key("preview-image-view")
								if !app.previewImageZoom {
									el.Style(s.MaxWidth(s.Fill), s.MaxHeight(560))
								}
							})
						})
					return
				}

				if hasGrid {
					app.renderNativeSpreadsheetGrid(spec, tbl)
					return
				}

				if hasDoc {
					ui.ScrollView().Key("preview-doc-scroll").
						TrackScroll(app.previewScroll).
						Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).
						Children(func() {
							ui.Column().Style(s.Width(s.Fill), s.Padding(Space3), s.Gap(Space2)).Children(func() {
								ext := strings.ToLower(path.Ext(app.previewPath))
								if ext == ".md" || ext == ".markdown" || ext == ".mdx" || strings.EqualFold(tbl.Format, "md") || strings.EqualFold(tbl.Format, "mdx") {
									previewBaseDir := previewMarkdownBaseDir(app.previewPath)
									mv := markdown.View(preprocessMarkdownForDisplay(tbl.TextPreview), &app.mdPreviewOpts)
									app.registerMarkdownView(-1, 0, mv)
									ui.OnCleanup(func() {
										app.unregisterMarkdownView(-1, 0, mv)
									})
									app.renderAssistantInlineImageGalleryWithBaseDir("preview-md-gallery", tbl.TextPreview, previewBaseDir)
								} else {
									ui.Text(tbl.TextPreview).Selectable().Style(s.FontSize(12.5), s.TextColor(s.Palette.Text))
								}
							})
						})
					return
				}

				ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(24)).Children(func() {
					ui.Text(m.ArtifactsEmpty()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			})
	})
}

func (app *App) renderNativeSpreadsheetGrid(spec ThemeSpec, tbl *protocol.WorkspaceTablePreview) {
	colCount := len(tbl.Headers)
	for _, r := range tbl.Rows {
		if len(r) > colCount {
			colCount = len(r)
		}
	}
	if colCount == 0 {
		return
	}

	ui.ScrollView().Key("preview-grid-scroll").
		TrackScroll(app.previewScroll).
		Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Overflow(s.ScrollBoth)).
		Children(func() {
			ui.Column().Key("preview-grid-table").
				Style(s.Padding(Space2, SpaceSnug)).
				Children(func() {
					// Header row
					ui.Row().Key("preview-grid-header").
						Style(
							s.Background(spec.Tokens.TrayBg),
							s.BorderWidth(1),
							s.BorderColor(spec.Tokens.HairlineBorder),
						).
						Children(func() {
							ui.Box().Style(
								s.Width(42),
								s.NoShrink(true),
								s.Padding(Space1, SpaceTight),
								s.BorderWidth(0, 1, 0, 0),
								s.BorderColor(spec.Tokens.HairlineBorder),
							).Children(func() {
								ui.Text("#").Style(s.FontSize(11), s.FontWeight(s.Bold), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted))
							})
							for ci := 0; ci < colCount; ci++ {
								hdr := ""
								if ci < len(tbl.Headers) {
									hdr = tbl.Headers[ci]
								}
								if hdr == "" {
									hdr = fmt.Sprintf("C%d", ci+1)
								}
								ui.Box().Style(
									s.Width(132),
									s.NoShrink(true),
									s.Padding(Space1, Space2),
									s.BorderWidth(0, 1, 0, 0),
									s.BorderColor(spec.Tokens.HairlineBorder),
								).Children(func() {
									ui.Text(hdr).Selectable().
										Style(s.FontSize(11.5), s.FontWeight(s.Bold), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(s.Palette.Text)).
										Tooltip(hdr)
								})
							}
						})

					// Data rows
					for ri, row := range tbl.Rows {
						rowNum := tbl.OffsetRow + ri + 1
						ui.Row().Key(fmt.Sprintf("preview-grid-row-%d", rowNum)).
							Style(
								s.BorderWidth(0, 1, 1, 1),
								s.BorderColor(spec.Tokens.HairlineBorder),
							).
							Children(func() {
								ui.Box().Style(
									s.Width(42),
									s.NoShrink(true),
									s.Padding(Space1, SpaceTight),
									s.BorderWidth(0, 1, 0, 0),
									s.BorderColor(spec.Tokens.HairlineBorder),
								).Children(func() {
									ui.Text(fmt.Sprintf("%d", rowNum)).Style(s.FontSize(11), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted))
								})
								for ci := 0; ci < colCount; ci++ {
									cell := ""
									if ci < len(row) {
										cell = row[ci]
									}
									ui.Box().Style(
										s.Width(132),
										s.NoShrink(true),
										s.Padding(Space1, Space2),
										s.BorderWidth(0, 1, 0, 0),
										s.BorderColor(spec.Tokens.HairlineBorder),
									).Children(func() {
										ui.Text(cell).Selectable().
											Style(s.FontSize(11.5), s.FontFeatures("tnum"), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(s.Palette.Text)).
											Tooltip(cell)
									})
								}
							})
					}
				})
		})
}

// -----------------------------------------------------------------------------
// Right Panel: Document Outline Tab
// -----------------------------------------------------------------------------

func (app *App) resolveOutlineTarget() (title string, headings []protocol.OutlineHeading, targetMsgID, targetMsgIdx int) {
	if app.previewOpen && app.previewTable != nil && strings.TrimSpace(app.previewTable.TextPreview) != "" {
		ext := strings.ToLower(path.Ext(app.previewPath))
		if ext == ".md" || ext == ".markdown" || ext == ".mdx" || strings.EqualFold(app.previewTable.Format, "md") || strings.EqualFold(app.previewTable.Format, "mdx") {
			meta := app.cachedMarkdownMeta(app.previewTable.TextPreview, false)
			return app.previewName, meta.outline, -1, -1
		}
	}
	th := app.activeThread()
	if th == nil || len(th.Messages) == 0 {
		return "", nil, -1, -1
	}

	if app.outlineTargetMsgID > 0 {
		for idx, msg := range th.Messages {
			if msg != nil && msg.ID == app.outlineTargetMsgID && strings.TrimSpace(msg.Content) != "" {
				meta := app.cachedMarkdownMeta(msg.Content, false)
				return th.Title, meta.outline, msg.ID, idx
			}
		}
	}

	if app.focusedMsgIdx >= 0 && app.focusedMsgIdx < len(th.Messages) {
		msg := th.Messages[app.focusedMsgIdx]
		if msg != nil && msg.Role == protocol.RoleAssistant {
			if meta := app.cachedMarkdownMeta(msg.Content, false); len(meta.outline) > 0 {
				return th.Title, meta.outline, msg.ID, app.focusedMsgIdx
			}
		}
	}

	for idx := len(th.Messages) - 1; idx >= 0; idx-- {
		msg := th.Messages[idx]
		if msg != nil && msg.Role == protocol.RoleAssistant {
			if meta := app.cachedMarkdownMeta(msg.Content, false); len(meta.outline) > 0 {
				return th.Title, meta.outline, msg.ID, idx
			}
		}
	}
	return th.Title, nil, -1, -1
}

func (app *App) renderOutlineTab() {
	ui.ScrollView().Key("outline-scroll").
		TrackScroll(app.outlineScroll).
		Style(s.Width(s.Fill), s.Height(s.Fill)).
		Children(func() {
			ui.Dynamic(func() {
				app.officeRev.Get()
				app.timelineRev.Get()
				ensureInt(&app.focusedMsgIdxSig).Get()
				app.shellRev.Get()
				app.themeRev.Get()
				m := app.msgs()

				docTitle, headings, targetMsgID, targetMsgIdx := app.resolveOutlineTarget()

				ui.Column().Key("outline-body").
					Style(s.Width(s.Fill), s.Padding(Space3, SpaceSnug), s.Gap(Space1)).
					Children(func() {
						ui.Text(m.OutlineTitle()).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
						if docTitle != "" && len(headings) > 0 {
							ui.Text(docTitle).Style(s.FontSize(11), s.SingleLine(true), s.TextColor(s.Palette.TextMuted)).TruncateMiddle()
						}

						if len(headings) == 0 {
							ui.Column().Style(s.Width(s.Fill), s.Padding(20, 8), s.Align(s.Center)).Children(func() {
								ui.Text(m.OutlineEmpty()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
							})
							return
						}

						for i, h := range headings {
							h := h
							indent := float32(max(0, h.Level-1)) * 12
							row := ui.Row().Key(fmt.Sprintf("outline-heading-%d-%s", i, h.Slug)).
								Role(ui.RoleButton).
								Label(h.Title).
								Focusable().
								KeepFocus().
								Style(
									s.Width(s.Fill),
									s.Padding(Space1, Space2, Space1, Space2+indent),
									s.Gap(Space1),
									s.Radius(RadiusSM),
									s.Align(s.Center),
									s.Cursor(s.CursorPointer),
									s.Hover(s.Background(s.Palette.SurfaceHover)),
								)
							row.Children(func() {
								ui.Text(fmt.Sprintf("H%d", h.Level)).Style(
									s.FontSize(9.5),
									s.FontWeight(s.Bold),
									s.FontFeatures("tnum"),
									s.SingleLine(true),
									s.NoShrink(true),
									s.TextColor(s.Palette.TextMuted),
								)
								fontW := s.Regular
								if h.Level <= 2 {
									fontW = s.Medium
								}
								ui.Text(h.Title).Style(
									s.FontSize(12),
									s.FontWeight(fontW),
									s.SingleLine(true),
									s.Grow(1),
									s.MinWidth(0),
									s.TextColor(s.Palette.Text),
								).TruncateMiddle()
							})
							row.OnClick(func() {
								if targetMsgIdx >= 0 {
									targetRow := app.timelineRowForOutlineHeading(targetMsgIdx, h)
									app.setFocusedMsgIdx(targetMsgIdx)
									app.timelineList.ScrollTo(targetRow, s.Start)
								}
								if targetMsgID != 0 {
									app.scrollActiveMarkdownAnchor(targetMsgID, h.Slug)
								}
								app.showToastInfo(app.msgs().OutlineJumpToast(h.Title))
							})
						}
					})
			})
		})
}
