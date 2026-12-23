package marks

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/chat/store"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/preferences"
	"github.com/coollabsio/jean/internal/projects"
)

// Rename and remove a mark on every worktree and session of this server.
// The project pins (ui-state.json pinned_labels) belong to each client, so
// these commands never write them: the client renames its own pins.

// MarkUsage is how many items use a mark (count) or were changed (rename/remove).
type MarkUsage struct {
	Worktrees int `json:"worktrees"`
	Sessions  int `json:"sessions"`
}

type labelsFunc func([]model.LabelData) ([]model.LabelData, bool)

// renameInLabels renames oldName to newName (case-insensitive match). The mark keeps
// its color, pin and added_at. When the item already has newName, the two marks
// become one: the first one stays, pinned when either was pinned.
func renameInLabels(labels []model.LabelData, oldName, newName string) ([]model.LabelData, bool) {
	renamed := make([]model.LabelData, len(labels))
	changed := false
	for i, l := range labels {
		if strings.EqualFold(l.Name, oldName) && l.Name != newName {
			l.Name = newName
			changed = true
		}
		renamed[i] = l
	}
	if !changed {
		return labels, false
	}
	merged := make([]model.LabelData, 0, len(renamed))
outer:
	for _, l := range renamed {
		for i := range merged {
			if strings.EqualFold(merged[i].Name, l.Name) {
				merged[i].Pinned = merged[i].Pinned || l.Pinned
				continue outer
			}
		}
		merged = append(merged, l)
	}
	return merged, true
}

// removeFromLabels drops every mark named name (case-insensitive).
func removeFromLabels(labels []model.LabelData, name string) ([]model.LabelData, bool) {
	kept := make([]model.LabelData, 0, len(labels))
	for _, l := range labels {
		if !strings.EqualFold(l.Name, name) {
			kept = append(kept, l)
		}
	}
	return kept, len(kept) != len(labels)
}

func hasMark(labels []model.LabelData, name string) bool {
	for _, l := range labels {
		if strings.EqualFold(l.Name, name) {
			return true
		}
	}
	return false
}

func toModelLabels(labels []projects.LabelData) []model.LabelData {
	out := make([]model.LabelData, len(labels))
	for i, l := range labels {
		out[i] = model.LabelData(l)
	}
	return out
}

func toProjectLabels(labels []model.LabelData) []projects.LabelData {
	out := make([]projects.LabelData, len(labels))
	for i, l := range labels {
		out[i] = projects.LabelData(l)
	}
	return out
}

// applyToAllMarks runs apply on the marks of every worktree (one locked
// projects.json write) and every session (only changed sessions are
// written). The result counts the changed items.
func applyToAllMarks(rt *core.Runtime, apply labelsFunc) (MarkUsage, error) {
	var usage MarkUsage
	err := projects.UpdateProjectsData(rt, func(data *projects.ProjectsData) error {
		for i := range data.Worktrees {
			w := &data.Worktrees[i]
			next, changed := apply(toModelLabels(w.Labels))
			if !changed {
				continue
			}
			w.Labels = toProjectLabels(next)
			w.Label = nil
			usage.Worktrees++
		}
		if usage.Worktrees == 0 {
			return projects.ErrNoChanges
		}
		return nil
	})
	if err != nil {
		return MarkUsage{}, err
	}

	ids, err := store.ListAllSessionIDs(rt)
	if err != nil {
		return usage, err
	}
	for _, id := range ids {
		// Check a copy first, so sessions without the mark are not written.
		metadata, err := store.LoadMetadata(rt, id)
		if err != nil {
			log.Printf("Mark update skips session %s: %v", id, err)
			continue
		}
		if metadata == nil {
			continue
		}
		if _, changed := apply(metadata.Labels); !changed {
			continue
		}
		changed := false
		err = store.WithExistingMetadataMutIndexed(rt, id, func(m *model.SessionMetadata) {
			next, ok := apply(m.Labels)
			if !ok {
				return
			}
			changed = true
			m.Labels = next
			// Keep the legacy single label in step for old clients.
			m.Label = nil
			if len(next) > 0 {
				first := next[0]
				m.Label = &first
			}
		})
		if err != nil {
			log.Printf("Mark update skips session %s: %v", id, err)
			continue
		}
		if changed {
			usage.Sessions++
		}
	}
	return usage, nil
}

