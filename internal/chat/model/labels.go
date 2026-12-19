package model

// Session marks (labels): a session holds a list of marks. The legacy single
// Label field is read for migration only and is sent on the wire as the
// first mark for old clients.

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// MaxSessionLabels is the maximum number of marks on one session.
const MaxSessionLabels = 20

// MaxLabelNameChars is the maximum length (in characters) of a trimmed mark name.
const MaxLabelNameChars = 64

// IsValidLabelColor reports whether color is a #rgb or #rrggbb hex color.
func IsValidLabelColor(color string) bool {
	hex, ok := strings.CutPrefix(color, "#")
	if !ok || (len(hex) != 3 && len(hex) != 6) {
		return false
	}
	for _, c := range hex {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// DedupeLabelsByName drops later marks whose name repeats an earlier one
// (case-insensitive) and keeps the order.
func DedupeLabelsByName(labels []LabelData) []LabelData {
	seen := make(map[string]bool, len(labels))
	out := labels[:0:0]
	for _, label := range labels {
		key := strings.ToLower(label.Name)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, label)
	}
	return out
}

// validateSessionLabels trims and checks a full mark list. A mark whose name
// is already in current keeps its AddedAt; a new name gets nowMs.
// Duplicates are dropped quietly.
func validateSessionLabels(current, labels []LabelData, nowMs uint64) ([]LabelData, error) {
	next := make([]LabelData, 0, len(labels))
	for _, label := range labels {
		label.Name = strings.TrimSpace(label.Name)
		label.Color = strings.TrimSpace(label.Color)
		if n := utf8.RuneCountInString(label.Name); n == 0 || n > MaxLabelNameChars {
			return nil, fmt.Errorf("Mark name must be 1 to %d characters", MaxLabelNameChars)
		}
		if !IsValidLabelColor(label.Color) {
			return nil, fmt.Errorf("Mark color must be a hex color like #eab308, got '%s'", label.Color)
		}
		now := nowMs
		label.AddedAt = &now
		for _, existing := range current {
			if strings.EqualFold(existing.Name, label.Name) {
				label.AddedAt = clonePtr(existing.AddedAt)
				break
			}
		}
		next = append(next, label)
	}
	next = DedupeLabelsByName(next)
	if len(next) > MaxSessionLabels {
		return nil, fmt.Errorf("A session can have at most %d marks", MaxSessionLabels)
	}
	return next, nil
}

// ApplySessionLabelUpdate computes the next session mark list for
// update_session_state. labels replaces the whole list and wins over the
// legacy args. The legacy label (labelSet; nil label = clear) and clearLabel
// args change only the first mark.
func ApplySessionLabelUpdate(current []LabelData, labels *[]LabelData, labelSet bool, label *LabelData, clearLabel bool, nowMs uint64) ([]LabelData, error) {
	if labels != nil {
		return validateSessionLabels(current, *labels, nowMs)
	}
	next := slices.Clone(current)
	switch {
	case labelSet && label != nil:
		if len(next) == 0 {
			next = append(next, *label)
		} else {
			next[0] = *label
		}
	case labelSet || clearLabel:
		if len(next) > 0 {
			next = next[1:]
		}
	default:
		return next, nil
	}
	return validateSessionLabels(current, next, nowMs)
}

// NormalizeLabels moves a legacy single label into Labels (when Labels is
// empty), drops the legacy field, and dedupes the marks by name.
func (m *SessionMetadata) NormalizeLabels() {
	m.Labels = sessionLabelsOf(m.Labels, m.Label)
	m.Label = nil
	m.Labels = DedupeLabelsByName(m.Labels)
}

// sessionLabelsOf returns labels, or the legacy single label when labels is
// empty.
func sessionLabelsOf(labels []LabelData, legacy *LabelData) []LabelData {
	if len(labels) == 0 && legacy != nil {
		return []LabelData{*legacy}
	}
	return labels
}

// firstLabel returns a copy of the first mark, or nil when there is none.
func firstLabel(labels []LabelData) *LabelData {
	if len(labels) == 0 {
		return nil
	}
	first := labels[0]
	return &first
}
