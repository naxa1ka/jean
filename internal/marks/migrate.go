package marks

import (
	"context"
	"log"

	"github.com/coollabsio/jean/internal/chat/store"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/preferences"
	"github.com/coollabsio/jean/internal/projects"
)

// collectUsedMarkDefinitions lists the labels in use on worktrees, then on
// sessions, as mark list entries.
func collectUsedMarkDefinitions(rt *core.Runtime) ([]preferences.MarkDefinition, error) {
	var used []preferences.MarkDefinition
	add := func(name, color string) {
		used = append(used, preferences.MarkDefinition{Name: name, Color: color})
	}
	data, err := projects.LoadProjectsData(rt)
	if err != nil {
		return nil, err
	}
	for _, w := range data.Worktrees {
		for _, l := range w.Labels {
			add(l.Name, l.Color)
		}
	}
	ids, err := store.ListAllSessionIDs(rt)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		metadata, err := store.LoadMetadata(rt, id)
		if err != nil {
			log.Printf("Mark migration skips session %s: %v", id, err)
			continue
		}
		if metadata == nil {
			continue
		}
		for _, l := range metadata.Labels {
			add(l.Name, l.Color)
		}
	}
	return used, nil
}

// migrateMarkDefinitions is the one-time server migration: it adds every
// label in use on worktrees and sessions to the mark list. It returns at once
// after the first success. Pins (ui-state.json pinned_labels) belong to the
// clients and are not touched.
func migrateMarkDefinitions(ctx context.Context, rt *core.Runtime) error {
	if p, err := preferences.Read(rt); err != nil {
		return err
	} else if p.MarksMigrated {
		return nil
	}
	used, err := collectUsedMarkDefinitions(rt)
	if err != nil {
		return err
	}
	changed := false
	if _, err := preferences.Mutate(ctx, rt, func(p *preferences.AppPreferences) error {
		if p.MarksMigrated {
			return nil
		}
		p.MarkDefinitions, changed = MergeMarkDefinitions(p.MarkDefinitions, used)
		p.MarksMigrated = true
		return nil
	}); err != nil {
		return err
	}
	if changed {
		rt.EmitCacheInvalidation("preferences")
	}
	return nil
}
