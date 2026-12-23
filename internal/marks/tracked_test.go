package marks

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/chat/store"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/preferences"
	"github.com/coollabsio/jean/internal/projects"
)

func (f *markFixture) tracked() TrackedItemsResponse {
	f.t.Helper()
	out, err := core.Dispatch(context.Background(), f.rt, "list_tracked_items", json.RawMessage(`{}`))
	if err != nil {
		f.t.Fatal(err)
	}
	var got TrackedItemsResponse
	if err := json.Unmarshal(out, &got); err != nil {
		f.t.Fatal(err)
	}
	return got
}

// itemKeys is "w1" for a worktree entry and "w1/s1" for a session entry.
func itemKeys(r TrackedItemsResponse) []string {
	keys := []string{}
	for _, e := range r.Entries {
		key := e.WorktreeID
		if e.Kind == "session" {
			key += "/" + e.Session.ID
		}
		keys = append(keys, key)
	}
	return keys
}

func (f *markFixture) clear(args string) ([]model.LabelData, error) {
	f.t.Helper()
	out, err := core.Dispatch(context.Background(), f.rt, "clear_tracked_marks", json.RawMessage(args))
	if err != nil {
		return nil, err
	}
	var kept []model.LabelData
	if err := json.Unmarshal(out, &kept); err != nil {
		f.t.Fatal(err)
	}
	return kept, nil
}

func (f *markFixture) indexNames(worktreeID, sessionID string) *[]string {
	f.t.Helper()
	index, err := store.LoadIndex(f.rt, worktreeID)
	if err != nil {
		f.t.Fatal(err)
	}
	entry := index.FindSession(sessionID)
	if entry == nil {
		f.t.Fatalf("no index entry %s", sessionID)
	}
	return entry.LabelNames
}

func TestTrackedListsOnlyTrackedMarks(t *testing.T) {
	f := newMarkFixture(t)
	got := f.tracked()
	// w3 is archived; s3 and s4 are archived; s2 has only the untracked mark.
	if keys := itemKeys(got); !reflect.DeepEqual(keys, []string{"w1", "w1/s1", "w2", "w4/s5"}) {
		t.Fatalf("keys %v", keys)
	}
	s1 := got.Entries[1]
	if s1.ProjectID != "p1" || s1.ProjectName != "one" || s1.WorktreeName != "a" || s1.WorktreePath == "" {
		t.Fatalf("s1 entry %+v", s1)
	}
	if len(s1.Marks) != 1 || s1.Marks[0].Name != "BUG" || s1.AddedAt != nil {
		t.Fatalf("s1 marks %+v added %v", s1.Marks, s1.AddedAt)
	}
	if got.Entries[0].Session != nil {
		t.Fatal("worktree entry has a session")
	}
}

