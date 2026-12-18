package chatops

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/coollabsio/jean/internal/chat/sessions"
	"github.com/coollabsio/jean/internal/chat/store"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/integrations/github"
	"github.com/coollabsio/jean/internal/preferences"
	"github.com/coollabsio/jean/internal/projects"
)

// cleanup_deleted_items: the retention purge of closed sessions and archived
// worktrees, then the orphan janitors. It runs at startup and then daily.

// lcRetentionDays is how long a closed session stays on disk
// (DELETED_ITEM_RETENTION_DAYS).
const lcRetentionDays = 30

func init() {
	core.CommandRequired("cleanup_deleted_items", nil, func(_ context.Context, rt *core.Runtime, _ struct{}) (*CleanupResult, error) {
		return lcCleanupDeletedItems(rt)
	})
	core.OnStart(lcStartPurgeLoop)
	core.OnStop(lcStopPurgeLoop)
}

// CleanupResult is the result of cleanup_deleted_items.
type CleanupResult struct {
	DeletedWorktrees     uint32 `json:"deleted_worktrees"`
	DeletedSessions      uint32 `json:"deleted_sessions"`
	DeletedContexts      uint32 `json:"deleted_contexts"`
	DeletedOrphanIndexes uint32 `json:"deleted_orphan_indexes"`
}

func lcCleanupDeletedItems(rt *core.Runtime) (*CleanupResult, error) {
	now := core.NowSecs()
	cutoff := now - min(now, lcRetentionDays*86400)
	result := &CleanupResult{}

	// Archived worktrees are deleted after archive_retention_days (0 = never).
	days := uint64(7)
	if p, err := preferences.Load(rt); err == nil {
		days = uint64(p.ArchiveRetentionDays)
	} else {
		log.Printf("Failed to load preferences, using %d archive retention days: %v", days, err)
	}
	archiveCutoff := now - min(now, days*86400)
	data, err := projects.LoadProjectsData(rt)
	if err != nil {
		return nil, err
	}
	for _, w := range data.Worktrees {
		if days == 0 || w.ArchivedAt == nil || *w.ArchivedAt >= archiveCutoff {
			continue
		}
		lcBeforePurgeLock(w.ID)
		recordsMu.Lock()
		current, err := projects.LoadProjectsData(rt)
		if err != nil {
			recordsMu.Unlock()
			return nil, err
		}
		// The snapshot is stale: the worktree may have been restored (or
		// deleted) since. Purge only what is still archived past the cutoff.
		cw := current.FindWorktree(w.ID)
		if cw == nil || cw.ArchivedAt == nil || *cw.ArchivedAt >= archiveCutoff {
			recordsMu.Unlock()
			continue
		}
		w = *cw
		if projects.CancelWorktreeProcesses != nil {
			projects.CancelWorktreeProcesses(rt, w.ID)
		}
		current.RemoveWorktree(w.ID)
		err = projects.SaveProjectsData(rt, current)
		recordsMu.Unlock()
		if err != nil {
			return nil, err
		}
		if p := data.FindProject(w.ProjectID); p != nil && w.SessionType != projects.SessionBase {
			if err := removeWorktree(p.Path, w.Path); err != nil {
				log.Printf("Failed to remove worktree (may be gone): %v", err)
			}
			if err := deleteBranch(p.Path, w.Branch); err != nil {
				log.Printf("Failed to delete branch (may be gone): %v", err)
			}
		}
		lcDeleteSessionFiles(rt, w.ID, lcSessionIDs(rt, w.ID))
		result.DeletedWorktrees++
	}

	if result.DeletedWorktrees > 0 {
		rt.EmitCacheInvalidation("projects")
	}

	// Sessions closed before the cutoff, in active worktrees.
	data, err = projects.LoadProjectsData(rt)
	if err != nil {
		return nil, err
	}
	for _, w := range data.Worktrees {
		if w.ArchivedAt != nil {
			continue
		}
		ws, err := store.LoadSessions(rt, w.ID)
		if err != nil {
			log.Printf("Skipping purge for worktree %s: %v", w.ID, err)
			continue
		}
		for _, s := range ws.Sessions {
			if s.ArchivedAt == nil || *s.ArchivedAt >= cutoff {
				continue
			}
			if err := sessions.PurgeSession(rt, w.ID, s.ID); err != nil {
				log.Printf("Failed to purge session %s: %v", s.ID, err)
				continue
			}
			result.DeletedSessions++
		}
	}

	// Orphaned indexes first, so the data janitor sees their sessions as orphans.
	result.DeletedOrphanIndexes, _ = store.CleanupOrphanedSessionIndexes(rt)
	_, _ = store.CleanupOrphanedSessionData(rt)
	result.DeletedContexts, _ = github.CleanupOrphanedContexts(rt, lcRetentionDays)
	_, _ = store.CleanupOrphanedCombinedContexts(rt)
	return result, nil
}

// lcBeforePurgeLock is a test seam: it runs before the purge takes
// recordsMu for an expired archived worktree.
var lcBeforePurgeLock = func(worktreeID string) {}

// The startup-and-daily purge loop of each started runtime.
var lcPurgeLoops sync.Map // *core.Runtime -> chan struct{}

func lcStartPurgeLoop(rt *core.Runtime) {
	stop := make(chan struct{})
	if _, loaded := lcPurgeLoops.LoadOrStore(rt, stop); loaded {
		return
	}
	go func() {
		for {
			if _, err := lcCleanupDeletedItems(rt); err != nil {
				log.Printf("Deleted-item purge failed: %v", err)
			}
			select {
			case <-stop:
				return
			case <-time.After(24 * time.Hour):
			}
		}
	}()
}

func lcStopPurgeLoop(rt *core.Runtime) {
	if stop, ok := lcPurgeLoops.LoadAndDelete(rt); ok {
		close(stop.(chan struct{}))
	}
}
