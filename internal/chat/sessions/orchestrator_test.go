package sessions

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/coollabsio/jean/internal/chat/store"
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
