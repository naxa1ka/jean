package chatops

import (
	"context"
	"errors"
	"fmt"

	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/platform"
	"github.com/coollabsio/jean/internal/projects"
)

// archive_worktree, unarchive_worktree, list_archived_worktrees: an archived
// worktree keeps its checkout and branch but is hidden from the lists. The
// daily purge (cleanup.go) deletes it after archive_retention_days.

func init() {
	core.CommandRequired("archive_worktree", []string{"worktree_id"}, arArchiveWorktreeCmd)
	core.CommandRequired("unarchive_worktree", []string{"worktree_id"}, arUnarchiveWorktreeCmd)
	core.CommandRequired("list_archived_worktrees", nil, arListArchivedWorktreesCmd)
}

type arArgs struct {
	WorktreeID string `json:"worktreeId"`
}

func arArchiveWorktreeCmd(_ context.Context, rt *core.Runtime, a arArgs) (any, error) {
	if err := arArchiveWorktree(rt, a.WorktreeID); err != nil {
		return nil, err
	}
	rt.EmitCacheInvalidation("projects")
	return nil, nil
}

func arUnarchiveWorktreeCmd(_ context.Context, rt *core.Runtime, a arArgs) (projects.Worktree, error) {
	w, err := arUnarchiveWorktree(rt, a.WorktreeID)
	if err != nil {
		return projects.Worktree{}, err
	}
	rt.EmitCacheInvalidation("projects")
	return w, nil
}

func arListArchivedWorktreesCmd(_ context.Context, rt *core.Runtime, _ struct{}) ([]projects.Worktree, error) {
	return arListArchivedWorktrees(rt)
}

// arArchiveWorktree stops the worktree's processes, then sets archived_at.
func arArchiveWorktree(rt *core.Runtime, id string) error {
	if projects.CancelWorktreeProcesses != nil {
		projects.CancelWorktreeProcesses(rt, id)
	}
	var projectID string
	recordsMu.Lock()
	err := projects.UpdateProjectsData(rt, func(d *projects.ProjectsData) error {
		w := d.FindWorktree(id)
		switch {
		case w == nil:
			return errWorktreeNotFound(id)
		case w.SessionType == projects.SessionBase:
			return errors.New("Base sessions cannot be archived.")
		case w.ArchivedAt != nil:
			return errors.New("Worktree is already archived")
		}
		w.ArchivedAt = core.Ptr(core.NowSecs())
		projectID = w.ProjectID
		return nil
	})
	recordsMu.Unlock()
	if err != nil {
		return err
	}
	lcEmit(rt, "worktree:archived", projects.WorktreeArchivedEvent{ID: id, ProjectID: projectID})
	return nil
}

// arUnarchiveWorktree clears archived_at when the checkout still exists.
func arUnarchiveWorktree(rt *core.Runtime, id string) (projects.Worktree, error) {
	var restored projects.Worktree
	recordsMu.Lock()
	err := projects.UpdateProjectsData(rt, func(d *projects.ProjectsData) error {
		w := d.FindWorktree(id)
		switch {
		case w == nil:
			return errWorktreeNotFound(id)
		case w.ArchivedAt == nil:
			return errors.New("Worktree is not archived")
		case w.SessionType != projects.SessionBase && !platform.Exists(w.Path):
			return fmt.Errorf("Git worktree directory no longer exists: %s. Delete the worktree instead.", w.Path)
		}
		w.ArchivedAt = nil
		restored = *w
		return nil
	})
	recordsMu.Unlock()
	if err != nil {
		return projects.Worktree{}, err
	}
	lcEmit(rt, "worktree:unarchived", projects.WorktreeUnarchivedEvent{Worktree: restored})
	return restored, nil
}

// arListArchivedWorktrees returns the archived worktrees of all projects.
func arListArchivedWorktrees(rt *core.Runtime) ([]projects.Worktree, error) {
	data, err := projects.LoadProjectsData(rt)
	if err != nil {
		return nil, err
	}
	out := []projects.Worktree{}
	for _, w := range data.Worktrees {
		if w.ArchivedAt != nil {
			out = append(out, w)
		}
	}
	return out, nil
}
