package chat

import (
	"context"
	"os/exec"
	"testing"

	"github.com/coollabsio/jean/internal/chat/backend"
	"github.com/coollabsio/jean/internal/chat/model"
	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/projects"
)

// saveOrchestrator stores an orchestrator "o" whose worktree is wt-1 at path,
// and a normal project with worktree wt-2.
func saveOrchestrator(t *testing.T, rt *core.Runtime, path string) {
	t.Helper()
	other := t.TempDir()
	if err := projects.SaveProjectsData(rt, &projects.ProjectsData{
		Projects: []projects.Project{
			{ID: "o", Name: "Lead", Path: path, Orchestrator: true, CustomSystemPrompt: core.Ptr("Custom project rule.")},
			{ID: "p", Name: "App", Path: other},
		},
		Worktrees: []projects.Worktree{
			{ID: "wt-1", ProjectID: "o", Name: "orchestrator", Path: path, SessionType: projects.SessionBase},
			{ID: "wt-2", ProjectID: "p", Name: "main", Path: other, SessionType: projects.SessionBase, OrchestratorID: core.Ptr("o")},
		},
	}); err != nil {
		t.Fatal(err)
	}
}

func TestOrchestratorPromptKeepsTheGlobalPrompt(t *testing.T) {
	rt := newTestRuntime(t)
	writePreferences(t, rt.DataDir, testGlobalPrompt)
	saveOrchestrator(t, rt, t.TempDir())
	for _, b := range []model.Backend{model.BackendClaude, model.BackendCodex, model.BackendOpencode, model.BackendCursor, model.BackendKimi, model.BackendPi} {
		req := promptRequest{SessionID: "s", WorktreeID: "wt-1", Backend: b, ExecutionMode: "build"}
		assertOrder(t, b.String(), assembleSystemPrompt(rt, req), testGlobalPrompt, orchestratorPrompt, "Custom project rule.")
		// A linked worktree is a normal worktree.
		req.WorktreeID = "wt-2"
		assertNotContains(t, b.String(), assembleSystemPrompt(rt, req), "You are an orchestrator.")
	}
}

// The folder is a git repo here, so a checkpoint would be made without the skip.
func TestOrchestratorTurnMakesNoCheckpoint(t *testing.T) {
	h := newSendHarness(t)
	for _, args := range [][]string{
		{"init", "-q"}, {"config", "user.email", "t@example.com"}, {"config", "user.name", "t"},
		{"commit", "-q", "--allow-empty", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", h.wtPath}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	saveOrchestrator(t, h.rt, h.wtPath)
	session := h.createSession("")
	setFakeRun(t, model.BackendClaude, func(context.Context, *core.Runtime, *backend.TurnRequest) (*backend.TurnResult, error) {
		return &backend.TurnResult{Content: "planned", ResumeID: "c"}, nil
	})
	if _, err := h.send(session.ID, "plan", nil); err != nil {
		t.Fatal(err)
	}
	if run := h.runs(session.ID)[0]; run.CheckpointID != nil {
		t.Fatalf("checkpoint %s", *run.CheckpointID)
	}
}