type markNameArgs struct {
	Name string `json:"name"`
}

type renameMarkArgs struct {
	OldName string `json:"oldName"`
	NewName string `json:"newName"`
}

// countMarkUsage counts the live worktrees and sessions that have the mark.
// Archived worktrees and archived sessions are not counted.
func countMarkUsage(_ context.Context, rt *core.Runtime, a markNameArgs) (MarkUsage, error) {
	data, err := projects.LoadProjectsData(rt)
	if err != nil {
		return MarkUsage{}, err
	}
	var usage MarkUsage
	for _, w := range data.Worktrees {
		if w.ArchivedAt != nil {
			continue
		}
		if hasMark(toModelLabels(w.Labels), a.Name) {
			usage.Worktrees++
		}
		index, err := store.LoadIndex(rt, w.ID)
		if err != nil {
			log.Printf("Mark count skips worktree %s: %v", w.ID, err)
			continue
		}
		for _, entry := range index.Sessions {
			if entry.ArchivedAt != nil {
				continue
			}
			metadata, err := store.LoadMetadata(rt, entry.ID)
			if err != nil || metadata == nil {
				continue
			}
			if metadata.ArchivedAt == nil && hasMark(metadata.Labels, a.Name) {
				usage.Sessions++
			}
		}
	}
	return usage, nil
}

// definitionIndex is the index of the mark called name (any case), or -1.
func definitionIndex(list []preferences.MarkDefinition, name string) int {
	for i, d := range list {
		if strings.EqualFold(d.Name, name) {
			return i
		}
	}
	return -1
}

// errListRenamed: the list already has the new name and not the old one.
var errListRenamed = errors.New("mark list already renamed")

// renameMark renames a mark in the list, then on every worktree and session.
// When an earlier rename stopped after the list (crash), a retry finishes
// the items instead of failing.
func renameMark(ctx context.Context, rt *core.Runtime, a renameMarkArgs) (MarkUsage, error) {
	newName := strings.TrimSpace(a.NewName)
	_, err := preferences.Mutate(ctx, rt, func(p *preferences.AppPreferences) error {
		index := definitionIndex(p.MarkDefinitions, a.OldName)
		if index < 0 && newName != "" && definitionIndex(p.MarkDefinitions, newName) >= 0 {
			return errListRenamed
		}
		if index < 0 {
			return fmt.Errorf("Mark '%s' is not in the list", a.OldName)
		}
		for i, d := range p.MarkDefinitions {
			if i != index && strings.EqualFold(d.Name, newName) {
				return fmt.Errorf("A mark named '%s' already exists", newName)
			}
		}
		next := append([]preferences.MarkDefinition{}, p.MarkDefinitions...)
		next[index].Name = newName
		list, err := ValidateMarkDefinitions(next)
		if err != nil {
			return err
		}
		p.MarkDefinitions = list
		return nil
	})
	if err != nil && !errors.Is(err, errListRenamed) {
		return MarkUsage{}, err
	}
	usage, err := applyToAllMarks(rt, func(labels []model.LabelData) ([]model.LabelData, bool) {
		return renameInLabels(labels, a.OldName, newName)
	})
	rt.EmitCacheInvalidation("preferences", "sessions", "projects")
	return usage, err
}

// removeMarkEverywhere removes a mark from the list, then from every
// worktree and session.
func removeMarkEverywhere(ctx context.Context, rt *core.Runtime, a markNameArgs) (MarkUsage, error) {
	_, err := preferences.Mutate(ctx, rt, func(p *preferences.AppPreferences) error {
		kept := make([]preferences.MarkDefinition, 0, len(p.MarkDefinitions))
		for _, d := range p.MarkDefinitions {
			if !strings.EqualFold(d.Name, a.Name) {
				kept = append(kept, d)
			}
		}
		p.MarkDefinitions = kept
		return nil
	})
	if err != nil {
		return MarkUsage{}, err
	}
	usage, err := applyToAllMarks(rt, func(labels []model.LabelData) ([]model.LabelData, bool) {
		return removeFromLabels(labels, a.Name)
	})
	rt.EmitCacheInvalidation("preferences", "sessions", "projects")
	return usage, err
}
