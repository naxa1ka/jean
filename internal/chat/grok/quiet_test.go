package grok

import (
	"encoding/json"
	"testing"

	"github.com/coollabsio/jean/internal/chat/backend"
	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/chat/store"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/projects"
)

// A recovered cancelled run ends in a chat:done without a cancelled key, so it
// must carry quiet for an armed child of an orchestrator.
func TestRecoveredCancelledChildIsQuiet(t *testing.T) {
	for _, armed := range []bool{true, false} {
		rt, err := core.NewRuntime(t.TempDir(), "")
		if err != nil {
			t.Fatal(err)
		}
		h := &harness{rt: rt}
		if err := projects.SaveProjectsData(rt, &projects.ProjectsData{
			Projects: []projects.Project{{ID: "o", Path: t.TempDir(), Orchestrator: true}, {ID: "p", Path: t.TempDir()}},
			Worktrees: []projects.Worktree{
				{ID: "wt-o", ProjectID: "o", Path: t.TempDir(), SessionType: projects.SessionBase},
				{ID: "wt", ProjectID: "p", Path: t.TempDir(), OrchestratorID: core.Ptr("o")},
			},
		}); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveMetadata(rt, &model.SessionMetadata{ID: "chat", WorktreeID: "wt-o"}); err != nil {
			t.Fatal(err)
		}
		output, run := h.startRun(t, "child", "build")
		if err := store.WithExistingMetadataMut(rt, "child", func(m *model.SessionMetadata) {
			m.DelegatedBy = &model.SessionDelegation{OriginSessionID: "chat", OriginWorktreeID: "wt-o", Hop: 1, Armed: armed}
		}); err != nil {
			t.Fatal(err)
		}
		writeFile(t, output, readFile(t, output)+`{"session_id":"g","type":"result","cancelled":true}`+"\n")
		var done []grokCancelledDone
		rt.Subscribe(func(event string, payload json.RawMessage) {
			var d grokCancelledDone
			if event == backend.EventDone && json.Unmarshal(payload, &d) == nil {
				done = append(done, d)
			}
		})
		resumeTail(rt, backend.ResumeRequest{SessionID: "child", WorktreeID: "wt", Run: model.RunEntry{RunID: run}, OutputFile: output, Done: func() {}}, 1<<30)
		if len(done) != 1 || done[0].Quiet != armed {
			t.Errorf("armed %t: chat:done %+v", armed, done)
		}
	}
}
