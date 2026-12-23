package marks

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"

	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/chat/store"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/preferences"
	"github.com/coollabsio/jean/internal/projects"
)

// Tracked marks: the bell "Tracked" tab lists every live worktree and
// session that has a mark whose definition is tracked.

// TrackedItemEntry is one worktree (kind "worktree") or session (kind
// "session") with its tracked marks.
type TrackedItemEntry struct {
	Kind         string            `json:"kind"`
	ProjectID    string            `json:"project_id"`
	ProjectName  string            `json:"project_name"`
	WorktreeID   string            `json:"worktree_id"`
	WorktreeName string            `json:"worktree_name"`
	WorktreePath string            `json:"worktree_path"`
	Session      *model.Session    `json:"session,omitempty"`
	Marks        []model.LabelData `json:"marks"`
	AddedAt      *uint64           `json:"added_at,omitempty"`
}

// TrackedItemsResponse is the list_tracked_items result.
type TrackedItemsResponse struct {
	Entries []TrackedItemEntry `json:"entries"`
}

type clearTrackedArgs struct {
	WorktreeID   string  `json:"worktreeId"`
	WorktreePath string  `json:"worktreePath"`
	SessionID    *string `json:"sessionId"`
}

// trackedMarkNames is the lower-case names of the tracked definitions.
func trackedMarkNames(rt *core.Runtime) (map[string]bool, error) {
	prefs, err := preferences.Read(rt)
	if err != nil {
		return nil, err
	}
	tracked := map[string]bool{}
	for _, d := range prefs.MarkDefinitions {
		if d.Tracked {
			tracked[strings.ToLower(d.Name)] = true
		}
	}
	return tracked, nil
}

// trackedMarks is the marks of labels whose definition is tracked.
func trackedMarks(labels []model.LabelData, tracked map[string]bool) []model.LabelData {
	var out []model.LabelData
	for _, l := range labels {
		if tracked[strings.ToLower(l.Name)] {
			out = append(out, l)
		}
	}
	return out
}

func untrackedMarks(labels []model.LabelData, tracked map[string]bool) []model.LabelData {
	out := []model.LabelData{}
	for _, l := range labels {
		if !tracked[strings.ToLower(l.Name)] {
			out = append(out, l)
		}
	}
	return out
}

func newestAddedAt(marks []model.LabelData) *uint64 {
	var newest *uint64
	for _, m := range marks {
		if m.AddedAt != nil && (newest == nil || *m.AddedAt > *newest) {
			v := *m.AddedAt
			newest = &v
		}
	}
	return newest
}

// trackedSessionIDs returns the live sessions of a worktree that have a
// tracked mark, from the index label_names. An entry of an older index
// without names is read from its metadata once, and the names are saved
// back so later lists stay index-only.
func trackedSessionIDs(rt *core.Runtime, worktreeID string, tracked map[string]bool) ([]string, error) {
	index, err := store.LoadIndex(rt, worktreeID)
	if err != nil {
		return nil, err
	}
	backfill := map[string][]string{}
	var hits []string
	for _, entry := range index.Sessions {
		if entry.ArchivedAt != nil {
			continue
		}
		var names []string
		if entry.LabelNames != nil {
			names = *entry.LabelNames
		} else {
			metadata, err := store.LoadMetadata(rt, entry.ID)
			if err != nil {
				log.Printf("Tracked list skips session %s: %v", entry.ID, err)
				continue
			}
			names = []string{}
			if metadata != nil {
				names = *model.IndexLabelNames(metadata.Labels)
			}
			backfill[entry.ID] = names
		}
		for _, name := range names {
			if tracked[name] {
				hits = append(hits, entry.ID)
				break
			}
		}
	}
	if len(backfill) > 0 {
		err := store.WithIndexMut(rt, worktreeID, func(index *model.WorktreeIndex) error {
			for id, names := range backfill {
				if entry := index.FindSession(id); entry != nil && entry.LabelNames == nil {
					entry.LabelNames = &names
				}
			}
			return nil
		})
		if err != nil {
			log.Printf("Failed to save mark names to the index of %s: %v", worktreeID, err)
		}
	}
	return hits, nil
}

