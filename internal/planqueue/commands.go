package planqueue

import (
	"context"
	"fmt"

	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/projects"
)

// Queue commands. Each resolves the worktree path from its id through
// Jean's project data, never from the client. Mutations hold queueMu while
// they touch files and emit the plan-queue cache key after a success.

func init() {
	core.CommandRequired("get_plan_queue", []string{"worktree_id"}, getPlanQueue)
	core.CommandRequired("get_plan_queue_summaries", []string{"project_id"}, getPlanQueueSummaries)
	core.CommandRequired("plan_queue_add", []string{"worktree_id", "name", "content"}, planQueueAdd)
	core.CommandRequired("plan_queue_reorder", []string{"worktree_id", "names"}, planQueueReorder)
	core.CommandRequired("plan_queue_action", []string{"worktree_id", "action"}, planQueueAction)
	core.OnStart(start)
	core.OnStop(stop)
}

// cacheKey is the cache:invalidate key of every queue change.
const cacheKey = "plan-queue"

func resolveWorktree(rt *core.Runtime, worktreeID string) (string, error) {
	data, err := projects.LoadProjectsData(rt)
	if err != nil {
		return "", err
	}
	w := data.FindWorktree(worktreeID)
	if w == nil {
		return "", fmt.Errorf("Worktree not found: %s", worktreeID)
	}
	return w.Path, nil
}

// mutate runs fn on the resolved worktree under queueMu and emits the cache
// key after a success.
func mutate(rt *core.Runtime, worktreeID string, fn func(worktree string) error) error {
	worktree, err := resolveWorktree(rt, worktreeID)
	if err != nil {
		return err
	}
	queueMu.Lock()
	err = fn(worktree)
	queueMu.Unlock()
	if err != nil {
		return err
	}
	rt.EmitCacheInvalidation(cacheKey)
	return nil
}

type worktreeArgs struct {
	WorktreeID string `json:"worktreeId"`
}

func getPlanQueue(_ context.Context, rt *core.Runtime, a worktreeArgs) (planQueue, error) {
	worktree, err := resolveWorktree(rt, a.WorktreeID)
	if err != nil {
		return planQueue{}, err
	}
	return readQueue(worktree, ownedRunningPlans(), waitReason(a.WorktreeID)), nil
}

type summariesArgs struct {
	ProjectID string `json:"projectId"`
}

func getPlanQueueSummaries(_ context.Context, rt *core.Runtime, a summariesArgs) ([]planQueueSummary, error) {
	data, err := projects.LoadProjectsData(rt)
	if err != nil {
		return nil, err
	}
	if data.FindProject(a.ProjectID) == nil {
		return nil, fmt.Errorf("Project not found: %s", a.ProjectID)
	}
	owned := ownedRunningPlans()
	out := []planQueueSummary{}
	for _, w := range data.WorktreesForProject(a.ProjectID) {
		if w.ArchivedAt != nil {
			continue
		}
		if s, ok := summarize(w.ID, w.Path, owned, waitReason(w.ID)); ok {
			out = append(out, s)
		}
	}
	return out, nil
}

type addArgs struct {
	WorktreeID string `json:"worktreeId"`
	Name       string `json:"name"`
	Content    string `json:"content"`
}

func planQueueAdd(_ context.Context, rt *core.Runtime, a addArgs) (string, error) {
	var fileName string
	err := mutate(rt, a.WorktreeID, func(worktree string) error {
		var err error
		fileName, err = addPlan(worktree, a.Name, a.Content)
		return err
	})
	return fileName, err
}

type reorderArgs struct {
	WorktreeID string   `json:"worktreeId"`
	Names      []string `json:"names"`
}

func planQueueReorder(_ context.Context, rt *core.Runtime, a reorderArgs) (any, error) {
	return nil, mutate(rt, a.WorktreeID, func(worktree string) error {
		return reorderPlans(worktree, a.Names)
	})
}

type actionArgs struct {
	WorktreeID string  `json:"worktreeId"`
	Action     string  `json:"action"`
	Name       *string `json:"name"`
}

func planQueueAction(_ context.Context, rt *core.Runtime, a actionArgs) (any, error) {
	return nil, mutate(rt, a.WorktreeID, func(worktree string) error {
		return applyAction(worktree, a.Action, a.Name)
	})
}
