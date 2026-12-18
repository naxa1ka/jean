package model

import (
	"encoding/json"
	"strings"
	"testing"
)

func mark(name, color string) LabelData { return LabelData{Name: name, Color: color} }

func markAt(name string, addedAt uint64) LabelData {
	return LabelData{Name: name, Color: "#22c55e", AddedAt: &addedAt}
}

func labelNames(labels []LabelData) string {
	names := make([]string, len(labels))
	for i, l := range labels {
		names[i] = l.Name
	}
	return strings.Join(names, ",")
}

func addedAt(l LabelData) any {
	if l.AddedAt == nil {
		return nil
	}
	return *l.AddedAt
}

// loadLabelMetadata loads metadata JSON the way loadMetadataLocked does.
func loadLabelMetadata(t *testing.T, extra string) SessionMetadata {
	t.Helper()
	base, err := json.Marshal(NewSessionMetadata("s", "wt", "Session", 0))
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(base, &obj); err != nil {
		t.Fatal(err)
	}
	var add map[string]json.RawMessage
	if err := json.Unmarshal([]byte(extra), &add); err != nil {
		t.Fatal(err)
	}
	for k, v := range add {
		obj[k] = v
	}
	data, _ := json.Marshal(obj)
	var m SessionMetadata
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	m.NormalizeLabels()
	return m
}

func TestSessionLabelLegacyStringMovesToLabels(t *testing.T) {
	m := loadLabelMetadata(t, `{"label":"Needs testing"}`)
	if len(m.Labels) != 1 || m.Labels[0].Name != "Needs testing" || m.Labels[0].Color != DefaultLabelColor || m.Label != nil {
		t.Fatalf("labels %+v label %+v", m.Labels, m.Label)
	}
}

func TestSessionLabelLegacyObjectMovesToLabels(t *testing.T) {
	m := loadLabelMetadata(t, `{"label":{"name":"Bug","color":"#ef4444"}}`)
	if len(m.Labels) != 1 || m.Labels[0].Name != "Bug" || m.Labels[0].Color != "#ef4444" || m.Label != nil {
		t.Fatalf("labels %+v label %+v", m.Labels, m.Label)
	}
}

func TestSessionLabelLabelsWinOverLegacyLabel(t *testing.T) {
	m := loadLabelMetadata(t, `{"labels":[{"name":"Keep","color":"#22c55e"},{"name":"keep","color":"#000"}],"label":{"name":"Legacy","color":"#eab308"}}`)
	if labelNames(m.Labels) != "Keep" || m.Label != nil {
		t.Fatalf("labels %+v label %+v", m.Labels, m.Label)
	}
}

func TestSessionLabelMetadataRoundtripWritesLabelsNotLabel(t *testing.T) {
	m := loadLabelMetadata(t, `{"label":"Needs testing"}`)
	data, err := MarshalPretty(&m)
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		t.Fatal(err)
	}
	if _, ok := obj["label"]; ok {
		t.Fatalf("metadata still writes label: %s", data)
	}
	var reloaded SessionMetadata
	if err := json.Unmarshal(data, &reloaded); err != nil {
		t.Fatal(err)
	}
	if labelNames(reloaded.Labels) != "Needs testing" || reloaded.Label != nil {
		t.Fatalf("reloaded labels %+v label %+v", reloaded.Labels, reloaded.Label)
	}
}

