package mcpserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/coollabsio/jean/internal/chat/store"
	"github.com/coollabsio/jean/internal/projects"
)

// Tools that only the chats of an orchestrator can use.

func init() {
	registerTools(map[string]toolFunc{"set_work_items": setWorkItemsTool})
}

// orchestratorOfChat is the orchestrator whose own chat makes the call. A
// session that an orchestrator started is refused, like every other caller.
func orchestratorOfChat(c *call) (*projects.Project, error) {
	refused := invalidParams("Only the chat of an orchestrator can use this tool, not a session that it started.")
	if !isSessionID(c.source) {
		return nil, refused
	}
	m, err := store.LoadMetadata(c.rt, c.source)
	if err != nil || m == nil {
		return nil, refused
	}
	data, err := loadProjects(c.rt)
	if err != nil {
		return nil, err
	}
	project := data.ProjectForWorktree(m.WorktreeID)
	if project == nil || !project.Orchestrator || store.OrchestratorOfChild(c.rt, data, m) != nil {
		return nil, refused
	}
	return project, nil
}

func setWorkItemsTool(c *call) (any, error) {
	orchestrator, err := orchestratorOfChat(c)
	if err != nil {
		return nil, err
	}
	if _, ok := c.args["items"].([]any); !ok {
		return nil, invalidParams("'items' must be an array")
	}
	raw, err := json.Marshal(c.args["items"])
	if err != nil {
		return nil, err
	}
	var items []projects.OrchestratorWorkItem
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&items); err != nil {
		return nil, invalidParams("Invalid items: %s", err.Error())
	}
	err = projects.SetOrchestratorWork(c.rt, orchestrator.ID, items, func(saved []projects.OrchestratorWorkItem, item *projects.OrchestratorWorkItem) error {
		return checkWorkItemIDs(c, saved, item)
	})
	if err != nil {
		return nil, invalidParams("%s", err.Error())
	}
	c.rt.EmitCacheInvalidation("orchestrator-work")
	return map[string]any{"saved": len(items)}, nil
}

// checkWorkItemIDs checks that the worktree and the session of an item exist
// and belong together, and fills in the worktree of a session. Ids in the saved
// list stay valid: a finished worktree can be deleted while its item stays.
func checkWorkItemIDs(c *call, saved []projects.OrchestratorWorkItem, item *projects.OrchestratorWorkItem) error {
	if item.WorktreeID != "" {
		if _, err := resolveWorktree(c.rt, item.WorktreeID); err != nil && !savedWorkItem(saved, func(s projects.OrchestratorWorkItem) bool {
			return s.WorktreeID == item.WorktreeID
		}) {
			return fmt.Errorf("%w. A new worktree can still be in creation: retry, or send the item without worktreeId", err)
		}
	}
	if item.SessionID == "" {
		return nil
	}
	m, err := store.LoadMCPSessionMetadata(c.rt, item.SessionID)
	if err != nil {
		return err
	}
	if m != nil && m.ArchivedAt == nil {
		if _, err := resolveWorktree(c.rt, m.WorktreeID); err == nil {
			if item.WorktreeID == "" {
				item.WorktreeID = m.WorktreeID
			}
			if item.WorktreeID != m.WorktreeID {
				return fmt.Errorf("session %s is in worktree %s, not in %s", item.SessionID, m.WorktreeID, item.WorktreeID)
			}
			return nil
		}
	}
	// The session is gone: only the pair that was saved stays valid.
	if savedWorkItem(saved, func(s projects.OrchestratorWorkItem) bool {
		if s.SessionID != item.SessionID || (item.WorktreeID != "" && s.WorktreeID != item.WorktreeID) {
			return false
		}
		item.WorktreeID = s.WorktreeID
		return true
	}) {
		return nil
	}
	return errors.New("Unknown sessionId: " + item.SessionID)
}

func savedWorkItem(saved []projects.OrchestratorWorkItem, match func(projects.OrchestratorWorkItem) bool) bool {
	for _, s := range saved {
		if match(s) {
			return true
		}
	}
	return false
}
