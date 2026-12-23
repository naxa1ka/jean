package projects

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/coollabsio/jean/internal/core"
)

// Worktree groups: named, user-made groups of worktrees inside one project.
// Group ids are raw UUIDs; they are never server-scoped.

func init() {
	core.CommandRequired("create_worktree_group", []string{"project_id", "name"}, createWorktreeGroup)
	core.CommandRequired("rename_worktree_group", []string{"project_id", "group_id", "name"}, renameWorktreeGroup)
	core.CommandRequired("delete_worktree_group", []string{"project_id", "group_id"}, deleteWorktreeGroup)
	core.CommandRequired("reorder_worktree_groups", []string{"project_id", "group_ids"}, reorderWorktreeGroups)
	core.CommandRequired("move_worktree_to_group", []string{"project_id", "worktree_id"}, moveWorktreeToGroup)
}

const worktreeGroupNameMaxChars = 60

func errWorktreeGroupNotFound(id string) error { return fmt.Errorf("Worktree group not found: %s", id) }

func normalizeWorktreeGroupName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", errors.New("Group name cannot be empty")
	}
	if utf8.RuneCountInString(trimmed) > worktreeGroupNameMaxChars {
		return "", fmt.Errorf("Group name cannot be longer than %d characters", worktreeGroupNameMaxChars)
	}
	return trimmed, nil
}

// uniqueWorktreeGroupName dedupes case-insensitively to "Name (2)", "Name (3)", ...
// The group with ignoreID does not count.
func uniqueWorktreeGroupName(groups []WorktreeGroup, name, ignoreID string) string {
	taken := func(candidate string) bool {
		for _, g := range groups {
			if g.ID != ignoreID && strings.EqualFold(g.Name, candidate) {
				return true
			}
		}
		return false
	}
	if !taken(name) {
		return name
	}
	for counter := 2; ; counter++ {
		candidate := fmt.Sprintf("%s (%d)", name, counter)
		if !taken(candidate) {
			return candidate
		}
	}
}

func worktreeGroupProject(data *ProjectsData, projectID string) (*Project, error) {
	project := data.FindProject(projectID)
	if project == nil {
		return nil, errProjectNotFound(projectID)
	}
	if project.IsFolder {
		return nil, errors.New("Folders cannot have worktree groups")
	}
	return project, nil
}

// applyProjectWorktreeOrder sets order 1..n on this project's non-base
// worktrees, in the order of ids. Other ids are skipped.
func applyProjectWorktreeOrder(data *ProjectsData, projectID string, ids []string) {
	next := uint32(1)
	for _, id := range ids {
		if w := data.FindWorktree(id); w != nil && w.ProjectID == projectID && w.SessionType != SessionBase {
			w.Order = next
			next++
		}
	}
}

type createWorktreeGroupArgs struct {
	ProjectID string `json:"projectId"`
	Name      string `json:"name"`
}

func createWorktreeGroup(_ context.Context, rt *core.Runtime, a createWorktreeGroupArgs) (*WorktreeGroup, error) {
	name, err := normalizeWorktreeGroupName(a.Name)
	if err != nil {
		return nil, err
	}
	var group WorktreeGroup
	err = UpdateProjectsData(rt, func(data *ProjectsData) error {
		project, err := worktreeGroupProject(data, a.ProjectID)
		if err != nil {
			return err
		}
		order := uint32(0)
		for _, g := range project.WorktreeGroups {
			order = max(order, g.Order+1)
		}
		group = WorktreeGroup{
			ID:    core.NewUUID(),
			Name:  uniqueWorktreeGroupName(project.WorktreeGroups, name, ""),
			Order: order,
		}
		project.WorktreeGroups = append(project.WorktreeGroups, group)
		return nil
	})
	if err != nil {
		return nil, err
	}
	rt.EmitCacheInvalidation("projects")
	return &group, nil
}

type renameWorktreeGroupArgs struct {
	ProjectID string `json:"projectId"`
	GroupID   string `json:"groupId"`
	Name      string `json:"name"`
}

func renameWorktreeGroup(_ context.Context, rt *core.Runtime, a renameWorktreeGroupArgs) (*WorktreeGroup, error) {
	name, err := normalizeWorktreeGroupName(a.Name)
	if err != nil {
		return nil, err
	}
	var group WorktreeGroup
	err = UpdateProjectsData(rt, func(data *ProjectsData) error {
		project, err := worktreeGroupProject(data, a.ProjectID)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(project.WorktreeGroups, func(g WorktreeGroup) bool { return g.ID == a.GroupID })
		if i < 0 {
			return errWorktreeGroupNotFound(a.GroupID)
		}
		project.WorktreeGroups[i].Name = uniqueWorktreeGroupName(project.WorktreeGroups, name, a.GroupID)
		group = project.WorktreeGroups[i]
		return nil
	})
	if err != nil {
		return nil, err
	}
	rt.EmitCacheInvalidation("projects")
	return &group, nil
}