func TestSessionLabelWireSessionSendsFirstMarkAsLabel(t *testing.T) {
	m := loadLabelMetadata(t, `{"labels":[{"name":"First","color":"#22c55e"},{"name":"Second","color":"#ef4444"}]}`)
	data, err := json.Marshal(m.ToSession())
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Labels []LabelData `json:"labels"`
		Label  *LabelData  `json:"label"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	if len(wire.Labels) != 2 || wire.Label == nil || wire.Label.Name != "First" {
		t.Fatalf("wire %+v", wire)
	}
}

func TestSessionLabelSessionToMetadataCopiesLabels(t *testing.T) {
	m := loadLabelMetadata(t, `{}`)
	s := m.ToSession()
	s.Labels = []LabelData{mark("A", "#22c55e"), mark("B", "#ef4444")}
	stale := mark("Stale", "#eab308")
	s.Label = &stale
	m.UpdateFromSession(&s)
	if labelNames(m.Labels) != "A,B" || m.Label != nil {
		t.Fatalf("labels %+v label %+v", m.Labels, m.Label)
	}

	// An old client that only sends label still sets the first mark.
	s.Labels = nil
	m.UpdateFromSession(&s)
	if labelNames(m.Labels) != "Stale" {
		t.Fatalf("labels %+v", m.Labels)
	}
}

func TestSessionLabelUpdateReplacesListAndWinsOverLegacyArgs(t *testing.T) {
	current := []LabelData{markAt("Old", 1)}
	ignored := mark("Ignored", "#eab308")
	next, err := ApplySessionLabelUpdate(current, &[]LabelData{mark("  New  ", " #ABC "), mark("Other", "#ef4444")}, true, &ignored, true, 50)
	if err != nil {
		t.Fatal(err)
	}
	if labelNames(next) != "New,Other" || next[0].Color != "#ABC" {
		t.Fatalf("next %+v", next)
	}
}

func TestSessionLabelUpdateKeepsAddedAtForOldNames(t *testing.T) {
	current := []LabelData{markAt("Keep", 10), markAt("Drop", 20)}
	next, err := ApplySessionLabelUpdate(current, &[]LabelData{mark("keep", "#ef4444"), mark("Fresh", "#22c55e")}, false, nil, false, 99)
	if err != nil {
		t.Fatal(err)
	}
	if addedAt(next[0]) != uint64(10) || addedAt(next[1]) != uint64(99) {
		t.Fatalf("next %+v", next)
	}

	// A client-sent added_at for a new name is replaced with now.
	next, err = ApplySessionLabelUpdate(current, &[]LabelData{markAt("Brand new", 5)}, false, nil, false, 99)
	if err != nil {
		t.Fatal(err)
	}
	if addedAt(next[0]) != uint64(99) {
		t.Fatalf("next %+v", next)
	}
}

func TestSessionLabelUpdateDedupesQuietly(t *testing.T) {
	next, err := ApplySessionLabelUpdate(nil, &[]LabelData{mark("Bug", "#ef4444"), mark("BUG", "#22c55e")}, false, nil, false, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(next) != 1 || next[0].Color != "#ef4444" {
		t.Fatalf("next %+v", next)
	}
}

func TestSessionLabelUpdateRejectsInvalidLists(t *testing.T) {
	apply := func(labels ...LabelData) error {
		_, err := ApplySessionLabelUpdate(nil, &labels, false, nil, false, 1)
		return err
	}
	tooMany := make([]LabelData, 0, MaxSessionLabels+1)
	for i := 0; i <= MaxSessionLabels; i++ {
		tooMany = append(tooMany, mark("m"+strings.Repeat("x", i), "#22c55e"))
	}
	if err := apply(tooMany...); err == nil {
		t.Error("21 marks accepted")
	}
	if err := apply(mark("   ", "#22c55e")); err == nil {
		t.Error("blank name accepted")
	}
	if err := apply(mark(strings.Repeat("x", MaxLabelNameChars+1), "#22c55e")); err == nil {
		t.Error("65 chars accepted")
	}
	if err := apply(mark(strings.Repeat("\u00e9", MaxLabelNameChars), "#22c55e")); err != nil {
		t.Errorf("64 x é rejected: %v", err)
	}
	for _, color := range []string{"red", "#12", "#12345g", "eab308", "#eab3088"} {
		if err := apply(mark("A", color)); err == nil {
			t.Errorf("%s must be rejected", color)
		}
	}
}

func TestSessionLabelLegacySetReplacesOrPushesFirstMark(t *testing.T) {
	current := []LabelData{markAt("First", 1), markAt("Second", 2)}
	label := mark("New", "#000")
	next, err := ApplySessionLabelUpdate(current, nil, true, &label, false, 9)
	if err != nil {
		t.Fatal(err)
	}
	if labelNames(next) != "New,Second" || addedAt(next[0]) != uint64(9) || addedAt(next[1]) != uint64(2) {
		t.Fatalf("next %+v", next)
	}
	if labelNames(current) != "First,Second" {
		t.Fatalf("current changed: %+v", current)
	}

	next, err = ApplySessionLabelUpdate(nil, nil, true, &label, false, 9)
	if err != nil {
		t.Fatal(err)
	}
	if labelNames(next) != "New" {
		t.Fatalf("next %+v", next)
	}
}

func TestSessionLabelLegacyNullAndClearRemoveOnlyFirstMark(t *testing.T) {
	current := []LabelData{markAt("First", 1), markAt("Second", 2)}
	afterNull, err := ApplySessionLabelUpdate(current, nil, true, nil, false, 9)
	if err != nil || labelNames(afterNull) != "Second" {
		t.Fatalf("after null %+v %v", afterNull, err)
	}
	afterClear, err := ApplySessionLabelUpdate(current, nil, false, nil, true, 9)
	if err != nil || labelNames(afterClear) != "Second" || addedAt(afterClear[0]) != uint64(2) {
		t.Fatalf("after clear %+v %v", afterClear, err)
	}
	empty, err := ApplySessionLabelUpdate(nil, nil, true, nil, true, 9)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty %+v %v", empty, err)
	}
	same, err := ApplySessionLabelUpdate(current, nil, false, nil, false, 9)
	if err != nil || len(same) != 2 {
		t.Fatalf("same %+v %v", same, err)
	}
}
