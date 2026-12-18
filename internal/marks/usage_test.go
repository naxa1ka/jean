package marks

import (
	"context"
	"encoding/json"
	"reflect"
	"sync"
	"testing"

	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/chat/store"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/preferences"
	"github.com/coollabsio/jean/internal/projects"
)

func u64(v uint64) *uint64 { return &v }

func TestRenameInLabelsKeepsFieldsCaseInsensitive(t *testing.T) {
	labels := []model.LabelData{{Name: "bug", Color: "#f00", Pinned: true, AddedAt: u64(5)}, {Name: "Later", Color: "#00f"}}
	got, changed := renameInLabels(labels, "BUG", "Defect")
	want := []model.LabelData{{Name: "Defect", Color: "#f00", Pinned: true, AddedAt: u64(5)}, {Name: "Later", Color: "#00f"}}
	if !changed || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v changed=%v", got, changed)
	}
	if labels[0].Name != "bug" {
		t.Fatal("input changed")
	}
	if _, changed := renameInLabels(want, "nope", "x"); changed {
		t.Fatal("no match reported a change")
	}
	if _, changed := renameInLabels(want, "defect", "Defect"); changed {
		t.Fatal("same name reported a change")
	}
}

func TestRenameInLabelsMergesIntoExisting(t *testing.T) {
	labels := []model.LabelData{{Name: "Done", Color: "#0f0"}, {Name: "bug", Color: "#f00", Pinned: true}}
	got, changed := renameInLabels(labels, "bug", "done")
	if !changed || len(got) != 1 || got[0].Name != "Done" || got[0].Color != "#0f0" || !got[0].Pinned {
		t.Fatalf("got %+v changed=%v", got, changed)
	}
}

func TestRemoveFromLabelsCaseInsensitive(t *testing.T) {
	got, changed := removeFromLabels([]model.LabelData{{Name: "Bug"}, {Name: "Later"}, {Name: "BUG"}}, "bug")
	if !changed || !reflect.DeepEqual(got, []model.LabelData{{Name: "Later"}}) {
		t.Fatalf("got %+v changed=%v", got, changed)
	}
	if _, changed := removeFromLabels(got, "bug"); changed {
		t.Fatal("no match reported a change")
	}
}

type markFixture struct {
	t      *testing.T
	rt     *core.Runtime
	mu     sync.Mutex
	events []string
}