type deleteWorktreeGroupArgs struct {
	ProjectID string `json:"projectId"`
	GroupID   string `json:"groupId"`
}

// deleteWorktreeGroup removes the group; its worktrees become ungrouped.
// A missing group is not an error.
func deleteWorktreeGroup(_ context.Context, rt *core.Runtime, a deleteWorktreeGroupArgs) (any, error) {
	err := UpdateProjectsData(rt, func(data *ProjectsData) error {
		project, err := worktreeGroupProject(data, a.ProjectID)
		if err != nil {
			return err
		}
		project.WorktreeGroups = slices.DeleteFunc(project.WorktreeGroups, func(g WorktreeGroup) bool { return g.ID == a.GroupID })
		for i := range data.Worktrees {
			w := &data.Worktrees[i]
			if w.ProjectID == a.ProjectID && w.GroupID != nil && *w.GroupID == a.GroupID {
				w.GroupID = nil
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	rt.EmitCacheInvalidation("projects")
	return nil, nil
}

type reorderWorktreeGroupsArgs struct {
	ProjectID string   `json:"projectId"`
	GroupIDs  []string `json:"groupIds"`
}

// reorderWorktreeGroups sets order = index in the de-duplicated list; unlisted
// groups follow in their old order.
func reorderWorktreeGroups(_ context.Context, rt *core.Runtime, a reorderWorktreeGroupsArgs) (any, error) {
	err := UpdateProjectsData(rt, func(data *ProjectsData) error {
		project, err := worktreeGroupProject(data, a.ProjectID)
		if err != nil {
			return err
		}
		var listed []string
		for _, id := range a.GroupIDs {
			if !slices.ContainsFunc(project.WorktreeGroups, func(g WorktreeGroup) bool { return g.ID == id }) {
				return errWorktreeGroupNotFound(id)
			}
			if !slices.Contains(listed, id) {
				listed = append(listed, id)
			}
		}
		position := func(g WorktreeGroup) int {
			if i := slices.Index(listed, g.ID); i >= 0 {
				return i
			}
			return len(listed)
		}
		slices.SortStableFunc(project.WorktreeGroups, func(x, y WorktreeGroup) int {
			if c := position(x) - position(y); c != 0 {
				return c
			}
			return int(x.Order) - int(y.Order)
		})
		for i := range project.WorktreeGroups {
			project.WorktreeGroups[i].Order = uint32(i)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	rt.EmitCacheInvalidation("projects")
	return nil, nil
}

type moveWorktreeToGroupArgs struct {
	ProjectID   string   `json:"projectId"`
	WorktreeID  string   `json:"worktreeId"`
	GroupID     *string  `json:"groupId"`
	WorktreeIDs []string `json:"worktreeIds"`
}

// moveWorktreeToGroup sets the group of a worktree (nil = ungrouped). With
// worktreeIds it also writes the worktree order, in the same save.
func moveWorktreeToGroup(_ context.Context, rt *core.Runtime, a moveWorktreeToGroupArgs) (any, error) {
	err := UpdateProjectsData(rt, func(data *ProjectsData) error {
		project, err := worktreeGroupProject(data, a.ProjectID)
		if err != nil {
			return err
		}
		if a.GroupID != nil && !slices.ContainsFunc(project.WorktreeGroups, func(g WorktreeGroup) bool { return g.ID == *a.GroupID }) {
			return errWorktreeGroupNotFound(*a.GroupID)
		}
		worktree := data.FindWorktree(a.WorktreeID)
		if worktree == nil || worktree.ProjectID != a.ProjectID {
			return fmt.Errorf("Worktree not found in project: %s", a.WorktreeID)
		}
		if worktree.SessionType == SessionBase {
			return errors.New("The base session cannot be put in a group")
		}
		if worktree.Origin != nil && *worktree.Origin == OriginAutoFix {
			return errors.New("Auto-fix worktrees cannot be put in a group")
		}
		worktree.GroupID = a.GroupID
		if a.WorktreeIDs != nil {
			applyProjectWorktreeOrder(data, a.ProjectID, a.WorktreeIDs)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	rt.EmitCacheInvalidation("projects")
	return nil, nil
}