// listTrackedItems lists every live worktree and session with a tracked
// mark, newest mark first. Archived worktrees and sessions are left out.
func listTrackedItems(rt *core.Runtime) (TrackedItemsResponse, error) {
	entries := []TrackedItemEntry{}
	tracked, err := trackedMarkNames(rt)
	if err != nil {
		return TrackedItemsResponse{}, err
	}
	if len(tracked) == 0 {
		return TrackedItemsResponse{Entries: entries}, nil
	}
	data, err := projects.LoadProjectsData(rt)
	if err != nil {
		return TrackedItemsResponse{}, err
	}
	for _, project := range data.Projects {
		for _, worktree := range data.WorktreesForProject(project.ID) {
			if worktree.ArchivedAt != nil {
				continue
			}
			entry := func(kind string, session *model.Session, marks []model.LabelData) TrackedItemEntry {
				return TrackedItemEntry{
					Kind:         kind,
					ProjectID:    project.ID,
					ProjectName:  project.Name,
					WorktreeID:   worktree.ID,
					WorktreeName: worktree.Name,
					WorktreePath: worktree.Path,
					Session:      session,
					Marks:        marks,
					AddedAt:      newestAddedAt(marks),
				}
			}
			if marks := trackedMarks(toModelLabels(worktree.Labels), tracked); len(marks) > 0 {
				entries = append(entries, entry("worktree", nil, marks))
			}
			ids, err := trackedSessionIDs(rt, worktree.ID, tracked)
			if err != nil {
				log.Printf("Tracked list skips worktree %s: %v", worktree.ID, err)
				continue
			}
			for _, id := range ids {
				metadata, err := store.LoadMetadata(rt, id)
				if err != nil {
					log.Printf("Tracked list skips session %s: %v", id, err)
					continue
				}
				if metadata == nil || metadata.ArchivedAt != nil {
					continue
				}
				marks := trackedMarks(metadata.Labels, tracked)
				if len(marks) == 0 {
					continue
				}
				session := store.ClientSession(rt, metadata)
				entries = append(entries, entry("session", &session, marks))
			}
		}
	}
	// Newest first; items whose marks have no added_at go last.
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i].AddedAt, entries[j].AddedAt
		return a != nil && (b == nil || *a > *b)
	})
	return TrackedItemsResponse{Entries: entries}, nil
}

// clearTrackedMarks removes the tracked marks of one session (sessionID) or
// of the worktree (no session). Untracked marks stay; the result is the
// marks the item keeps.
func clearTrackedMarks(rt *core.Runtime, worktreeID string, sessionID *string) ([]model.LabelData, error) {
	tracked, err := trackedMarkNames(rt)
	if err != nil {
		return nil, err
	}
	if sessionID != nil {
		metadata, err := store.LoadMetadata(rt, *sessionID)
		if err != nil {
			return nil, err
		}
		if metadata == nil {
			return nil, fmt.Errorf("Session %s not found", *sessionID)
		}
		if metadata.WorktreeID != worktreeID {
			return nil, fmt.Errorf("Session %s is not in worktree %s", *sessionID, worktreeID)
		}
		kept := []model.LabelData{}
		err = store.WithExistingMetadataMut(rt, *sessionID, func(m *model.SessionMetadata) {
			kept = untrackedMarks(m.Labels, tracked)
			m.Labels = kept
			// Keep the legacy single label in step for old clients.
			m.Label = nil
			if len(kept) > 0 {
				first := kept[0]
				m.Label = &first
			}
		})
		if err != nil {
			return nil, err
		}
		return kept, nil
	}

	kept := []model.LabelData{}
	err = projects.UpdateProjectsData(rt, func(data *projects.ProjectsData) error {
		for i := range data.Worktrees {
			w := &data.Worktrees[i]
			if w.ID != worktreeID {
				continue
			}
			kept = untrackedMarks(toModelLabels(w.Labels), tracked)
			w.Labels = toProjectLabels(kept)
			w.Label = nil
			return nil
		}
		return fmt.Errorf("Worktree %s not found", worktreeID)
	})
	if err != nil {
		return nil, err
	}
	return kept, nil
}

func listTrackedItemsCommand(_ context.Context, rt *core.Runtime, _ struct{}) (TrackedItemsResponse, error) {
	return listTrackedItems(rt)
}

func clearTrackedMarksCommand(_ context.Context, rt *core.Runtime, a clearTrackedArgs) ([]model.LabelData, error) {
	kept, err := clearTrackedMarks(rt, a.WorktreeID, a.SessionID)
	if err != nil {
		return nil, err
	}
	rt.EmitCacheInvalidation("sessions", "projects")
	return kept, nil
}
