package gui

import (
	"context"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func compareProjectGroupsForDisplay(a, b *projectGroup) bool {
	if a == nil || b == nil {
		return b != nil
	}
	return client.CompareProjectsForDisplay(
		protocol.Project{ID: a.ID, HostID: normalizeSidebarHostID(a.HostID), SortOrder: a.SortOrder},
		protocol.Project{ID: b.ID, HostID: normalizeSidebarHostID(b.HostID), SortOrder: b.SortOrder},
	)
}

func sortProjectGroupsForDisplay(groups []*projectGroup) {
	sort.Slice(groups, func(i, j int) bool {
		return compareProjectGroupsForDisplay(groups[i], groups[j])
	})
}

func (app *App) syncSelectedProjectIndex() {
	if app == nil || len(app.projects) == 0 {
		if app != nil {
			app.selectedProjIdx = 0
			app.selectedProjectID = ""
		}
		return
	}
	targetID := app.selectedProjectID
	if targetID == "" {
		if th := app.activeThread(); th != nil && th.ProjectID != "" {
			targetID = th.ProjectID
		}
	}
	if targetID != "" {
		for i, pg := range app.projects {
			if pg != nil && pg.ID == targetID {
				app.selectedProjIdx = i
				if app.selectedProjectID != "" {
					app.selectedProjectID = pg.ID
				}
				return
			}
		}
	}
	app.selectedProjIdx = max(0, min(app.selectedProjIdx, len(app.projects)-1))
	if pg := app.projects[app.selectedProjIdx]; pg != nil && app.selectedProjectID != "" {
		app.selectedProjectID = pg.ID
	}
}

func (app *App) hostProjectIDsInOrder(hostID string) []string {
	if app == nil || len(app.projects) == 0 {
		return nil
	}
	targetHost := normalizeSidebarHostID(hostID)
	ids := make([]string, 0, len(app.projects))
	seen := make(map[string]bool, len(app.projects))
	for _, pg := range app.projects {
		if pg == nil || pg.ID == "" || seen[pg.ID] {
			continue
		}
		if normalizeSidebarHostID(pg.HostID) != targetHost {
			continue
		}
		seen[pg.ID] = true
		ids = append(ids, pg.ID)
	}
	return ids
}

func (app *App) reorderHostProjects(hostID string, orderedIDs []string) bool {
	if app == nil || len(orderedIDs) < 2 {
		return false
	}
	normHost := normalizeSidebarHostID(hostID)
	hostProjects := make([]*projectGroup, 0, len(app.projects))
	byID := make(map[string]*projectGroup, len(app.projects))
	for _, pg := range app.projects {
		if pg == nil || pg.ID == "" {
			continue
		}
		if normalizeSidebarHostID(pg.HostID) != normHost {
			continue
		}
		if _, dup := byID[pg.ID]; dup {
			continue
		}
		hostProjects = append(hostProjects, pg)
		byID[pg.ID] = pg
	}
	if len(hostProjects) < 2 {
		return false
	}

	finalIDs := make([]string, 0, len(hostProjects))
	seen := make(map[string]bool, len(hostProjects))
	for _, raw := range orderedIDs {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		if _, ok := byID[id]; !ok {
			continue
		}
		seen[id] = true
		finalIDs = append(finalIDs, id)
	}
	if len(finalIDs) < 2 {
		return false
	}
	for _, pg := range hostProjects {
		if !seen[pg.ID] {
			seen[pg.ID] = true
			finalIDs = append(finalIDs, pg.ID)
		}
	}

	curSort := client.NormalizeSidebarSortOrder(app.sidebarSort)
	switchedToManual := curSort != client.SidebarSortManual
	curIDs := app.orderedHostProjectIDs(normHost, curSort)
	if slices.Equal(curIDs, finalIDs) {
		return false
	}

	prevOrders := make(map[string]int, len(hostProjects))
	for _, pg := range hostProjects {
		prevOrders[pg.ID] = pg.SortOrder
	}

	for i, id := range finalIDs {
		if pg := byID[id]; pg != nil {
			pg.SortOrder = i + 1
		}
	}

	if switchedToManual {
		app.sidebarSort = string(client.SidebarSortManual)
		app.persistConfigUpdates([]configFieldUpdate{
			{Section: "layout", Key: "sidebar_sort", Value: strconv.Quote(string(client.SidebarSortManual))},
		})
	}

	sortProjectGroupsForDisplay(app.projects)
	app.syncSelectedProjectIndex()
	app.rebuildFlatThreads()
	app.notifySidebar()
	if switchedToManual {
		app.notifySettings()
	}

	if app.projectReorderSeqByHost == nil {
		app.projectReorderSeqByHost = make(map[string]uint64)
	}
	seq := app.projectReorderSeqByHost[normHost] + 1
	app.projectReorderSeqByHost[normHost] = seq

	if app.pool != nil {
		poolHostID := app.resolvePoolHostID(hostID)
		if poolHostID != "" {
			reqIDs := append([]string(nil), finalIDs...)
			parentCtx := app.bgCtx
			if parentCtx == nil {
				parentCtx = context.Background()
			}
			app.bgWG.Add(1)
			go func() {
				defer app.bgWG.Done()
				ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
				defer cancel()
				if _, err := app.pool.ReorderProjects(ctx, poolHostID, reqIDs); err != nil {
					app.poolMu.Lock()
					app.pendingProjectReorderReverts = append(app.pendingProjectReorderReverts, pendingProjectReorderRevert{
						hostID:     normHost,
						seq:        seq,
						prevOrders: prevOrders,
					})
					app.poolMu.Unlock()
					app.enqueueActionError(err)
				}
				app.poolDirty.Store(true)
				app.invalidateUI()
			}()
		}
	}
	return true
}

func (app *App) reorderProjectRelative(hostID, draggedID, targetID string, insertAfter bool) bool {
	if app == nil {
		return false
	}
	dragged := app.projectByID(strings.TrimSpace(draggedID))
	target := app.projectByID(strings.TrimSpace(targetID))
	if dragged == nil || target == nil || dragged.ID == target.ID {
		return false
	}
	normHost := normalizeSidebarHostID(hostID)
	if normalizeSidebarHostID(dragged.HostID) != normHost || normalizeSidebarHostID(target.HostID) != normHost {
		return false
	}
	allHostIDs := app.orderedHostProjectIDs(normHost, client.NormalizeSidebarSortOrder(app.sidebarSort))
	nextIDs := client.ReorderVisibleProjectIDs(allHostIDs, nil, dragged.ID, target.ID, insertAfter)
	if len(nextIDs) < 2 {
		return false
	}
	rawHostID := target.HostID
	if strings.TrimSpace(rawHostID) == "" {
		rawHostID = hostID
	}
	return app.reorderHostProjects(rawHostID, nextIDs)
}

func (app *App) moveProjectByDelta(projID string, delta int) bool {
	if app == nil || delta == 0 {
		return false
	}
	pg := app.projectByID(strings.TrimSpace(projID))
	if pg == nil {
		return false
	}
	allHostIDs := app.orderedHostProjectIDs(pg.HostID, client.NormalizeSidebarSortOrder(app.sidebarSort))
	fromIdx := slices.Index(allHostIDs, pg.ID)
	if fromIdx < 0 {
		return false
	}
	nextIDs := client.ReorderProjectIDs(allHostIDs, fromIdx, fromIdx+delta)
	if len(nextIDs) < 2 {
		return false
	}
	return app.reorderHostProjects(pg.HostID, nextIDs)
}

func (app *App) moveProjectToTop(projID string) bool {
	if app == nil {
		return false
	}
	pg := app.projectByID(strings.TrimSpace(projID))
	if pg == nil {
		return false
	}
	allHostIDs := app.orderedHostProjectIDs(pg.HostID, client.NormalizeSidebarSortOrder(app.sidebarSort))
	fromIdx := slices.Index(allHostIDs, pg.ID)
	if fromIdx <= 0 {
		return false
	}
	nextIDs := client.ReorderProjectIDs(allHostIDs, fromIdx, 0)
	if len(nextIDs) < 2 {
		return false
	}
	return app.reorderHostProjects(pg.HostID, nextIDs)
}
