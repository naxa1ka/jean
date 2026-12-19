package marks

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/chat/store"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/preferences"
	"github.com/coollabsio/jean/internal/projects"
)

func def(name, color string, icon *string, tracked bool) preferences.MarkDefinition {
	return preferences.MarkDefinition{Name: name, Color: color, Icon: icon, Tracked: tracked}
}

func ptr(s string) *string { return &s }

func names(list []preferences.MarkDefinition) []string {
	out := make([]string, len(list))
	for i, d := range list {
		out[i] = d.Name
	}
	return out
}

func newRuntime(t *testing.T) *core.Runtime {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	rt, err := core.NewRuntime(filepath.Join(t.TempDir(), "data"), "")
	if err != nil {
		t.Fatal(err)
	}
	return rt
}

func dispatch(t *testing.T, rt *core.Runtime, name string, list []preferences.MarkDefinition) ([]preferences.MarkDefinition, error) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"definitions": list})
	if err != nil {
		t.Fatal(err)
	}
	out, err := core.Dispatch(context.Background(), rt, name, raw)
	if err != nil {
		return nil, err
	}
	var got []preferences.MarkDefinition
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	return got, nil
}

func TestValidateAcceptsAndTrims(t *testing.T) {
	list, err := ValidateMarkDefinitions([]preferences.MarkDefinition{
		def("  Bug ", " #ff0000 ", ptr("  "), true),
		def("Later", "#abc", ptr(" 🔖 "), false),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []preferences.MarkDefinition{def("Bug", "#ff0000", nil, true), def("Later", "#abc", ptr("🔖"), false)}
	if !reflect.DeepEqual(list, want) {
		t.Fatalf("got %+v", list)
	}
}

func TestValidateRejectsBadInput(t *testing.T) {
	long := strings.Repeat("x", model.MaxLabelNameChars+1)
	longIcon := strings.Repeat("🔖", 5) // 20 bytes
	for _, bad := range [][]preferences.MarkDefinition{
		{def("  ", "#fff", nil, false)},
		{def(long, "#fff", nil, false)},
		{def("A", "#fff", nil, false), def("a", "#000", nil, false)},
		{def("A", "red", nil, false)},
		{def("A", "#fff", &longIcon, false)},
	} {
		if _, err := ValidateMarkDefinitions(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	var tooMany []preferences.MarkDefinition
	for i := 0; i <= MaxMarkDefinitions; i++ {
		tooMany = append(tooMany, def("m"+strings.Repeat("i", i), "#fff", nil, false))
	}
	if _, err := ValidateMarkDefinitions(tooMany); err == nil {
		t.Error("accepted 201 marks")
	}
	if _, err := ValidateMarkDefinitions([]preferences.MarkDefinition{def(strings.Repeat("y", model.MaxLabelNameChars), "#fff", nil, false)}); err != nil {
		t.Errorf("rejected a 64-char name: %v", err)
	}
}

func TestSanitizeFixesInsteadOfDropping(t *testing.T) {
	longIcon := strings.Repeat("🔖", 5)
	clean, ok := sanitizeMarkDefinition(def(strings.Repeat("z", model.MaxLabelNameChars)+"tail", "not-a-color", &longIcon, true))
	if !ok || len([]rune(clean.Name)) != model.MaxLabelNameChars || clean.Color != model.DefaultLabelColor || clean.Icon != nil || !clean.Tracked {
		t.Fatalf("got %+v", clean)
	}
	if _, ok := sanitizeMarkDefinition(def("   ", "#fff", nil, false)); ok {
		t.Fatal("kept a blank name")
	}
}

func TestMergeUnionKeepsOrderAndExistingValues(t *testing.T) {
	list, changed := MergeMarkDefinitions(preferences.DefaultMarkDefinitions(), []preferences.MarkDefinition{
		def("needs TESTING", "#000000", ptr("x"), true),
		def("Bug", "#ff0000", nil, false),
		def("  ", "#ff0000", nil, false),
		def("bug", "#00ff00", nil, false),
		def("Docs", "bad", nil, false),
	})
	if !changed || !reflect.DeepEqual(names(list), []string{"Review later", "Needs testing", "Bug", "Docs"}) {
		t.Fatalf("got %v changed=%v", names(list), changed)
	}
	if !reflect.DeepEqual(list[1], preferences.DefaultMarkDefinitions()[1]) || list[2].Color != "#ff0000" || list[3].Color != model.DefaultLabelColor {
		t.Fatalf("values: %+v", list)
	}
	if _, changed := MergeMarkDefinitions(list, []preferences.MarkDefinition{def("docs", "#fff", nil, false)}); changed {
		t.Fatal("a known name changed the list")
	}
}

func TestSetAndMergeCommands(t *testing.T) {
	rt := newRuntime(t)
	got, err := dispatch(t, rt, "set_mark_definitions", []preferences.MarkDefinition{def(" Bug ", "#ff0000", nil, true)})
	if err != nil || !reflect.DeepEqual(got, []preferences.MarkDefinition{def("Bug", "#ff0000", nil, true)}) {
		t.Fatalf("set: %+v %v", got, err)
	}
	if _, err := dispatch(t, rt, "set_mark_definitions", []preferences.MarkDefinition{def("A", "#fff", nil, false), def("a", "#fff", nil, false)}); err == nil ||
		err.Error() != "Mark 'a' is in the list more than once" {
		t.Fatalf("dup set error = %v", err)
	}
	got, err = dispatch(t, rt, "merge_mark_definitions", preferences.DefaultMarkDefinitions())
	if err != nil || !reflect.DeepEqual(names(got), []string{"Bug", "Review later", "Needs testing"}) {
		t.Fatalf("merge: %v %v", names(got), err)
	}
	if p, _ := preferences.Load(rt); !reflect.DeepEqual(p.MarkDefinitions, got) {
		t.Fatalf("stored %+v", p.MarkDefinitions)
	}
	out, err := core.Dispatch(context.Background(), rt, "set_mark_definitions", json.RawMessage(`{"definitions":[]}`))
	if err != nil || string(out) != "[]" {
		t.Fatalf("empty set = %s %v", out, err)
	}
	if _, err := core.Dispatch(context.Background(), rt, "merge_mark_definitions", json.RawMessage(`{}`)); err == nil || err.Error() != "Missing field: definitions" {
		t.Fatalf("missing arg error = %v", err)
	}
}

func TestMigrationAddsUsedLabelsOnce(t *testing.T) {
	rt := newRuntime(t)
	projectDir, worktreeDir := t.TempDir(), t.TempDir()
	if err := projects.SaveProjectsData(rt, &projects.ProjectsData{
		Projects: []projects.Project{{ID: "p1", Name: "p", Path: projectDir, DefaultBranch: "main"}},
		Worktrees: []projects.Worktree{{ID: "w1", ProjectID: "p1", Name: "w", Path: worktreeDir, Branch: "w",
			Labels: []projects.LabelData{{Name: "Bug", Color: "#ff0000"}, {Name: "review LATER", Color: "#000000"}}}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveMetadata(rt, &model.SessionMetadata{ID: "s1", WorktreeID: "w1",
		Labels: []model.LabelData{{Name: "Blocked", Color: "nope"}, {Name: "bug", Color: "#00ff00"}}}); err != nil {
		t.Fatal(err)
	}
	if err := migrateMarkDefinitions(context.Background(), rt); err != nil {
		t.Fatal(err)
	}
	p, err := preferences.Load(rt)
	if err != nil {
		t.Fatal(err)
	}
	if !p.MarksMigrated || !reflect.DeepEqual(names(p.MarkDefinitions), []string{"Review later", "Needs testing", "Bug", "Blocked"}) ||
		p.MarkDefinitions[3].Color != "#eab308" || p.MarkDefinitions[0].Color != "#3b82f6" {
		t.Fatalf("after migration: %+v migrated=%v", p.MarkDefinitions, p.MarksMigrated)
	}
	path := filepath.Join(rt.DataDir, "preferences.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrateMarkDefinitions(context.Background(), rt); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("second migration changed preferences.json")
	}
}