func TestTrackedNewestFirstMissingDatesLast(t *testing.T) {
	f := newMarkFixture(t)
	if err := projects.UpdateProjectsData(f.rt, func(data *projects.ProjectsData) error {
		data.FindWorktree("w2").Labels[0].AddedAt = u64(5)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.WithExistingMetadataMut(f.rt, "s5", func(m *model.SessionMetadata) {
		m.Labels[0].AddedAt = u64(9)
	}); err != nil {
		t.Fatal(err)
	}
	got := f.tracked()
	if keys := itemKeys(got); !reflect.DeepEqual(keys, []string{"w4/s5", "w2", "w1", "w1/s1"}) {
		t.Fatalf("keys %v", keys)
	}
	if got.Entries[0].AddedAt == nil || *got.Entries[0].AddedAt != 9 {
		t.Fatalf("added_at %v", got.Entries[0].AddedAt)
	}
}

func TestTrackedEmptyWithoutTrackedDefinitions(t *testing.T) {
	f := newMarkFixture(t)
	if _, err := preferences.Mutate(context.Background(), f.rt, func(p *preferences.AppPreferences) error {
		p.MarkDefinitions = []preferences.MarkDefinition{def("Bug", "#ff0000", nil, false)}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	out, err := core.Dispatch(context.Background(), f.rt, "list_tracked_items", json.RawMessage(`{}`))
	if err != nil || string(out) != `{"entries":[]}` {
		t.Fatalf("got %s %v", out, err)
	}
}

func TestTrackedBackfillsIndexLabelNames(t *testing.T) {
	f := newMarkFixture(t)
	if err := store.WithIndexMut(f.rt, "w4", func(index *model.WorktreeIndex) error {
		index.FindSession("s5").LabelNames = nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if f.indexNames("w4", "s5") != nil {
		t.Fatal("names not cleared")
	}
	if keys := itemKeys(f.tracked()); !slices.Contains(keys, "w4/s5") {
		t.Fatalf("keys %v", keys)
	}
	if names := f.indexNames("w4", "s5"); names == nil || !reflect.DeepEqual(*names, []string{"bug"}) {
		t.Fatalf("index names %v", names)
	}
}

func TestIndexLabelNamesFollowMarkChanges(t *testing.T) {
	f := newMarkFixture(t)
	// Metadata writers (WithExistingMetadataMut) keep the index in step.
	if err := store.WithExistingMetadataMut(f.rt, "s2", func(m *model.SessionMetadata) {
		m.Labels = append(m.Labels, model.LabelData{Name: "Bug", Color: "#ff0000"})
	}); err != nil {
		t.Fatal(err)
	}
	if names := f.indexNames("w2", "s2"); names == nil || !reflect.DeepEqual(*names, []string{"later", "bug"}) {
		t.Fatalf("index names %v", names)
	}
	if keys := itemKeys(f.tracked()); !slices.Contains(keys, "w2/s2") {
		t.Fatalf("keys %v", keys)
	}
	// Session writers (WithSessionsMut, used by update_session_state)
	// rebuild the index entry with the names too.
	if err := store.WithSessionsMut(f.rt, "w2", func(sessions *model.WorktreeSessions) error {
		s := sessions.FindSession("s2")
		s.Labels = nil
		s.Label = nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if names := f.indexNames("w2", "s2"); names == nil || len(*names) != 0 {
		t.Fatalf("index names after clear %v", names)
	}
}

func TestClearTrackedMarksOfSession(t *testing.T) {
	f := newMarkFixture(t)
	kept, err := f.clear(`{"worktreeId":"w1","worktreePath":"/x","sessionId":"s1"}`)
	if err != nil || len(kept) != 1 || kept[0].Name != "Later" {
		t.Fatalf("kept %+v %v", kept, err)
	}
	if got := f.sessionLabels("s1"); len(got) != 1 || got[0].Name != "Later" {
		t.Fatalf("s1 %+v", got)
	}
	if names := f.indexNames("w1", "s1"); names == nil || !reflect.DeepEqual(*names, []string{"later"}) {
		t.Fatalf("index names %v", names)
	}
	if got := f.worktreeLabels("w1"); len(got) != 1 {
		t.Fatalf("w1 changed %+v", got)
	}
	if events := f.takeEvents(); !slices.Contains(events, `cache:invalidate {"keys":["sessions","projects"]}`) {
		t.Fatalf("events %v", events)
	}
	out, err := core.Dispatch(context.Background(), f.rt, "clear_tracked_marks", json.RawMessage(`{"worktreeId":"w4","worktreePath":"/x","sessionId":"s5"}`))
	if err != nil || string(out) != `[]` {
		t.Fatalf("s5 %s %v", out, err)
	}
}

func TestClearTrackedMarksOfWorktree(t *testing.T) {
	f := newMarkFixture(t)
	if err := projects.UpdateProjectsData(f.rt, func(data *projects.ProjectsData) error {
		w := data.FindWorktree("w1")
		w.Labels = append(w.Labels, projects.LabelData{Name: "Later", Color: "#000000"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	kept, err := f.clear(`{"worktreeId":"w1","worktreePath":"/x"}`)
	if err != nil || len(kept) != 1 || kept[0].Name != "Later" {
		t.Fatalf("kept %+v %v", kept, err)
	}
	if got := f.worktreeLabels("w1"); len(got) != 1 || got[0].Name != "Later" {
		t.Fatalf("w1 %+v", got)
	}
	if got := f.sessionLabels("s1"); len(got) != 2 {
		t.Fatalf("s1 changed %+v", got)
	}
}

func TestClearTrackedMarksRejectsBadIDs(t *testing.T) {
	f := newMarkFixture(t)
	for args, want := range map[string]string{
		`{"worktreeId":"w2","worktreePath":"/x","sessionId":"s1"}`:   "Session s1 is not in worktree w2",
		`{"worktreeId":"w1","worktreePath":"/x","sessionId":"nope"}`: "Session nope not found",
		`{"worktreeId":"nope","worktreePath":"/x"}`:                  "Worktree nope not found",
		`{"worktreeId":"w1"}`: "Missing field: worktree_path",
	} {
		if _, err := f.clear(args); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", args, err)
		}
	}
	if got := f.sessionLabels("s1"); len(got) != 2 {
		t.Fatalf("s1 changed %+v", got)
	}
}
