// Package marks owns the server mark list (preferences.json
// mark_definitions): the set/merge commands and the one-time migration that
// adds every label in use.
package marks

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/preferences"
)

// MaxMarkDefinitions is the maximum number of entries in the mark list
// (strict validation only).
const MaxMarkDefinitions = 200

// MaxMarkIconBytes is the maximum length in bytes of a mark icon (one emoji).
const MaxMarkIconBytes = 16

func trimmedIcon(icon *string) *string {
	if icon == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*icon)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// ValidateMarkDefinitions strictly checks a full list from the user
// (set_mark_definitions) and returns it trimmed. The order is the display order.
func ValidateMarkDefinitions(list []preferences.MarkDefinition) ([]preferences.MarkDefinition, error) {
	if len(list) > MaxMarkDefinitions {
		return nil, fmt.Errorf("The mark list can have at most %d marks", MaxMarkDefinitions)
	}
	seen := make(map[string]bool, len(list))
	next := make([]preferences.MarkDefinition, 0, len(list))
	for _, d := range list {
		name := strings.TrimSpace(d.Name)
		if n := utf8.RuneCountInString(name); n == 0 || n > model.MaxLabelNameChars {
			return nil, fmt.Errorf("Mark name must be 1 to %d characters", model.MaxLabelNameChars)
		}
		key := strings.ToLower(name)
		if seen[key] {
			return nil, fmt.Errorf("Mark '%s' is in the list more than once", name)
		}
		seen[key] = true
		color := strings.TrimSpace(d.Color)
		if !model.IsValidLabelColor(color) {
			return nil, fmt.Errorf("Mark color must be a hex color like #eab308, got '%s'", color)
		}
		icon := trimmedIcon(d.Icon)
		if icon != nil && len(*icon) > MaxMarkIconBytes {
			return nil, fmt.Errorf("Mark icon must be at most %d bytes", MaxMarkIconBytes)
		}
		next = append(next, preferences.MarkDefinition{Name: name, Color: color, Icon: icon, Tracked: d.Tracked})
	}
	return next, nil
}

// sanitizeMarkDefinition is the lenient cleanup for merge and migration input:
// a long name is cut, a bad color becomes the default color, a bad icon is
// removed. ok is false only when the trimmed name is empty.
func sanitizeMarkDefinition(d preferences.MarkDefinition) (preferences.MarkDefinition, bool) {
	name := strings.TrimSpace(d.Name)
	if runes := []rune(name); len(runes) > model.MaxLabelNameChars {
		name = strings.TrimSpace(string(runes[:model.MaxLabelNameChars]))
	}
	if name == "" {
		return preferences.MarkDefinition{}, false
	}
	color := strings.TrimSpace(d.Color)
	if !model.IsValidLabelColor(color) {
		color = model.DefaultLabelColor
	}
	icon := trimmedIcon(d.Icon)
	if icon != nil && len(*icon) > MaxMarkIconBytes {
		icon = nil
	}
	return preferences.MarkDefinition{Name: name, Color: color, Icon: icon, Tracked: d.Tracked}, true
}

// MergeMarkDefinitions is a union by name (case-insensitive). Existing
// entries keep their place and values; new names are sanitized and appended
// in input order. changed is true when entries were added.
func MergeMarkDefinitions(existing, incoming []preferences.MarkDefinition) (merged []preferences.MarkDefinition, changed bool) {
	seen := make(map[string]bool, len(existing)+len(incoming))
	merged = append([]preferences.MarkDefinition{}, existing...)
	for _, d := range existing {
		seen[strings.ToLower(d.Name)] = true
	}
	for _, d := range incoming {
		clean, ok := sanitizeMarkDefinition(d)
		if !ok || seen[strings.ToLower(clean.Name)] {
			continue
		}
		seen[strings.ToLower(clean.Name)] = true
		merged = append(merged, clean)
	}
	return merged, len(merged) != len(existing)
}
