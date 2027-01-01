package background

import (
	"context"
	"testing"

	"github.com/coollabsio/jean/internal/projects"
)

func TestPollingSkipsOrchestrators(t *testing.T) {
	rt, m := withManager(t)
	repo, scratch := t.TempDir(), t.TempDir()
	if err := projects.SaveProjectsData(rt, &projects.ProjectsData{
		Projects: []projects.Project{{ID: "p", Name: "app", Path: repo}, {ID: "o", Name: "lead", Path: scratch, Orchestrator: true}},
		Worktrees: []projects.Worktree{
			{ID: "w1", ProjectID: "p", Name: "w1", Path: repo, SessionType: projects.SessionBase},
			{ID: "w2", ProjectID: "o", Name: "w2", Path: scratch, SessionType: projects.SessionBase},
		},
	}); err != nil {
		t.Fatal(err)
	}
	entry := func(id, path string) map[string]any {
		return map[string]any{"worktreeId": id, "worktreePath": path, "baseBranch": "main", "prNumber": 1, "prUrl": "u"}
	}
	both := map[string]any{"worktrees": []any{entry("w1", repo), entry("w2", scratch)}}
	for command, args := range map[string]map[string]any{
		"set_all_worktrees_for_polling":   both,
		"set_pr_worktrees_for_polling":    both,
		"set_active_worktree_for_polling": entry("w2", scratch),
	} {
		if err := dispatch(context.Background(), rt, command, args); err != nil {
			t.Fatalf("%s: %v", command, err)
		}
	}
	m.mu.Lock()
	all, prs := m.allWorktrees, m.prWorktrees
	m.mu.Unlock()
	if len(all) != 1 || all[0].WorktreeID != "w1" || len(prs) != 1 || prs[0].WorktreeID != "w1" {
		t.Fatalf("all %+v prs %+v", all, prs)
	}
	if got := targetIDs(m); got != nil {
		t.Fatalf("orchestrator fast-polled: %v", got)
	}
}
