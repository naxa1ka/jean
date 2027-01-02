package store

import (
	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/projects"
)

// OrchestratorOfChild is the orchestrator that a session is a child of; nil
// when it is no child. A child is a session in a worktree linked to the
// orchestrator, or a session in the orchestrator's own worktree that an older
// session of that worktree started.
//
// DelegatedBy alone does not make a child: each message from another session
// sets it, also a message from a child to the orchestrator's chat, and it
// stays. The session that started a child is always older than the child.
func OrchestratorOfChild(rt *core.Runtime, data *projects.ProjectsData, m *model.SessionMetadata) *projects.Project {
	worktree := data.FindWorktree(m.WorktreeID)
	if worktree == nil {
		return nil
	}
	project := data.FindProject(worktree.ProjectID)
	if project == nil || !project.Orchestrator {
		return data.OrchestratorFor(worktree)
	}
	link := m.DelegatedBy
	if link == nil || link.OriginWorktreeID != m.WorktreeID {
		return nil
	}
	if origin, err := LoadMetadata(rt, link.OriginSessionID); err == nil && origin != nil && origin.CreatedAt >= m.CreatedAt {
		return nil
	}
	return project
}
