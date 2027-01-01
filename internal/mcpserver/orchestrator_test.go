package mcpserver

import (
	"strings"
	"testing"

	"github.com/coollabsio/jean/internal/core"
	"github.com/coollabsio/jean/internal/projects"
)

// newOrchestratorFixture adds orchestrator "orc" (worktree "wt-orc"), links
// wt-1 to it, and adds a session in each kind of worktree.
func newOrchestratorFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	scratch := t.TempDir()
	if err := projects.UpdateProjectsData(f.rt, func(d *projects.ProjectsData) error {
		d.AddProject(projects.Project{ID: "orc", Name: "Lead", Path: scratch, DefaultBranch: "orchestrator", Orchestrator: true})
		d.AddWorktree(projects.Worktree{ID: "wt-orc", ProjectID: "orc", Name: "orchestrator", Path: scratch, SessionType: projects.SessionBase})
		d.FindWorktree("wt-1").OrchestratorID = core.Ptr("orc")
		d.FindWorktree("wt-p2").OrchestratorID = core.Ptr("gone")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.addSession(t, "lead", "wt-orc", inMode("yolo"))
	f.addSession(t, "linked", "wt-1", inMode("yolo"))
	f.addSession(t, "normal", "wt-2", inMode("yolo"))
	f.addSession(t, "orphan", "wt-p2", inMode("yolo"))
	return f
}

func TestWorktreeToolsLinkTheCallersOrchestrator(t *testing.T) {
	f := newOrchestratorFixture(t)
	created := ok(map[string]any{"id": "wt-new"})
	rec := fakeDispatch(t, map[string]func(map[string]any) (any, error){
		"create_worktree": created, "create_worktree_from_existing_branch": created, "import_worktree": created,
	})
	// A claimed orchestrator in the arguments never counts.
	for tool, args := range map[string]string{
		"create_worktree":                      `{"projectId":"proj-1","orchestratorId":"evil"}`,
		"create_worktree_from_existing_branch": `{"projectId":"proj-1","branchName":"b","orchestratorId":"evil"}`,
		"import_worktree":                      `{"projectId":"proj-1","path":"/x","orchestratorId":"evil"}`,
	} {
		for source, want := range map[string]any{
			"lead": "orc", "linked": "orc",
			"normal": nil, "orphan": nil, "unknown-session": nil, "anon": nil, "manual-dev": nil,
			unverifiedSource: nil,
		} {
			resetRateLimits()
			if _, terr := f.run(t, source, tool, args); terr != nil {
				t.Errorf("%s by %s: %s", tool, source, terr.Message)
				continue
			}
			got, present := rec.last(tool)["orchestratorId"]
			if got != want || present != (want != nil) {
				t.Errorf("%s by %s: orchestratorId %v (present %v), want %v", tool, source, got, present, want)
			}
		}
	}
}

func TestDelegateWorktreesLinkTheCallersOrchestrator(t *testing.T) {
	f := newOrchestratorFixture(t)
	rec := fakeDispatch(t, f.delegateCommands(t))
	args := `{"task":"Fix it","isolation":"worktree","targets":[{"backend":"claude"}]}`
	f.mustRun(t, "linked", "delegate_task", args)
	rec.waitFor(t, "send_chat_message", 1)
	if got := rec.last("create_worktree")["orchestratorId"]; got != "orc" {
		t.Errorf("linked session: %v", got)
	}
	f.mustRun(t, "normal", "delegate_task", args)
	rec.waitFor(t, "send_chat_message", 2)
	if got, present := rec.last("create_worktree")["orchestratorId"]; present {
		t.Errorf("normal session: %v", got)
	}
}

func TestDelegateWorktreeIsolationIsRefusedForAnOrchestrator(t *testing.T) {
	f := newOrchestratorFixture(t)
	rec := fakeDispatch(t, f.delegateCommands(t))
	terr := f.mustFail(t, "lead", "delegate_task", `{"task":"x","isolation":"worktree","targets":[{"backend":"claude"}]}`)
	if terr.Code != codeInvalidParams || !strings.Contains(terr.Message, "An orchestrator has no git repository") {
		t.Fatal(terr.Message)
	}
	if cmds := rec.commands(); len(cmds) != 0 {
		t.Fatalf("ran %v", cmds)
	}
	// Shared children in the orchestrator's own folder stay possible.
	f.mustRun(t, "lead", "delegate_task", `{"task":"x","targets":[{"backend":"claude"}]}`)
	rec.waitFor(t, "send_chat_message", 1)
}