// newMarkFixture saves 2 projects, 3 worktrees (one archived) and sessions
// with and without the mark "Bug".
func newMarkFixture(t *testing.T) *markFixture {
	t.Helper()
	f := &markFixture{t: t, rt: newRuntime(t)}
	f.rt.Subscribe(func(event string, payload json.RawMessage) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.events = append(f.events, event+" "+string(payload))
	})
	bug := []projects.LabelData{{Name: "bug", Color: "#ff0000", Pinned: true}}
	if err := projects.SaveProjectsData(f.rt, &projects.ProjectsData{
		Projects: []projects.Project{
			{ID: "p1", Name: "one", Path: t.TempDir(), DefaultBranch: "main"},
			{ID: "p2", Name: "two", Path: t.TempDir(), DefaultBranch: "main"},
		},
		Worktrees: []projects.Worktree{
			{ID: "w1", ProjectID: "p1", Name: "a", Path: t.TempDir(), Branch: "a", Labels: bug},
			{ID: "w2", ProjectID: "p2", Name: "b", Path: t.TempDir(), Branch: "b", Labels: bug},
			{ID: "w3", ProjectID: "p2", Name: "c", Path: t.TempDir(), Branch: "c", Labels: bug, ArchivedAt: u64(1)},
			{ID: "w4", ProjectID: "p2", Name: "d", Path: t.TempDir(), Branch: "d"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	sessions := []struct {
		id, worktree   string
		labels         []model.LabelData
		archived, gone bool // gone: archived only in the index
	}{
		{id: "s1", worktree: "w1", labels: []model.LabelData{{Name: "BUG", Color: "#ff0000"}, {Name: "Later", Color: "#000000"}}},
		{id: "s2", worktree: "w2", labels: []model.LabelData{{Name: "Later", Color: "#000000"}}},
		{id: "s3", worktree: "w2", labels: []model.LabelData{{Name: "bug", Color: "#ff0000"}}, archived: true},
		{id: "s4", worktree: "w2", labels: []model.LabelData{{Name: "bug", Color: "#ff0000"}}, gone: true},
		{id: "s5", worktree: "w4", labels: []model.LabelData{{Name: "Bug", Color: "#ff0000"}}},
	}
	for _, s := range sessions {
		m := &model.SessionMetadata{ID: s.id, WorktreeID: s.worktree, Labels: s.labels}
		if s.archived {
			m.ArchivedAt = u64(2)
		}
		if err := store.SaveMetadata(f.rt, m); err != nil {
			t.Fatal(err)
		}
		entry := m.ToIndexEntry()
		if s.gone {
			entry.ArchivedAt = u64(3)
		}
		if err := store.WithIndexMut(f.rt, s.worktree, func(index *model.WorktreeIndex) error {
			index.WorktreeID = s.worktree
			index.Sessions = append(index.Sessions, entry)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := preferences.Mutate(context.Background(), f.rt, func(p *preferences.AppPreferences) error {
		p.MarkDefinitions = []preferences.MarkDefinition{def("Bug", "#ff0000", nil, true), def("Later", "#000000", nil, false)}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.takeEvents()
	return f
}

func (f *markFixture) takeEvents() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	e := f.events
	f.events = nil
	return e
}

func (f *markFixture) call(name, args string) (MarkUsage, error) {
	f.t.Helper()
	out, err := core.Dispatch(context.Background(), f.rt, name, json.RawMessage(args))
	if err != nil {
		return MarkUsage{}, err
	}
	var usage MarkUsage
	if err := json.Unmarshal(out, &usage); err != nil {
		f.t.Fatal(err)
	}
	return usage, nil
}

func (f *markFixture) worktreeLabels(id string) []projects.LabelData {
	f.t.Helper()
	data, err := projects.LoadProjectsData(f.rt)
	if err != nil {
		f.t.Fatal(err)
	}
	return data.FindWorktree(id).Labels
}

func (f *markFixture) sessionLabels(id string) []model.LabelData {
	f.t.Helper()
	m, err := store.LoadMetadata(f.rt, id)
	if err != nil || m == nil {
		f.t.Fatalf("load %s: %v", id, err)
	}
	return m.Labels
}

func (f *markFixture) definitionNames() []string {
	f.t.Helper()
	p, err := preferences.Load(f.rt)
	if err != nil {
		f.t.Fatal(err)
	}
	return names(p.MarkDefinitions)
}

const allInvalidated = `cache:invalidate {"keys":["preferences","sessions","projects"]}`

func TestCountMarkUsageSkipsArchived(t *testing.T) {
	f := newMarkFixture(t)
	usage, err := f.call("count_mark_usage", `{"name":"BUG"}`)
	// w1, w2 count; w3 archived. s1 and s5 count; s3 archived, s4 archived in the index.
	if err != nil || usage != (MarkUsage{Worktrees: 2, Sessions: 2}) {
		t.Fatalf("got %+v %v", usage, err)
	}
}

func TestRenameMarkEverywhere(t *testing.T) {
	f := newMarkFixture(t)
	usage, err := f.call("rename_mark", `{"oldName":"bug","newName":" Defect "}`)
	// All items are changed, archived ones too: w1, w2, w3; s1, s3, s4, s5.
	if err != nil || usage != (MarkUsage{Worktrees: 3, Sessions: 4}) {
		t.Fatalf("got %+v %v", usage, err)
	}
	if got := f.definitionNames(); !reflect.DeepEqual(got, []string{"Defect", "Later"}) {
		t.Fatalf("list %v", got)
	}
	if got := f.worktreeLabels("w2"); len(got) != 1 || got[0].Name != "Defect" || !got[0].Pinned || got[0].Color != "#ff0000" {
		t.Fatalf("w2 %+v", got)
	}
	if got := f.sessionLabels("s1"); len(got) != 2 || got[0].Name != "Defect" || got[1].Name != "Later" {
		t.Fatalf("s1 %+v", got)
	}
	if got := f.sessionLabels("s2"); len(got) != 1 || got[0].Name != "Later" {
		t.Fatalf("s2 %+v", got)
	}
	if ev := f.takeEvents(); !reflect.DeepEqual(ev, []string{allInvalidated}) {
		t.Fatalf("events %v", ev)
	}
}

func TestRenameMarkRetryFinishesItemsAfterTheListWasRenamed(t *testing.T) {
	f := newMarkFixture(t)
	// A rename that stopped after the list: items still carry the old name.
	if _, err := preferences.Mutate(context.Background(), f.rt, func(p *preferences.AppPreferences) error {
		p.MarkDefinitions[0].Name = "Defect"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.takeEvents()

	usage, err := f.call("rename_mark", `{"oldName":"Bug","newName":"Defect"}`)
	if err != nil || usage != (MarkUsage{Worktrees: 3, Sessions: 4}) {
		t.Fatalf("got %+v %v", usage, err)
	}
	if got := f.definitionNames(); !reflect.DeepEqual(got, []string{"Defect", "Later"}) {
		t.Fatalf("list %v", got)
	}
	if got := f.worktreeLabels("w1"); got[0].Name != "Defect" {
		t.Fatalf("w1 %+v", got)
	}
	if ev := f.takeEvents(); !reflect.DeepEqual(ev, []string{allInvalidated}) {
		t.Fatalf("events %v", ev)
	}
}

func TestRenameMarkIntoExistingNameChangesNothing(t *testing.T) {
	f := newMarkFixture(t)
	if _, err := f.call("rename_mark", `{"oldName":"Bug","newName":"later"}`); err == nil || err.Error() != "A mark named 'later' already exists" {
		t.Fatalf("got %v", err)
	}
	if _, err := f.call("rename_mark", `{"oldName":"Nope","newName":"x"}`); err == nil || err.Error() != "Mark 'Nope' is not in the list" {
		t.Fatalf("got %v", err)
	}
	if _, err := f.call("rename_mark", `{"oldName":"Bug","newName":"  "}`); err == nil {
		t.Fatal("accepted an empty name")
	}
	if got := f.definitionNames(); !reflect.DeepEqual(got, []string{"Bug", "Later"}) {
		t.Fatalf("list %v", got)
	}
	if got := f.worktreeLabels("w1"); got[0].Name != "bug" {
		t.Fatalf("w1 %+v", got)
	}
	if got := f.sessionLabels("s1"); got[0].Name != "BUG" {
		t.Fatalf("s1 %+v", got)
	}
	if ev := f.takeEvents(); len(ev) != 0 {
		t.Fatalf("events %v", ev)
	}
}

func TestRemoveMarkEverywhere(t *testing.T) {
	f := newMarkFixture(t)
	usage, err := f.call("remove_mark_everywhere", `{"name":"BUG"}`)
	if err != nil || usage != (MarkUsage{Worktrees: 3, Sessions: 4}) {
		t.Fatalf("got %+v %v", usage, err)
	}
	if got := f.definitionNames(); !reflect.DeepEqual(got, []string{"Later"}) {
		t.Fatalf("list %v", got)
	}
	if got := f.worktreeLabels("w1"); len(got) != 0 {
		t.Fatalf("w1 %+v", got)
	}
	if got := f.sessionLabels("s1"); len(got) != 1 || got[0].Name != "Later" {
		t.Fatalf("s1 %+v", got)
	}
	if got := f.sessionLabels("s5"); len(got) != 0 {
		t.Fatalf("s5 %+v (legacy label came back?)", got)
	}
	if ev := f.takeEvents(); !reflect.DeepEqual(ev, []string{allInvalidated}) {
		t.Fatalf("events %v", ev)
	}
	if usage, _ := f.call("count_mark_usage", `{"name":"bug"}`); usage != (MarkUsage{}) {
		t.Fatalf("count after remove %+v", usage)
	}
}
