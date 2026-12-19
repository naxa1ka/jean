package marks

import (
	"context"
	"log"

	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/preferences"
)

type definitionsArgs struct {
	Definitions []preferences.MarkDefinition `json:"definitions"`
}

func init() {
	core.CommandRequired("set_mark_definitions", []string{"definitions"}, setMarkDefinitions)
	core.CommandRequired("merge_mark_definitions", []string{"definitions"}, mergeMarkDefinitions)
	core.CommandRequired("count_mark_usage", []string{"name"}, countMarkUsage)
	core.CommandRequired("rename_mark", []string{"old_name", "new_name"}, renameMark)
	core.CommandRequired("remove_mark_everywhere", []string{"name"}, removeMarkEverywhere)
	core.CommandRequired("list_tracked_items", nil, listTrackedItemsCommand)
	core.CommandRequired("clear_tracked_marks", []string{"worktree_id", "worktree_path"}, clearTrackedMarksCommand)
	core.OnStart(func(rt *core.Runtime) {
		go func() {
			if err := migrateMarkDefinitions(context.Background(), rt); err != nil {
				log.Printf("Mark list migration failed: %v", err)
			}
		}()
	})
}

// setMarkDefinitions replaces the server mark list (strict validation).
func setMarkDefinitions(ctx context.Context, rt *core.Runtime, a definitionsArgs) ([]preferences.MarkDefinition, error) {
	list, err := ValidateMarkDefinitions(a.Definitions)
	if err != nil {
		return nil, err
	}
	saved, err := preferences.Mutate(ctx, rt, func(p *preferences.AppPreferences) error {
		p.MarkDefinitions = list
		return nil
	})
	if err != nil {
		return nil, err
	}
	rt.EmitCacheInvalidation("preferences")
	return nonNil(saved.MarkDefinitions), nil
}

// mergeMarkDefinitions adds new names to the server mark list. Existing
// entries keep their place and values.
func mergeMarkDefinitions(ctx context.Context, rt *core.Runtime, a definitionsArgs) ([]preferences.MarkDefinition, error) {
	changed := false
	saved, err := preferences.Mutate(ctx, rt, func(p *preferences.AppPreferences) error {
		p.MarkDefinitions, changed = MergeMarkDefinitions(p.MarkDefinitions, a.Definitions)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if changed {
		rt.EmitCacheInvalidation("preferences")
	}
	return nonNil(saved.MarkDefinitions), nil
}

// nonNil makes an empty list encode as [] (not null).
func nonNil(list []preferences.MarkDefinition) []preferences.MarkDefinition {
	if list == nil {
		return []preferences.MarkDefinition{}
	}
	return list
}
