package sessions

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/chat/store"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/projects"
)

// An orchestrator starts with one session in the user's default mode; a
// server still starts in Supervised.
func TestOrchestratorFirstSessionUsesTheDefaultMode(t *testing.T) {
	h := newHarness(t)
	if err := os.WriteFile(filepath.Join(h.rt.DataDir, "preferences.json"), []byte(`{"default_execution_mode":"yolo"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		command string
		args    map[string]any
		mode    string
	}{
		{"create_orchestrator", map[string]any{"name": "Lead"}, "yolo"},
		{"save_server_project", map[string]any{"name": "Box", "server": map[string]any{"host": "h"}}, "supervised"},
	} {
		var p projects.Project
		h.mustCall(tc.command, tc.args, &p)
		data, err := projects.LoadProjectsData(h.rt)
		if err != nil {
			t.Fatal(err)
		}
		s, err := store.LoadSessions(h.rt, data.FindBaseSession(p.ID).ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(s.Sessions) != 1 || s.Sessions[0].SelectedExecutionMode == nil || *s.Sessions[0].SelectedExecutionMode != tc.mode {
			t.Errorf("%s: sessions %+v, want one in %s", tc.command, s.Sessions, tc.mode)
		}
	}
}

// The bell waits until its count and its list agree.
func TestUnreadCountAndListLeaveOutHandledChildren(t *testing.T) {
	h := newHarness(t)
	if err := projects.SaveProjectsData(h.rt, &projects.ProjectsData{
		Projects: []projects.Project{{ID: "o", Name: "Lead", Path: t.TempDir(), Orchestrator: true}, {ID: "p", Name: "App", Path: t.TempDir()}},
		Worktrees: []projects.Worktree{
			{ID: "wt-o", ProjectID: "o", Path: t.TempDir(), SessionType: projects.SessionBase},
			{ID: "wt-c", ProjectID: "p", Path: t.TempDir(), OrchestratorID: core.Ptr("o")},
			{ID: "wt-n", ProjectID: "p", Path: t.TempDir()},
		},
	}); err != nil {
		t.Fatal(err)
	}
	save := func(id, worktree string, f func(m *model.SessionMetadata)) {
		t.Helper()
		m := model.NewSessionMetadata(id, worktree, id, 0)
		m.CreatedAt = 5
		m.Runs = []model.RunEntry{{RunID: "r", UserMessageID: "u", UserMessage: "hi", StartedAt: 10, EndedAt: core.Ptr(uint64(20)), Status: model.RunCompleted}}
		f(&m)
		if err := store.SaveMetadata(h.rt, &m); err != nil {
			t.Fatal(err)
		}
		if err := store.WithIndexMut(h.rt, worktree, func(x *model.WorktreeIndex) error {
			if x.FindSession(id) == nil {
				x.Sessions = append(x.Sessions, m.ToIndexEntry())
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"wt-o", "wt-c", "wt-n"} {
		if err := store.SaveEmptyIndex(h.rt, id); err != nil {
			t.Fatal(err)
		}
	}
	chat := func(start uint64) {
		save("chat", "wt-o", func(m *model.SessionMetadata) {
			m.CreatedAt, m.Runs[0].StartedAt, m.LastOpenedAt = 1, start, core.Ptr(uint64(1000))
		})
	}
	chat(8)
	save("finished", "wt-c", func(*model.SessionMetadata) {})
	save("question", "wt-c", func(m *model.SessionMetadata) { m.WaitingForInput = true })
	save("approval", "wt-c", func(m *model.SessionMetadata) { // ACP: only the metadata knows it
		claude := model.BackendClaude
		m.Runs[0].Status, m.Runs[0].EndedAt, m.Runs[0].Backend = model.RunRunning, nil, &claude
		m.PendingACPPermissionRequests = []model.AcpPermissionRequest{{RequestID: "q", RunID: "r", Backend: claude}}
	})
	save("normal", "wt-n", func(*model.SessionMetadata) {})

	check := func(want ...string) {
		t.Helper()
		var count int
		h.mustCall("get_unread_session_count", nil, &count)
		var unread model.AllSessionsResponse
		h.mustCall("list_unread_sessions", nil, &unread)
		var got []string
		for _, entry := range unread.Entries {
			for _, s := range entry.Sessions {
				got = append(got, s.ID)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, want) || count != len(want) {
			t.Errorf("list %v, count %d, want %v", got, count, want)
		}
	}
	check("approval", "finished", "normal", "question")
	save("crashed", "wt-c", func(m *model.SessionMetadata) { m.Runs[0].Status = model.RunCrashed })
	chat(30)
	check("approval", "crashed", "normal", "question")

	// Without the orchestrator its children are normal sessions. The handled
	// one does not come back.
	if err := MarkHandledChildrenOpened(h.rt, "o"); err != nil {
		t.Fatal(err)
	}
	if err := projects.UpdateProjectsData(h.rt, func(data *projects.ProjectsData) error {
		data.Projects, data.Worktrees = data.Projects[1:], data.Worktrees[1:]
		data.Worktrees[0].OrchestratorID = nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	check("approval", "crashed", "normal", "question")
}
