package chatops

import (
	"context"
	"log"

	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/chat/sessions"
	"github.com/coollabsio/jean/internal/chat/store"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/projects"
)

func init() {
	core.CommandRequired("get_orchestrator_work", []string{"project_id"}, orcGetWorkCmd)
}

// OrchestratorWork is the result of get_orchestrator_work.
type OrchestratorWork struct {
	Items     []projects.OrchestratorWorkItem `json:"items"`
	Worktrees []OrchestratorWorktree          `json:"worktrees"`
}

// OrchestratorWorktree is a worktree that an orchestrator works with.
type OrchestratorWorktree struct {
	Worktree    projects.Worktree `json:"worktree"`
	ProjectName string            `json:"projectName"`
	Sessions    []model.Session   `json:"sessions"`
}

type orcWorkArgs struct {
	ProjectID string `json:"projectId"`
}

// orcGetWorkCmd returns the work items of an orchestrator with its worktrees:
// its own one with only the child sessions, the linked ones, and those that an
// item names. An archived worktree comes only for an item, without sessions.
func orcGetWorkCmd(_ context.Context, rt *core.Runtime, a orcWorkArgs) (*OrchestratorWork, error) {
	items, err := projects.OrchestratorWork(rt, a.ProjectID)
	if err != nil {
		return nil, err
	}
	data, err := projects.LoadProjectsData(rt)
	if err != nil {
		return nil, err
	}
	named := map[string]bool{}
	for _, item := range items {
		named[item.WorktreeID] = true
	}
	result := &OrchestratorWork{Items: items, Worktrees: []OrchestratorWorktree{}}
	for i := range data.Worktrees {
		w := &data.Worktrees[i]
		project := data.FindProject(w.ProjectID)
		own := w.ProjectID == a.ProjectID
		orchestrator := data.OrchestratorFor(w)
		linked := orchestrator != nil && orchestrator.ID == a.ProjectID
		archived := w.ArchivedAt != nil
		if project == nil || !(named[w.ID] || (!archived && (own || linked))) {
			continue
		}
		entry := OrchestratorWorktree{Worktree: *w, ProjectName: project.Name, Sessions: []model.Session{}}
		if !archived {
			ws, err := sessions.GetSessions(rt, w.ID, false)
			if err != nil {
				log.Printf("get_orchestrator_work: sessions failed for %s: %v", w.ID, err)
			}
			for _, s := range ws.Sessions {
				if own && !orcIsChild(rt, data, s.ID) {
					continue
				}
				entry.Sessions = append(entry.Sessions, s)
			}
		}
		result.Worktrees = append(result.Worktrees, entry)
	}
	return result, nil
}

func orcIsChild(rt *core.Runtime, data *projects.ProjectsData, sessionID string) bool {
	m, err := store.LoadMetadata(rt, sessionID)
	return err == nil && m != nil && store.OrchestratorOfChild(rt, data, m) != nil
}
