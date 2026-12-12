package daemon

import (
	"context"
	"strings"
	"time"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

func (o *Orchestrator) resolveSessionTitleLocale(requested string) string {
	if loc := protocol.NormalizeLocaleTag(requested); loc != "" {
		return loc
	}
	if o != nil {
		if loc := protocol.NormalizeLocaleTag(o.defaultLocale); loc != "" {
			return loc
		}
	}
	return DetectSystemLocale()
}

func (o *Orchestrator) persistSessionTitleLocale(ctx context.Context, projectID, sessionID, locale string) error {
	if o == nil || o.store == nil {
		return nil
	}
	loc := protocol.NormalizeLocaleTag(locale)
	if loc == "" {
		return nil
	}
	return o.store.UpsertMemory(ctx, store.MemoryEntry{
		ProjectID: projectID,
		SessionID: sessionID,
		Scope:     "session",
		Key:       sessionTitleLocaleMemKey,
		Content:   loc,
		UpdatedAt: time.Now().UTC(),
	})
}

func (o *Orchestrator) persistSessionTitleUserLocked(ctx context.Context, projectID, sessionID string) error {
	if o == nil || o.store == nil {
		return nil
	}
	return o.store.UpsertMemory(ctx, store.MemoryEntry{
		ProjectID: projectID,
		SessionID: sessionID,
		Scope:     "session",
		Key:       sessionTitleUserLockedMemKey,
		Content:   "1",
		UpdatedAt: time.Now().UTC(),
	})
}

func (o *Orchestrator) sessionTitleMeta(ctx context.Context, ls *liveSession) (locale string, userLocked bool) {
	if ls == nil {
		return o.resolveSessionTitleLocale(""), false
	}
	ls.mu.Lock()
	if ls.titleMetaLoaded {
		loc := ls.titleLocale
		locked := ls.titleUserLocked
		ls.mu.Unlock()
		if loc == "" {
			loc = o.resolveSessionTitleLocale("")
		}
		return loc, locked
	}
	projectID := ls.projectID
	sessionID := ls.sessionID
	ls.mu.Unlock()

	var loadedLocale string
	var loadedLocked bool
	if o != nil && o.store != nil {
		if entry, ok, err := o.store.GetMemory(ctx, projectID, sessionID, "session", sessionTitleLocaleMemKey); err == nil && ok {
			loadedLocale = protocol.NormalizeLocaleTag(entry.Content)
		}
		if entry, ok, err := o.store.GetMemory(ctx, projectID, sessionID, "session", sessionTitleUserLockedMemKey); err == nil && ok {
			loadedLocked = strings.TrimSpace(entry.Content) == "1" || strings.EqualFold(strings.TrimSpace(entry.Content), "true")
		}
	}
	if loadedLocale == "" {
		loadedLocale = o.resolveSessionTitleLocale("")
	}

	ls.mu.Lock()
	if !ls.titleMetaLoaded {
		ls.titleLocale = loadedLocale
		ls.titleUserLocked = ls.titleUserLocked || loadedLocked
		ls.titleMetaLoaded = true
	}
	loc := ls.titleLocale
	locked := ls.titleUserLocked
	ls.mu.Unlock()
	return loc, locked
}

func (o *Orchestrator) maybeAutoNameSessionFromPrompt(
	ctx context.Context,
	ls *liveSession,
	prompt string,
	attachments []protocol.ContextAttachment,
) {
	if o == nil || o.store == nil || ls == nil {
		return
	}
	titleLocale, userLocked := o.sessionTitleMeta(ctx, ls)
	if userLocked {
		return
	}
	cur, err := o.store.GetSession(ctx, ls.sessionID)
	if err != nil {
		return
	}
	derived := protocol.DeriveSessionAutoTitle(prompt, attachments, titleLocale)
	if !protocol.ShouldAutoNameFromPrompt(cur.Title, derived, userLocked) {
		return
	}
	if strings.TrimSpace(cur.Title) == derived {
		return
	}
	cur.Title = derived
	cur.UpdatedAt = time.Now().UTC()
	if err := o.store.UpdateSession(ctx, cur); err != nil {
		return
	}
	if env, err := o.store.AppendEvent(ctx, cur.ID, "", protocol.EventSessionUpdated, cur); err == nil {
		cur.LastSeq = env.Seq
		o.hub.Publish(env)
	}
}
