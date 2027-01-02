package mcpserver

import (
	"log"

	"github.com/coollabsio/jean/internal/chat/store"
	"github.com/coollabsio/jean/internal/projects"
)

// orchestratorForCaller is the id of the orchestrator that the calling session
// works for: its own project, or the one its worktree is linked to. "" for any
// other caller. It uses only the verified caller, never a tool argument.
func orchestratorForCaller(c *call) string {
	if !isSessionID(c.source) {
		return ""
	}
	m, err := store.LoadMetadata(c.rt, c.source)
	if err != nil {
		log.Printf("[MCP] orchestrator of caller %s: %v", c.source, err)
	}
	if err != nil || m == nil {
		return ""
	}
	data, err := projects.LoadProjectsData(c.rt)
	if err != nil {
		log.Printf("[MCP] orchestrator of caller %s: %v", c.source, err)
		return ""
	}
	w := data.FindWorktree(m.WorktreeID)
	if w == nil {
		return ""
	}
	if p := data.FindProject(w.ProjectID); p != nil && p.Orchestrator {
		return p.ID
	}
	if p := data.OrchestratorFor(w); p != nil {
		return p.ID
	}
	return ""
}

// withOrchestrator adds the caller's orchestrator to the arguments of a
// command that makes a worktree, so the new worktree is linked to it.
func withOrchestrator(c *call, payload map[string]any) map[string]any {
	if id := orchestratorForCaller(c); id != "" {
		payload["orchestratorId"] = id
	}
	return payload
}
